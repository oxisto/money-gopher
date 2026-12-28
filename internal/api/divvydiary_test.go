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
			Taxes     float64 `json:"taxes"`
			Accrued   float64 `json:"accruedInterest"`
			Datetime  string  `json:"datetime"`
			Reference string  `json:"brokerReference"`
		} `json:"activities"`
	}
	uploads := 0
	accepted := "good-key"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != accepted {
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

	// The key belongs to the login: another person it may see is connected too.
	otherID := exec(t, schema, ctx, `mutation { createPerson(displayName: "Household") { id } }`, nil)["createPerson"].(map[string]any)["id"].(string)
	otherPerson, err := db.GetPerson(context.Background(), otherID)
	if err != nil {
		t.Fatal(err)
	}
	asOther := auth.WithPerson(auth.WithUser(context.Background(), user), otherPerson)
	if exec(t, schema, asOther, `{ divvyDiary { configured } }`, nil)["divvyDiary"].(map[string]any)["configured"] != true {
		t.Error("another person of the same login should share its DivvyDiary key")
	}

	account := exec(t, schema, ctx, `mutation { createCashAccount(input: { displayName: "Giro", currency: "EUR" }) { id } }`, nil)["createCashAccount"].(map[string]any)["id"]
	portfolio := exec(t, schema, ctx, `mutation ($a: ID!) { createPortfolio(input: { displayName: "Depot", cashAccountID: $a }) { id } }`, map[string]any{"a": account})["createPortfolio"].(map[string]any)["id"]
	asset := exec(t, schema, ctx, `mutation { createAsset(input: { displayName: "Coca-Cola", identifiers: [{ kind: "ISIN", value: "US1912161007" }] }) { id } }`, nil)["createAsset"].(map[string]any)["id"]
	noISIN := exec(t, schema, ctx, `mutation { createAsset(input: { displayName: "Unlisted" }) { id } }`, nil)["createAsset"].(map[string]any)["id"]
	vars := map[string]any{"p": portfolio, "a": account, "s": asset, "n": noISIN}
	exec(t, schema, ctx, `mutation ($a: ID!) { createTransaction(input: { type: DEPOSIT_CASH, time: "2026-01-01T00:00:00Z", currency: "EUR", cashAccountID: $a, cashDelta: 1000000 }) { id } }`, vars)
	buy := exec(t, schema, ctx, `mutation ($p: ID!, $a: ID!, $s: ID!) { createTransaction(input: { type: BUY, time: "2026-01-02T00:00:00Z", currency: "EUR", portfolioID: $p, cashAccountID: $a, assetID: $s, units: 10, price: "50.00", fees: 150 }) { id } }`, vars)["createTransaction"].(map[string]any)["id"]
	exec(t, schema, ctx, `mutation ($p: ID!, $a: ID!, $s: ID!) { createTransaction(input: { type: SELL, time: "2026-02-02T09:30:00Z", currency: "EUR", portfolioID: $p, cashAccountID: $a, assetID: $s, units: 4, price: "60.00", fees: -250, taxes: -80 }) { id } }`, vars)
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
	// Negative fees are what the sale brought in beyond its price, accrued
	// interest to DivvyDiary, which refuses fees or taxes below zero.
	if s := upload.Activities[1]; s.Type != "SELL" || s.Datetime != "2026-02-02T09:30:00Z" || s.Amount != 240 || s.Fees != 0 || s.Accrued != 2.5 || s.Taxes != 0 {
		t.Errorf("sale sent = %+v, want fees 0, accrued interest 2.50, taxes 0", s)
	}

	// A second depot linked to the same DivvyDiary portfolio goes up with
	// the first, whichever is synced: the import replaces the portfolio.
	other := exec(t, schema, ctx, `mutation ($a: ID!) { createPortfolio(input: { displayName: "Second", cashAccountID: $a }) { id } }`, vars)["createPortfolio"].(map[string]any)["id"]
	telekom := exec(t, schema, ctx, `mutation { createAsset(input: { displayName: "Telekom", identifiers: [{ kind: "ISIN", value: "DE0005557508" }] }) { id } }`, nil)["createAsset"].(map[string]any)["id"]
	exec(t, schema, ctx, `mutation ($p: ID!, $a: ID!, $s: ID!) { createTransaction(input: { type: BUY, time: "2026-03-02T00:00:00Z", currency: "EUR", portfolioID: $p, cashAccountID: $a, assetID: $s, units: 5, price: "20.00" }) { id } }`, map[string]any{"p": other, "a": account, "s": telekom})
	exec(t, schema, ctx, `mutation ($p: ID!) { linkDivvyDiaryPortfolio(portfolioID: $p, divvyDiaryPortfolioID: "42") { id } }`, map[string]any{"p": other})
	both := exec(t, schema, ctx, `mutation ($p: ID!) { syncDivvyDiary(portfolioID: $p) { securities activities } }`, map[string]any{"p": other})["syncDivvyDiary"].(map[string]any)
	if both["securities"] != 2.0 || both["activities"] != 3.0 || len(upload.Securities) != 2 {
		t.Errorf("syncing the second depot = %v with %d securities sent, want both depots: 2 securities, 3 trades", both, len(upload.Securities))
	}

	// DivvyDiary stops accepting the stored key: the page still loads,
	// with no portfolios and a note why. A fresh schema has no cache.
	accepted = "rotated"
	fresh := NewSchema(db, &quotes.Updater{DB: db, Registry: quotes.NewRegistry()}, WithDivvyDiaryURL(srv.URL))
	dd := exec(t, fresh, ctx, `{ divvyDiary { configured portfolios { id } error } }`, nil)["divvyDiary"].(map[string]any)
	if dd["configured"] != true || len(dd["portfolios"].([]any)) != 0 || dd["error"] == nil {
		t.Errorf("divvyDiary with a rejected key = %v, want configured, no portfolios, an error note", dd)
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
			_, _ = io.WriteString(w, `{"portfolios":[],"taxes":true,"taxesType":"homo","defaultTaxRate":0.25}`)
		case "/symbols/DE000BASF111":
			_, _ = io.WriteString(w, `{"dividends":[{"exDate":"2026-10-01","payDate":"2026-10-05","amount":1.0,"currency":"EUR","forecast":true}]}`)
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
	basf := exec(t, schema, ctx, `mutation { createAsset(input: { displayName: "BASF", identifiers: [{ kind: "ISIN", value: "DE000BASF111" }] }) { id } }`, nil)["createAsset"].(map[string]any)["id"]
	exec(t, schema, ctx, `mutation ($p: ID!, $a: ID!, $s: ID!) { createTransaction(input: { type: BUY, time: "2026-02-02T00:00:00Z", currency: "EUR", portfolioID: $p, cashAccountID: $a, assetID: $s, units: 20, price: "40.00" }) { id } }`, map[string]any{"p": portfolio, "a": account, "s": basf})

	r := &RootResolver{db: db, divvyDiaryURL: srv.URL}
	if n, err := r.refreshDividendAnnouncements(ctx); err != nil || n != 2 {
		t.Fatalf("refreshDividendAnnouncements() = %d, %v; want 2 securities", n, err)
	}

	query := `{ announcedDividends(from: "2026-01-01T00:00:00Z", to: "2027-01-01T00:00:00Z") { payDate units gross { amount } amount { amount } basis forecast booked } }`
	byDate := func() map[string]map[string]any {
		out := map[string]map[string]any{}
		for _, g := range exec(t, schema, ctx, query, nil)["announcedDividends"].([]any) {
			d := g.(map[string]any)
			out[d["payDate"].(string)[:10]] = d
		}
		return out
	}
	cents := func(d map[string]any, field string) any { return d[field].(map[string]any)["amount"] }

	got := byDate()
	if len(got) != 3 {
		t.Fatalf("announcedDividends() = %v, want the three paid in 2026", got)
	}
	march, sept, oct := got["2026-03-15"], got["2026-09-15"], got["2026-10-05"]
	if march["units"] != 10.0 || cents(march, "gross") != 500.0 || cents(march, "amount") != 368.0 || march["booked"] != true {
		t.Errorf("March dividend = %v, want 10 units, 5.00 gross, 3.68 as booked, booked", march)
	}
	// The March payout kept 73.6 % of the gross: September is expected likewise.
	if sept["units"] != 6.0 || cents(sept, "gross") != 300.0 || cents(sept, "amount") != 221.0 || sept["basis"] != "PAST_PAYOUTS" || sept["booked"] != false {
		t.Errorf("September dividend = %v, want 6 units, 3.00 gross, 2.21 from past payouts", sept)
	}
	// BASF has no payout yet: DivvyDiary's 25 % applies.
	if cents(oct, "gross") != 2000.0 || cents(oct, "amount") != 1500.0 || oct["basis"] != "DIVVYDIARY_TAX" || oct["forecast"] != true {
		t.Errorf("October dividend = %v, want 20.00 gross, 15.00 with DivvyDiary's tax, a forecast", oct)
	}

	exec(t, schema, ctx, `mutation { setDivvyDiaryKey(key: null) { configured } }`, nil)
	if oct := byDate()["2026-10-05"]; cents(oct, "amount") != 2000.0 || oct["basis"] != "GROSS" {
		t.Errorf("October dividend without a key = %v, want the gross", oct)
	}
}
