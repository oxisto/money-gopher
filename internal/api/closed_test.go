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

// TestClosedPositions lists a security bought and sold out again, with
// when it left and what it earned, and leaves the one still held out.
func TestClosedPositions(t *testing.T) {
	db, err := persistence.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB() error = %v", err)
	}
	t.Cleanup(func() { db.Close() })
	user, person, err := auth.EnsureDevUser(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	schema, ctx := NewSchema(db, &quotes.Updater{DB: db, Registry: quotes.NewRegistry()}), auth.WithPerson(auth.WithUser(context.Background(), user), person)

	data := exec(t, schema, ctx, `mutation {
		createCashAccount(input: { displayName: "Giro", currency: "EUR" }) { id }
		sold: createAsset(input: { displayName: "Sold AG", kind: STOCK, listings: [{ ticker: "SLD", currency: "EUR" }] }) { id }
		kept: createAsset(input: { displayName: "Kept AG", kind: STOCK, listings: [{ ticker: "KPT", currency: "EUR" }] }) { id }
	}`, nil)
	accountID := data["createCashAccount"].(map[string]any)["id"].(string)
	soldID := data["sold"].(map[string]any)["id"].(string)
	keptID := data["kept"].(map[string]any)["id"].(string)
	data = exec(t, schema, ctx, `mutation ($account: ID!) {
		createPortfolio(input: { displayName: "Depot", cashAccountID: $account }) { id }
	}`, map[string]any{"account": accountID})
	portfolioID := data["createPortfolio"].(map[string]any)["id"].(string)

	price := func(s string) persistence.Decimal { d, _ := persistence.NewDecimal(s); return d }
	for _, tx := range []persistence.CreateTransactionParams{
		{ID: "b1", Type: "BUY", Time: time.Date(2025, 2, 1, 0, 0, 0, 0, time.UTC), SecurityID: sql.NullString{String: soldID, Valid: true}, Units: 10, Price: price("100"), CashDelta: -100000},
		{ID: "d1", Type: "DIVIDEND", Time: time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC), SecurityID: sql.NullString{String: soldID, Valid: true}, CashDelta: 500},
		{ID: "s1", Type: "SELL", Time: time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC), SecurityID: sql.NullString{String: soldID, Valid: true}, Units: 10, Price: price("120"), Fees: 100, CashDelta: 119900},
		{ID: "b2", Type: "BUY", Time: time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC), SecurityID: sql.NullString{String: keptID, Valid: true}, Units: 5, Price: price("50"), CashDelta: -25000},
	} {
		tx.PortfolioID = sql.NullString{String: portfolioID, Valid: true}
		tx.CashAccountID = sql.NullString{String: accountID, Valid: true}
		tx.Currency = "EUR"
		if _, err := db.CreateTransaction(ctx, tx); err != nil {
			t.Fatal(err)
		}
	}

	data = exec(t, schema, ctx, `query ($id: ID!) {
		portfolio(id: $id) { snapshot { closedPositions {
			asset { displayName } closedAt realized { amount } income { amount } costs { amount } total { amount }
		} } }
	}`, map[string]any{"id": portfolioID})
	closed := data["portfolio"].(map[string]any)["snapshot"].(map[string]any)["closedPositions"].([]any)
	if len(closed) != 1 {
		t.Fatalf("closedPositions = %v, want the sold one only", closed)
	}
	c := closed[0].(map[string]any)
	amount := func(field string) float64 { return c[field].(map[string]any)["amount"].(float64) }
	if c["asset"].(map[string]any)["displayName"] != "Sold AG" || c["closedAt"].(string)[:10] != "2025-09-01" {
		t.Errorf("closed = %v", c)
	}
	// The sale's detail on the realized gains: units, proceeds after its
	// fee, cost basis, fees and taxes; a payout carries none of it.
	entries := exec(t, schema, ctx, `query {
		realizedGains(from: "2025-01-01T00:00:00Z", to: "2026-01-01T00:00:00Z") {
			entries { type units proceeds { amount } costBasis { amount } fees { amount } taxes { amount } amount { amount } }
		}
	}`, nil)["realizedGains"].(map[string]any)["entries"].([]any)
	for _, e := range entries {
		entry := e.(map[string]any)
		if entry["type"] == "SELL" {
			if entry["units"].(float64) != 10 || entry["proceeds"].(map[string]any)["amount"].(float64) != 119900 || entry["costBasis"].(map[string]any)["amount"].(float64) != 100000 || entry["fees"].(map[string]any)["amount"].(float64) != 100 || entry["amount"].(map[string]any)["amount"].(float64) != 19900 {
				t.Errorf("sale entry = %v", entry)
			}
		} else if entry["units"] != nil || entry["proceeds"] != nil {
			t.Errorf("payout entry carries sale detail: %v", entry)
		}
	}
	if amount("realized") != 20000 || amount("income") != 500 || amount("costs") != 100 || amount("total") != 20400 {
		t.Errorf("returns = realized %v income %v costs %v total %v, want 20000, 500, 100, 20400", amount("realized"), amount("income"), amount("costs"), amount("total"))
	}
}
