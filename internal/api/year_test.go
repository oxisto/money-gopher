package api

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/oxisto/money-gopher/internal/auth"
	"github.com/oxisto/money-gopher/internal/persistence"
	"github.com/oxisto/money-gopher/internal/quotes"
)

// TestNetWorthAt_HoldingsAndAllocation values what is held at a past
// time by kind, the account balance of that time included, and asks what
// each security earned over the year.
func TestNetWorthAt_HoldingsAndAllocation(t *testing.T) {
	db, err := persistence.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB() error = %v", err)
	}
	t.Cleanup(func() { db.Close() })
	user, person, err := auth.EnsureDevUser(context.Background(), db)
	if err != nil {
		t.Fatalf("EnsureDevUser() error = %v", err)
	}
	schema, ctx := NewSchema(db, &quotes.Updater{DB: db, Registry: quotes.NewRegistry()}), auth.WithPerson(auth.WithUser(context.Background(), user), person)

	data := exec(t, schema, ctx, `mutation {
		createCashAccount(input: { displayName: "Giro", currency: "EUR" }) { id }
		createAsset(input: {
			displayName: "Test AG", kind: STOCK
			listings: [{ ticker: "TST", currency: "EUR" }]
		}) { id listings { id } }
	}`, nil)
	accountID := data["createCashAccount"].(map[string]any)["id"].(string)
	security := data["createAsset"].(map[string]any)
	assetID := security["id"].(string)
	listingID := security["listings"].([]any)[0].(map[string]any)["id"].(string)
	data = exec(t, schema, ctx, `mutation ($account: ID!) {
		createPortfolio(input: { displayName: "Depot", cashAccountID: $account }) { id }
	}`, map[string]any{"account": accountID})
	portfolioID := data["createPortfolio"].(map[string]any)["id"].(string)

	price, _ := persistence.NewDecimal("100")
	if _, err := db.CreateTransaction(ctx, persistence.CreateTransactionParams{
		ID: "buy", Type: "BUY", Time: time.Date(2025, 6, 1, 10, 0, 0, 0, time.UTC),
		PortfolioID:   sql.NullString{String: portfolioID, Valid: true},
		SecurityID:    sql.NullString{String: assetID, Valid: true},
		CashAccountID: sql.NullString{String: accountID, Valid: true},
		Units:         10, Price: price, CashDelta: -100000, Currency: "EUR",
	}); err != nil {
		t.Fatal(err)
	}
	quoted, _ := persistence.NewDecimal("120")
	if err := db.CreateQuote(ctx, persistence.CreateQuoteParams{ListingID: listingID, Time: time.Date(2025, 12, 30, 17, 0, 0, 0, time.UTC), Price: quoted}); err != nil {
		t.Fatal(err)
	}

	data = exec(t, schema, ctx, `query {
		netWorthAt(times: ["2025-12-31T23:59:59Z"]) {
			holdings { asset { displayName } units value { amount } }
			allocation { kind value { amount } }
		}
		securityReturns(from: "2024-12-31T23:59:59Z", to: "2025-12-31T23:59:59Z") {
			asset { displayName }
			returns { valueChange { amount } total { amount } }
		}
	}`, nil)
	point := data["netWorthAt"].([]any)[0].(map[string]any)
	holdings := point["holdings"].([]any)
	if len(holdings) != 1 {
		t.Fatalf("holdings = %v, want one", holdings)
	}
	h := holdings[0].(map[string]any)
	if h["units"].(float64) != 10 || h["value"].(map[string]any)["amount"].(float64) != 120000 {
		t.Errorf("holding = %v, want 10 units worth 120000", h)
	}
	got := map[string]float64{}
	for _, s := range point["allocation"].([]any) {
		slice := s.(map[string]any)
		got[slice["kind"].(string)] = slice["value"].(map[string]any)["amount"].(float64)
	}
	if got["STOCK"] != 120000 || got["CASH"] != -100000 || len(got) != 2 {
		t.Errorf("allocation = %v, want STOCK 120000 and CASH -100000", got)
	}

	// A property's payout is rent, apart from the dividends.
	flatID := exec(t, schema, ctx, `mutation {
		createAsset(input: { displayName: "Flat", kind: PROPERTY, listings: [{ ticker: "FLAT", currency: "EUR" }] }) { id }
	}`, nil)["createAsset"].(map[string]any)["id"].(string)
	for i, params := range []persistence.CreateTransactionParams{
		{Type: "DIVIDEND", Time: time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC), SecurityID: sql.NullString{String: flatID, Valid: true}, CashDelta: 35000},
		{Type: "DIVIDEND", Time: time.Date(2025, 8, 1, 0, 0, 0, 0, time.UTC), SecurityID: sql.NullString{String: assetID, Valid: true}, CashDelta: 1000},
	} {
		params.ID, params.Currency = "pay"+string(rune('a'+i)), "EUR"
		params.PortfolioID = sql.NullString{String: portfolioID, Valid: true}
		params.CashAccountID = sql.NullString{String: accountID, Valid: true}
		if _, err := db.CreateTransaction(ctx, params); err != nil {
			t.Fatal(err)
		}
	}
	// The flat's rent is taxed with the income at the rate assumed on it.
	exec(t, schema, ctx, `mutation ($id: ID!) { updateAsset(id: $id, input: { taxRate: 0.42 }) { taxRate } }`, map[string]any{"id": flatID})
	gains := exec(t, schema, ctx, `query {
		realizedGains(from: "2025-01-01T00:00:00Z", to: "2026-01-01T00:00:00Z") {
			dividends { amount } rent { amount } rentTax { amount } total { amount }
		}
	}`, nil)["realizedGains"].(map[string]any)
	amount := func(field string) float64 { return gains[field].(map[string]any)["amount"].(float64) }
	if amount("dividends") != 1000 || amount("rent") != 35000 || amount("rentTax") != 14700 || amount("total") != 36000 {
		t.Errorf("realizedGains = %v, want dividends 1000, rent 35000, rentTax 14700, total 36000", gains)
	}

	movers := data["securityReturns"].([]any)
	if len(movers) != 1 {
		t.Fatalf("securityReturns = %v, want one", movers)
	}
	m := movers[0].(map[string]any)
	if m["asset"].(map[string]any)["displayName"] != "Test AG" || m["returns"].(map[string]any)["valueChange"].(map[string]any)["amount"].(float64) != 20000 {
		t.Errorf("mover = %v, want Test AG with a value change of 20000", m)
	}
}
