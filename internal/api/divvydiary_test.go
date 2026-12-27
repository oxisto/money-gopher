package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/oxisto/money-gopher/internal/auth"
	"github.com/oxisto/money-gopher/internal/persistence"
	"github.com/oxisto/money-gopher/internal/quotes"
)

func TestDivvyDiarySync(t *testing.T) {
	var upload struct {
		Securities []struct {
			ISIN     string  `json:"isin"`
			Quantity float64 `json:"quantity"`
			BuyIn    *struct {
				Price float64 `json:"price"`
			} `json:"buyin"`
		} `json:"securities"`
		Activities []struct {
			Type      string  `json:"type"`
			Quantity  float64 `json:"quantity"`
			Amount    float64 `json:"amount"`
			Fees      float64 `json:"fees"`
			Datetime  string  `json:"datetime"`
			Reference string  `json:"brokerReference"`
		} `json:"activities"`
	}
	uploads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "good-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/session":
			_, _ = io.WriteString(w, `{"portfolios":[{"id":42,"name":"Dividenden"}]}`)
		case "/portfolios/42/import":
			uploads++
			_ = json.NewDecoder(r.Body).Decode(&upload)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	db, err := persistence.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	user, person, err := auth.EnsureDevUser(context.Background(), db)
	if err != nil {
		t.Fatalf("EnsureDevUser: %v", err)
	}
	ctx := auth.WithPerson(auth.WithUser(context.Background(), user), person)
	schema := NewSchema(db, &quotes.Updater{DB: db, Registry: quotes.NewRegistry()}, WithDivvyDiaryURL(srv.URL))

	execExpectError(t, schema, ctx, `mutation { setDivvyDiaryKey(key: "typo") { configured } }`, nil)
	if exec(t, schema, ctx, `{ divvyDiary { configured } }`, nil)["divvyDiary"].(map[string]any)["configured"] != false {
		t.Fatal("a refused key must not be stored")
	}
	data := exec(t, schema, ctx, `mutation { setDivvyDiaryKey(key: " good-key ") { configured portfolios { id name } } }`, nil)["setDivvyDiaryKey"].(map[string]any)
	if data["configured"] != true || data["portfolios"].([]any)[0].(map[string]any)["id"] != "42" {
		t.Fatalf("setDivvyDiaryKey() = %v", data)
	}

	account := exec(t, schema, ctx, `mutation { createCashAccount(input: { displayName: "Giro", currency: "EUR" }) { id } }`, nil)["createCashAccount"].(map[string]any)["id"]
	portfolio := exec(t, schema, ctx, `mutation ($a: ID!) { createPortfolio(input: { displayName: "Depot", cashAccountID: $a }) { id } }`, map[string]any{"a": account})["createPortfolio"].(map[string]any)["id"]
	asset := exec(t, schema, ctx, `mutation { createAsset(input: { displayName: "Coca-Cola", identifiers: [{ kind: "ISIN", value: "US1912161007" }] }) { id } }`, nil)["createAsset"].(map[string]any)["id"]
	noISIN := exec(t, schema, ctx, `mutation { createAsset(input: { displayName: "Unlisted" }) { id } }`, nil)["createAsset"].(map[string]any)["id"]
	vars := map[string]any{"p": portfolio, "a": account, "s": asset, "n": noISIN}
	exec(t, schema, ctx, `mutation ($a: ID!) { createTransaction(input: { type: DEPOSIT_CASH, time: "2026-01-01T00:00:00Z", currency: "EUR", cashAccountID: $a, cashDelta: 1000000 }) { id } }`, vars)
	buy := exec(t, schema, ctx, `mutation ($p: ID!, $a: ID!, $s: ID!) { createTransaction(input: { type: BUY, time: "2026-01-02T00:00:00Z", currency: "EUR", portfolioID: $p, cashAccountID: $a, assetID: $s, units: 10, price: "50.00", fees: 150 }) { id } }`, vars)["createTransaction"].(map[string]any)["id"]
	exec(t, schema, ctx, `mutation ($p: ID!, $a: ID!, $s: ID!) { createTransaction(input: { type: SELL, time: "2026-02-02T09:30:00Z", currency: "EUR", portfolioID: $p, cashAccountID: $a, assetID: $s, units: 4, price: "60.00" }) { id } }`, vars)
	exec(t, schema, ctx, `mutation ($p: ID!, $a: ID!, $n: ID!) { createTransaction(input: { type: BUY, time: "2026-01-03T00:00:00Z", currency: "EUR", portfolioID: $p, cashAccountID: $a, assetID: $n, units: 1, price: "100.00" }) { id } }`, vars)

	execExpectError(t, schema, ctx, `mutation ($p: ID!) { syncDivvyDiary(portfolioID: $p) { securities } }`, vars)
	linked := exec(t, schema, ctx, `mutation ($p: ID!) { linkDivvyDiaryPortfolio(portfolioID: $p, divvyDiaryPortfolioID: "42") { divvyDiaryPortfolioID } }`, vars)
	if linked["linkDivvyDiaryPortfolio"].(map[string]any)["divvyDiaryPortfolioID"] != "42" {
		t.Fatalf("linkDivvyDiaryPortfolio() = %v", linked)
	}

	sync := exec(t, schema, ctx, `mutation ($p: ID!) { syncDivvyDiary(portfolioID: $p) { securities activities } }`, vars)["syncDivvyDiary"].(map[string]any)
	if sync["securities"] != 1.0 || sync["activities"] != 2.0 || uploads != 1 {
		t.Fatalf("syncDivvyDiary() = %v after %d uploads; the security without an ISIN must be left out", sync, uploads)
	}
	h := upload.Securities[0]
	if h.ISIN != "US1912161007" || h.Quantity != 6 || h.BuyIn == nil {
		t.Errorf("holding = %+v, want 6 units of US1912161007 with a purchase price", h)
	}
	b := upload.Activities[0]
	if b.Type != "BUY" || b.Quantity != 10 || b.Amount != 500 || b.Fees != 1.5 || b.Reference != buy || b.Datetime != "2026-01-02T12:00:00Z" {
		t.Errorf("purchase sent = %+v", b)
	}
	if s := upload.Activities[1]; s.Type != "SELL" || s.Datetime != "2026-02-02T09:30:00Z" || s.Amount != 240 {
		t.Errorf("sale sent = %+v", s)
	}

	exec(t, schema, ctx, `mutation { setDivvyDiaryKey(key: null) { configured } }`, nil)
	if exec(t, schema, ctx, `{ divvyDiary { configured } }`, nil)["divvyDiary"].(map[string]any)["configured"] != false {
		t.Error("the key should be gone after removing it")
	}
}

