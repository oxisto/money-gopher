package quotes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/oxisto/money-gopher/internal/persistence"
)

// ProviderYahoo is the name of the Yahoo Finance provider.
const ProviderYahoo = "yf"

// Yahoo fetches quotes from the (unofficial) Yahoo Finance chart API, going
// by the listing's ticker.
type Yahoo struct {
	Client *http.Client
	// BaseURL of the API, overridable for tests.
	BaseURL string

	// symbols remembers what an ISIN resolved to, the search being the
	// same every day.
	mu      sync.Mutex
	symbols map[string][]string
}

// NewYahoo returns the Yahoo provider with production defaults.
func NewYahoo() *Yahoo {
	return &Yahoo{
		Client:  &http.Client{Timeout: 30 * time.Second},
		BaseURL: "https://query1.finance.yahoo.com",
	}
}

func (y *Yahoo) Name() string { return ProviderYahoo }

// chart is the part of the chart API response we care about.
type chart struct {
	Chart struct {
		Result []struct {
			Meta struct {
				RegularMarketPrice float64 `json:"regularMarketPrice"`
				RegularMarketTime  int64   `json:"regularMarketTime"`
			} `json:"meta"`
		} `json:"result"`
	} `json:"chart"`
}

func (y *Yahoo) LatestQuote(ctx context.Context, ins Instrument) (Quote, error) {
	url := fmt.Sprintf("%s/v8/finance/chart/%s?interval=1d&range=1d", y.BaseURL, ins.Ticker)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Quote{}, err
	}
	// Yahoo rejects requests without a browser-ish user agent.
	req.Header.Set("User-Agent", "Mozilla/5.0 (money-gopher)")

	res, err := y.Client.Do(req)
	if err != nil {
		return Quote{}, fmt.Errorf("could not fetch quote: %w", err)
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return Quote{}, fmt.Errorf("quote request failed with status %s", res.Status)
	}

	var ch chart
	if err := json.NewDecoder(res.Body).Decode(&ch); err != nil {
		return Quote{}, fmt.Errorf("could not decode JSON: %w", err)
	}

	if len(ch.Chart.Result) == 0 {
		return Quote{}, ErrEmptyResult
	}

	meta := ch.Chart.Result[0].Meta
	return Quote{
		Price: persistence.DecimalFromFloat(meta.RegularMarketPrice),
		Time:  time.Unix(meta.RegularMarketTime, 0).UTC(),
	}, nil
}

// chartHistory is the part of the chart API response a period request
// fills: one timestamp per bar and the matching closes, null where the
// exchange had no trade.
type chartHistory struct {
	Chart struct {
		Result []struct {
			Meta struct {
				Currency          string `json:"currency"`
				RegularMarketTime int64  `json:"regularMarketTime"`
				// The session's hours; a bar carries the start, a close
				// belongs to the end.
				CurrentTradingPeriod struct {
					Regular struct {
						Start int64 `json:"start"`
						End   int64 `json:"end"`
					} `json:"regular"`
				} `json:"currentTradingPeriod"`
			} `json:"meta"`
			Timestamp  []int64 `json:"timestamp"`
			Indicators struct {
				Quote []struct {
					Close []*float64 `json:"close"`
				} `json:"quote"`
			} `json:"indicators"`
		} `json:"result"`
		Error *struct {
			Description string `json:"description"`
		} `json:"error"`
	} `json:"chart"`
}

// isin matches an ISIN: two letters, nine alphanumerics, a check digit.
var isin = regexp.MustCompile(`^[A-Z]{2}[A-Z0-9]{9}\d$`)

// History implements HistoryProvider with the chart API's daily bars. A
// ticker that is an ISIN (a listing fed by a provider that goes by ISIN)
// is first resolved to Yahoo's own symbol, preferring the exchange that
// quotes in the listing's currency. The search knows a US stock only on
// its home exchange, however ING lists it in euros: then the quotes come
// back in dollars, marked as such, for the caller to convert.
func (y *Yahoo) History(ctx context.Context, ins Instrument, from, to time.Time) ([]Quote, error) {
	symbols := []string{ins.Ticker}
	if isin.MatchString(ins.Ticker) || ins.Ticker == "" {
		var err error
		if symbols, err = y.resolve(ctx, ins); err != nil {
			return nil, err
		}
	}

	var (
		foreign []Quote
		lastErr error
	)
	for _, symbol := range symbols {
		quotes, err := y.history(ctx, symbol, from, to)
		if err != nil {
			lastErr = err
			continue
		}
		if len(quotes) == 0 || ins.Currency == "" || strings.EqualFold(quotes[0].Currency, ins.Currency) {
			for i := range quotes {
				quotes[i].Currency = ""
			}
			return quotes, nil
		}
		if foreign == nil {
			foreign = quotes
		}
	}
	if foreign != nil {
		return foreign, nil
	}
	return nil, lastErr
}

// search is the part of the search API response we care about: the
// symbols matching a query, each with its exchange.
type search struct {
	Quotes []struct {
		Symbol   string `json:"symbol"`
		Exchange string `json:"exchange"`
	} `json:"quotes"`
}

