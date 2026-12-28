package divvydiary

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fake stands in for api.divvydiary.com and records what it was sent.
func fake(t *testing.T) (*Client, *map[string]any) {
	t.Helper()
	var imported map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("GET /session", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"id":1,"taxes":true,"taxesType":"homo","defaultTaxRate":0.25,"portfolios":[{"id":42,"name":"Depot"},{"id":43,"name":"Kids"}]}`)
	})
	mux.HandleFunc("POST /portfolios/42/import", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("splitAdjusted") != "true" || r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&imported)
	})
	mux.HandleFunc("GET /symbols/US1912161007", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"isin":"US1912161007","dividends":[{"exDate":"2026-11-28","payDate":"2026-12-15","amount":0.51,"currency":"USD","forecast":true}]}`)
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "the-key" && !strings.HasPrefix(r.URL.Path, "/symbols/") {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return &Client{HTTP: srv.Client(), BaseURL: srv.URL, APIKey: "the-key"}, &imported
}

func TestPortfolios(t *testing.T) {
	c, _ := fake(t)
	got, err := c.Portfolios(context.Background())
	if err != nil {
		t.Fatalf("Portfolios() error = %v", err)
	}
	if len(got) != 2 || got[0] != (Portfolio{ID: 42, Name: "Depot"}) {
		t.Errorf("Portfolios() = %v", got)
	}
}

func TestImport(t *testing.T) {
	c, imported := fake(t)
	at := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	err := c.Import(context.Background(), 42,
		[]Holding{{ISIN: "US1912161007", Quantity: 10, BuyIn: &Price{Price: 55.5, Currency: "EUR"}}},
		[]Activity{{Type: "BUY", ISIN: "US1912161007", Time: at, Quantity: 10, Amount: 555, Fees: 1, Currency: "EUR", Broker: "moneygopher", Reference: "tx-1"}})
	if err != nil {
		t.Fatalf("Import() error = %v", err)
	}
	sec := (*imported)["securities"].([]any)[0].(map[string]any)
	act := (*imported)["activities"].([]any)[0].(map[string]any)
	if sec["isin"] != "US1912161007" || sec["quantity"] != 10.0 || sec["buyin"].(map[string]any)["price"] != 55.5 {
		t.Errorf("security sent = %v", sec)
	}
	if act["brokerReference"] != "tx-1" || act["datetime"] != "2026-03-01T12:00:00Z" || act["type"] != "BUY" {
		t.Errorf("activity sent = %v", act)
	}
}

func TestDividends(t *testing.T) {
	c, _ := fake(t)
	got, err := c.Dividends(context.Background(), "US1912161007")
	if err != nil {
		t.Fatalf("Dividends() error = %v", err)
	}
	if len(got) != 1 || got[0].PayDate != "2026-12-15" || got[0].Amount != 0.51 || !got[0].Forecast {
		t.Errorf("Dividends() = %v", got)
	}
	c.APIKey = ""
	if _, err := c.Dividends(context.Background(), "US1912161007"); err != nil {
		t.Errorf("Dividends() without a key: %v; the data is public", err)
	}
}

func TestSession(t *testing.T) {
	c, _ := fake(t)
	s, err := c.Session(context.Background())
	if err != nil {
		t.Fatalf("Session() error = %v", err)
	}
	if !s.Taxes || s.DefaultTaxRate != 0.25 || len(s.Portfolios) != 2 {
		t.Errorf("Session() = %+v", s)
	}
}

func TestWrongKey(t *testing.T) {
	c, _ := fake(t)
	c.APIKey = "wrong"
	_, err := c.Portfolios(context.Background())
	var e *Error
	if !errors.As(err, &e) || e.Status != http.StatusUnauthorized {
		t.Errorf("Portfolios() with a wrong key: error = %v, want HTTP 401", err)
	}
}
