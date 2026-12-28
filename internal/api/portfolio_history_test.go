package api

import (
	"testing"
	"time"
)

func TestPortfolioHistory(t *testing.T) {
	schema, ctx := newTestSchema(t)
	account := exec(t, schema, ctx, `mutation { createCashAccount(input: { displayName: "Giro", currency: "EUR" }) { id } }`, nil)["createCashAccount"].(map[string]any)["id"]
	portfolio := exec(t, schema, ctx, `mutation ($a: ID!) { createPortfolio(input: { displayName: "Depot", cashAccountID: $a }) { id } }`, map[string]any{"a": account})["createPortfolio"].(map[string]any)["id"]
	asset := exec(t, schema, ctx, `mutation { createAsset(input: { displayName: "Telekom" }) { id } }`, nil)["createAsset"].(map[string]any)["id"]
	vars := map[string]any{"p": portfolio, "a": account, "s": asset}
	now := time.Now().UTC()
	buy := now.AddDate(0, -6, 0).Format(time.RFC3339)
	sell := now.AddDate(0, 0, -30).Format(time.RFC3339)
	exec(t, schema, ctx, `mutation ($a: ID!) { createTransaction(input: { type: DEPOSIT_CASH, time: "2020-01-01T00:00:00Z", currency: "EUR", cashAccountID: $a, cashDelta: 100000 }) { id } }`, vars)
	exec(t, schema, ctx, `mutation ($p: ID!, $a: ID!, $s: ID!, $t: Time!) { createTransaction(input: { type: BUY, time: $t, currency: "EUR", portfolioID: $p, cashAccountID: $a, assetID: $s, units: 10, price: "20.00" }) { id } }`, map[string]any{"p": portfolio, "a": account, "s": asset, "t": buy})
	exec(t, schema, ctx, `mutation ($p: ID!, $a: ID!, $s: ID!, $t: Time!) { createTransaction(input: { type: SELL, time: $t, currency: "EUR", portfolioID: $p, cashAccountID: $a, assetID: $s, units: 4, price: "20.00" }) { id } }`, map[string]any{"p": portfolio, "a": account, "s": asset, "t": sell})

	points := exec(t, schema, ctx, `query ($p: ID!) { portfolio(id: $p) { history(period: ONE_YEAR, points: 13) { time marketValue { amount } purchaseValue { amount } } } }`, map[string]any{"p": portfolio})["portfolio"].(map[string]any)["history"].([]any)
	if len(points) != 13 {
		t.Fatalf("history has %d points, want 13", len(points))
	}
	value := func(i int) float64 { return points[i].(map[string]any)["marketValue"].(map[string]any)["amount"].(float64) }
	cost := func(i int) float64 { return points[i].(map[string]any)["purchaseValue"].(map[string]any)["amount"].(float64) }
	if value(0) != 0 || cost(0) != 0 {
		t.Errorf("a year ago, before the purchase: value %v cost %v, want 0", value(0), cost(0))
	}
	if value(8) != 20000 || cost(8) != 20000 {
		t.Errorf("after the purchase: value %v cost %v, want 200.00 (no quotes: valued at the purchase price)", value(8), cost(8))
	}
	// As of the day after the purchase, the past month ends with the
	// whole position: nothing sold yet.
	at := now.AddDate(0, -6, 1).Format(time.RFC3339)
	past := exec(t, schema, ctx, `query ($p: ID!, $at: Time!) { portfolio(id: $p) { history(period: ONE_MONTH, points: 5, at: $at) { time marketValue { amount } } snapshot(time: $at) { returns(period: ONE_MONTH) { to } } } }`, map[string]any{"p": portfolio, "at": at})["portfolio"].(map[string]any)
	pastPoints := past["history"].([]any)
	if v := pastPoints[4].(map[string]any)["marketValue"].(map[string]any)["amount"].(float64); v != 20000 {
		t.Errorf("as of the day after the purchase: value %v, want 200.00", v)
	}
	if got := pastPoints[4].(map[string]any)["time"]; got != at {
		t.Errorf("history as of %s ends at %v", at, got)
	}
	if last := len(points) - 1; value(last) != 12000 || cost(last) != 12000 {
		t.Errorf("now, after selling 4: value %v cost %v, want 120.00", value(last), cost(last))
	}
}
