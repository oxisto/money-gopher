package quotes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestYahoo_LatestQuote(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v8/finance/chart/VWCE.DE" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("User-Agent") == "" {
			t.Error("expected a User-Agent header")
		}
		w.Write([]byte(`{"chart":{"result":[{"meta":{
			"regularMarketPrice": 123.45,
			"regularMarketTime": 1767225600
		}}]}}`))
	}))
	defer srv.Close()

	y := NewYahoo()
	y.BaseURL = srv.URL

	quote, err := y.LatestQuote(context.Background(), Instrument{Ticker: "VWCE.DE"})
	if err != nil {
		t.Fatalf("LatestQuote() error = %v", err)
	}
	if quote.Price.StringPrec(2) != "123.45" {
		t.Errorf("price = %s, want 123.45", quote.Price.StringPrec(2))
	}
	if want := time.Unix(1767225600, 0).UTC(); !quote.Time.Equal(want) {
		t.Errorf("time = %v, want %v", quote.Time, want)
	}

	// An empty chart result is an error, not a zero quote.
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"chart":{"result":[]}}`))
	}))
	defer empty.Close()
	y.BaseURL = empty.URL

	if _, err := y.LatestQuote(context.Background(), Instrument{Ticker: "VWCE.DE"}); err == nil {
		t.Error("expected an error for an empty result")
	}
}

func TestING_LatestQuote(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/instrument-header" {
			http.NotFound(w, r)
			return
		}
		if got := r.URL.Query().Get("isinOrSearchTerm"); got != "IE00BK5BQT80" {
			t.Errorf("isinOrSearchTerm = %q, want IE00BK5BQT80", got)
		}
		// Bid/ask are entirely absent for instruments without a spread (many
		// ETFs) — price/priceChangeDate is the only field relied on.
		w.Write([]byte(`{
			"price": 111.11, "priceChangeDate": "2026-07-03T15:30:00Z"
		}`))
	}))
	defer srv.Close()

	i := NewING()
	i.BaseURL = srv.URL

	quote, err := i.LatestQuote(context.Background(), Instrument{ISIN: "IE00BK5BQT80"})
	if err != nil {
		t.Fatalf("LatestQuote() error = %v", err)
	}
	if quote.Price.StringPrec(2) != "111.11" {
		t.Errorf("price = %s, want 111.11", quote.Price.StringPrec(2))
	}

	// Without an ISIN the provider must refuse instead of querying nonsense.
	if _, err := i.LatestQuote(context.Background(), Instrument{Ticker: "VWCE"}); err == nil {
		t.Error("expected an error without an ISIN")
	}
}

// TestYahoo_History resolves an ISIN to the symbol of the exchange that
// quotes in the listing's currency and reads the daily closes, skipping
// days without a trade.
func TestYahoo_History(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/finance/search":
			if got := r.URL.Query().Get("q"); got != "DE0008404005" {
				t.Errorf("q = %q, want DE0008404005", got)
			}
			// The US listing comes first in the search, the home one second.
			w.Write([]byte(`{"quotes":[{"symbol":"ALIZF","exchange":"PNK"},{"symbol":"ALV.DE","exchange":"GER"}]}`))
		case "/v8/finance/chart/ALV.DE":
			q := r.URL.Query()
			if q.Get("interval") != "1d" || q.Get("period1") != "1735689600" || q.Get("period2") != "1767225600" {
				t.Errorf("query = %v", q)
			}
			// Bars at 08:00 UTC, a session of 8.5 hours; the last bar's
			// session is over, so it is a close too.
			w.Write([]byte(`{"chart":{"result":[{"meta":{"currency":"EUR","regularMarketTime":1736006400,
				"currentTradingPeriod":{"regular":{"start":1736236800,"end":1736267400}}},
				"timestamp":[1735803000,1735889400,1735975800],
				"indicators":{"quote":[{"close":[290.5,null,292.25]}]}}]}}`))
		case "/v8/finance/chart/ALIZF":
			t.Error("the US listing was tried before the home one")
			w.Write([]byte(`{"chart":{"result":[{"meta":{"currency":"USD"},"timestamp":[],"indicators":{"quote":[{"close":[]}]}}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	y := NewYahoo()
	y.BaseURL = srv.URL

	from, to := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	quotes, err := y.History(context.Background(), Instrument{Ticker: "DE0008404005", ISIN: "DE0008404005", Currency: "EUR"}, from, to)
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	if len(quotes) != 2 {
		t.Fatalf("quotes = %d, want 2 (the null close is skipped)", len(quotes))
	}
	// The close is stamped at the session's end, 8.5 hours after the bar.
	if quotes[0].Price.StringPrec(2) != "290.50" || !quotes[0].Time.Equal(time.Unix(1735803000+30600, 0)) {
		t.Errorf("quotes[0] = %s at %v", quotes[0].Price.StringPrec(2), quotes[0].Time)
	}
	if quotes[1].Price.StringPrec(2) != "292.25" {
		t.Errorf("quotes[1] = %s, want 292.25", quotes[1].Price.StringPrec(2))
	}

	// A symbol quoted in another currency than the listing comes back
	// marked with its currency, never as if it were the listing's.
	quotes, err = y.History(context.Background(), Instrument{Ticker: "ALV.DE", Currency: "USD"}, from, to)
	if err != nil {
		t.Fatalf("History() in another currency: error = %v", err)
	}
	if len(quotes) != 2 || quotes[0].Currency != "EUR" {
		t.Errorf("quotes in another currency = %+v, want 2 marked EUR", quotes)
	}
}