func TestAnnouncedDividends(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/session":
			_, _ = io.WriteString(w, `{"portfolios":[]}`)
		case "/symbols/DE0005557508":
			_, _ = io.WriteString(w, `{"dividends":[
				{"exDate":"2026-03-01","payDate":"2026-03-15","amount":0.5,"currency":"EUR"},
				{"exDate":"2026-09-01","payDate":"2026-09-15","amount":0.5,"currency":"EUR"},
				{"exDate":"2025-09-01","payDate":"2025-09-15","amount":0.4,"currency":"EUR"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	db, err := persistence.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	user, person, err := auth.EnsureDevUser(context.Background(), db)
	if err != nil {
		t.Fatalf("EnsureDevUser: %v", err)
	}
	ctx := auth.WithPerson(auth.WithUser(context.Background(), user), person)
	schema := NewSchema(db, &quotes.Updater{DB: db, Registry: quotes.NewRegistry()}, WithDivvyDiaryURL(srv.URL))

	exec(t, schema, ctx, `mutation { setDivvyDiaryKey(key: "k") { configured } }`, nil)
	account := exec(t, schema, ctx, `mutation { createCashAccount(input: { displayName: "Giro", currency: "EUR" }) { id } }`, nil)["createCashAccount"].(map[string]any)["id"]
	portfolio := exec(t, schema, ctx, `mutation ($a: ID!) { createPortfolio(input: { displayName: "Depot", cashAccountID: $a }) { id } }`, map[string]any{"a": account})["createPortfolio"].(map[string]any)["id"]
	asset := exec(t, schema, ctx, `mutation { createAsset(input: { displayName: "Telekom", identifiers: [{ kind: "ISIN", value: "DE0005557508" }] }) { id } }`, nil)["createAsset"].(map[string]any)["id"]
	vars := map[string]any{"p": portfolio, "a": account, "s": asset}
	exec(t, schema, ctx, `mutation ($a: ID!) { createTransaction(input: { type: DEPOSIT_CASH, time: "2026-01-01T00:00:00Z", currency: "EUR", cashAccountID: $a, cashDelta: 100000 }) { id } }`, vars)
	exec(t, schema, ctx, `mutation ($p: ID!, $a: ID!, $s: ID!) { createTransaction(input: { type: BUY, time: "2026-01-02T00:00:00Z", currency: "EUR", portfolioID: $p, cashAccountID: $a, assetID: $s, units: 10, price: "20.00" }) { id } }`, vars)
	exec(t, schema, ctx, `mutation ($p: ID!, $a: ID!, $s: ID!) { createTransaction(input: { type: SELL, time: "2026-06-01T00:00:00Z", currency: "EUR", portfolioID: $p, cashAccountID: $a, assetID: $s, units: 4, price: "22.00" }) { id } }`, vars)
	exec(t, schema, ctx, `mutation ($p: ID!, $a: ID!, $s: ID!) { createTransaction(input: { type: DIVIDEND, time: "2026-03-17T00:00:00Z", currency: "EUR", portfolioID: $p, cashAccountID: $a, assetID: $s, cashDelta: 368 }) { id } }`, vars)

	r := &RootResolver{db: db, divvyDiaryURL: srv.URL}
	if n, err := r.refreshDividendAnnouncements(ctx); err != nil || n != 1 {
		t.Fatalf("refreshDividendAnnouncements() = %d, %v; want 1 security", n, err)
	}

	got := exec(t, schema, ctx, `{ announcedDividends(from: "2026-01-01T00:00:00Z", to: "2027-01-01T00:00:00Z") { payDate units perShare amount { amount currency } booked asset { displayName } } }`, nil)["announcedDividends"].([]any)
	if len(got) != 2 {
		t.Fatalf("announcedDividends() = %v, want the two paid in 2026", got)
	}
	byDate := map[string]map[string]any{}
	for _, g := range got {
		d := g.(map[string]any)
		byDate[d["payDate"].(string)[:10]] = d
	}
	march, sept := byDate["2026-03-15"], byDate["2026-09-15"]
	if march["units"] != 10.0 || march["amount"].(map[string]any)["amount"] != 500.0 || march["booked"] != true {
		t.Errorf("March dividend = %v, want 10 units, 5.00 EUR, booked", march)
	}
	if sept["units"] != 6.0 || sept["amount"].(map[string]any)["amount"] != 300.0 || sept["booked"] != false {
		t.Errorf("September dividend = %v, want 6 units after the sale, 3.00 EUR, not booked", sept)
	}
}
