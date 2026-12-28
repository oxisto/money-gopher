// Package divvydiary talks to DivvyDiary (divvydiary.com), a dividend
// tracker: it uploads a depot's positions and trades and reads a
// security's dividend announcements.
//
// DivvyDiary publishes no API documentation. The endpoints here are the
// ones Portfolio Performance's built-in DivvyDiary integration uses
// (name.abuchen.portfolio.online.impl.DivvyDiaryUploader and
// DivvyDiaryDividendFeed), authenticated with the personal API key a user
// creates in DivvyDiary's settings.
package divvydiary

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Client calls DivvyDiary with one person's API key.
type Client struct {
	HTTP    *http.Client
	BaseURL string
	APIKey  string
}

// New returns a client for the production API.
func New(apiKey string) *Client {
	return &Client{
		HTTP:    &http.Client{Timeout: 30 * time.Second},
		BaseURL: "https://api.divvydiary.com",
		APIKey:  apiKey,
	}
}

// Portfolio is one of the user's portfolios in DivvyDiary.
type Portfolio struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Session is the part of the user's session Money Gopher uses.
type Session struct {
	Portfolios []Portfolio `json:"portfolios"`
	// Taxes says whether DivvyDiary shows dividends after tax, at
	// DefaultTaxRate (a fraction) unless a security has its own rate.
	Taxes          bool    `json:"taxes"`
	TaxesType      string  `json:"taxesType"`
	DefaultTaxRate float64 `json:"defaultTaxRate"`
}

// Session returns the user's session: their portfolios and tax settings.
func (c *Client) Session(ctx context.Context) (*Session, error) {
	var s Session
	if err := c.do(ctx, http.MethodGet, "/session", nil, nil, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// Portfolios lists the user's portfolios, from their session.
func (c *Client) Portfolios(ctx context.Context) ([]Portfolio, error) {
	s, err := c.Session(ctx)
	if err != nil {
		return nil, err
	}
	return s.Portfolios, nil
}

// Holding is a security in an upload: what is held now and at what
// average purchase price. A security sold off entirely appears with
// quantity zero when its trades are uploaded.
type Holding struct {
	ISIN     string  `json:"isin"`
	Quantity float64 `json:"quantity"`
	BuyIn    *Price  `json:"buyin,omitempty"`
}

// Price is an amount per unit in a currency.
type Price struct {
	Price    float64 `json:"price"`
	Currency string  `json:"currency"`
}

// Activity is a purchase or sale. Reference identifies it across uploads,
// so a second upload of the same trade updates rather than duplicates it.
type Activity struct {
	Type     string    `json:"type"` // BUY or SELL
	ISIN     string    `json:"isin"`
	Time     time.Time `json:"datetime"`
	Quantity float64   `json:"quantity"`
	Amount   float64   `json:"amount"` // gross, in Currency
	Fees     float64   `json:"fees"`   // >= 0
	Taxes    float64   `json:"taxes"`  // >= 0
	// AccruedInterest is interest that changed hands with a bond: paid
	// on a purchase, received on a sale.
	AccruedInterest float64 `json:"accruedInterest,omitempty"`
	Currency        string  `json:"currency"`
	Broker          string  `json:"broker"`
	Reference       string  `json:"brokerReference"`
}

// Import replaces what DivvyDiary knows of a portfolio with these
// holdings and activities. Quantities are split adjusted.
func (c *Client) Import(ctx context.Context, portfolioID int64, holdings []Holding, activities []Activity) error {
	body := struct {
		Securities []Holding  `json:"securities"`
		Activities []Activity `json:"activities,omitempty"`
	}{holdings, activities}
	q := url.Values{"splitAdjusted": {"true"}}
	return c.do(ctx, http.MethodPost, fmt.Sprintf("/portfolios/%d/import", portfolioID), q, body, nil)
}

// Dividend is one distribution of a security, announced or paid.
type Dividend struct {
	ExDate   string  `json:"exDate"`  // YYYY-MM-DD
	PayDate  string  `json:"payDate"` // YYYY-MM-DD
	Amount   float64 `json:"amount"`  // per share, before tax, in Currency
	Currency string  `json:"currency"`
	// Forecast marks DivvyDiary's own estimate of a dividend the company
	// has not announced yet.
	Forecast bool `json:"forecast"`
	Special  bool `json:"special"`
}

// Dividends returns the distributions DivvyDiary knows for a security,
// past, announced and forecast. It needs no key: the data is public.
func (c *Client) Dividends(ctx context.Context, isin string) ([]Dividend, error) {
	var symbol struct {
		Dividends []Dividend `json:"dividends"`
	}
	if err := c.do(ctx, http.MethodGet, "/symbols/"+url.PathEscape(isin), nil, nil, &symbol); err != nil {
		return nil, err
	}
	return symbol.Dividends, nil
}

// Error is a response DivvyDiary answered with something other than 2xx.
type Error struct {
	Status int
	Body   string
}

func (e *Error) Error() string {
	return fmt.Sprintf("divvydiary: HTTP %d: %s", e.Status, e.Body)
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, in, out any) error {
	u := c.BaseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	if c.APIKey != "" {
		req.Header.Set("X-API-Key", c.APIKey)
	}
	req.Header.Set("User-Agent", "MoneyGopher")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return &Error{Status: res.StatusCode, Body: string(msg)}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(out)
}