// resolve finds the symbols of the instrument's ISIN, the ones likely
// quoted in the listing's currency first. The search does not say what
// a symbol is quoted in; the suffix does, roughly, and history checks.
func (y *Yahoo) resolve(ctx context.Context, ins Instrument) ([]string, error) {
	if ins.ISIN == "" && !isin.MatchString(ins.Ticker) {
		return nil, fmt.Errorf("the Yahoo provider needs a ticker or an ISIN")
	}
	query := ins.ISIN
	if query == "" {
		query = ins.Ticker
	}
	key := query + "/" + ins.Currency

	y.mu.Lock()
	symbols, seen := y.symbols[key]
	y.mu.Unlock()
	if seen {
		return symbols, nil
	}
	symbols, err := y.search(ctx, query, ins.Currency)
	if err != nil {
		return nil, err
	}
	y.mu.Lock()
	if y.symbols == nil {
		y.symbols = map[string][]string{}
	}
	y.symbols[key] = symbols
	y.mu.Unlock()
	return symbols, nil
}

// search asks the search API for the symbols of a query, the ones
// likely quoted in the currency first.
func (y *Yahoo) search(ctx context.Context, query, currency string) ([]string, error) {

	u := fmt.Sprintf("%s/v1/finance/search?%s", y.BaseURL, url.Values{
		"q": {query}, "quotesCount": {"10"}, "newsCount": {"0"},
	}.Encode())
	var found search
	if err := y.get(ctx, u, &found); err != nil {
		return nil, err
	}

	var symbols []string
	for _, q := range found.Quotes {
		if q.Symbol != "" {
			symbols = append(symbols, q.Symbol)
		}
	}
	if len(symbols) == 0 {
		return nil, fmt.Errorf("%w: no symbol for %s", ErrEmptyResult, query)
	}
	sort.SliceStable(symbols, func(i, j int) bool {
		return suffixRank(symbols[i], currency) < suffixRank(symbols[j], currency)
	})
	return symbols, nil
}

// suffixRank orders symbols by how likely their exchange quotes in the
// currency: the home exchanges first, the rest after, in search order.
func suffixRank(symbol, currency string) int {
	_, suffix, _ := strings.Cut(symbol, ".")
	preferred := map[string][]string{
		"EUR": {"DE", "F", "SG", "MU", "DU", "HM", "BE", "PA", "AS", "MI", "MC", "VI", "BR", "HE", "IR", "LS"},
		"USD": {""},
		"GBP": {"L"},
		"CHF": {"SW"},
		"JPY": {"T"},
		"CAD": {"TO"},
		"SEK": {"ST"},
		"DKK": {"CO"},
		"NOK": {"OL"},
	}[currency]
	for i, s := range preferred {
		if s == suffix {
			return i
		}
	}
	return len(preferred)
}

// history fetches the daily closes of one symbol, each marked with the
// currency the exchange quotes in.
func (y *Yahoo) history(ctx context.Context, symbol string, from, to time.Time) ([]Quote, error) {
	u := fmt.Sprintf("%s/v8/finance/chart/%s?%s", y.BaseURL, url.PathEscape(symbol), url.Values{
		"interval": {"1d"},
		"period1":  {strconv.FormatInt(from.Unix(), 10)},
		"period2":  {strconv.FormatInt(to.Unix(), 10)},
	}.Encode())
	var ch chartHistory
	if err := y.get(ctx, u, &ch); err != nil {
		return nil, err
	}
	if len(ch.Chart.Result) == 0 {
		if ch.Chart.Error != nil {
			return nil, fmt.Errorf("%w: %s: %s", ErrEmptyResult, symbol, ch.Chart.Error.Description)
		}
		return nil, fmt.Errorf("%w: %s", ErrEmptyResult, symbol)
	}
	result := ch.Chart.Result[0]
	if len(result.Indicators.Quote) == 0 {
		return nil, fmt.Errorf("%w: %s", ErrEmptyResult, symbol)
	}

	// A bar is stamped at the session's open; its close is worth what
	// it says at the session's end, so a completed day is moved there,
	// after any print of that day from another feed. The last bar,
	// while its session runs, is the last trade so far and keeps that
	// trade's time.
	session := result.Meta.CurrentTradingPeriod.Regular.End - result.Meta.CurrentTradingPeriod.Regular.Start
	if session <= 0 {
		session = 0
	}
	last := time.Unix(result.Meta.RegularMarketTime, 0).UTC()
	closes := result.Indicators.Quote[0].Close
	quotes := make([]Quote, 0, len(result.Timestamp))
	for i, ts := range result.Timestamp {
		if i >= len(closes) || closes[i] == nil || *closes[i] <= 0 {
			continue
		}
		at := time.Unix(ts+session, 0).UTC()
		if i == len(result.Timestamp)-1 && last.After(time.Unix(ts, 0)) && last.Before(at) {
			at = last
		}
		quotes = append(quotes, Quote{
			Price:    persistence.DecimalFromFloat(*closes[i]),
			Time:     at,
			Currency: strings.ToUpper(result.Meta.Currency),
		})
	}
	return quotes, nil
}

// get fetches a JSON document from the API.
func (y *Yahoo) get(ctx context.Context, u string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (money-gopher)")

	res, err := y.Client.Do(req)
	if err != nil {
		return fmt.Errorf("could not fetch: %w", err)
	}
	defer res.Body.Close()

	if res.StatusCode == http.StatusNotFound {
		return fmt.Errorf("%w: %s", ErrEmptyResult, res.Status)
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("request failed with status %s", res.Status)
	}
	return json.NewDecoder(res.Body).Decode(into)
}
