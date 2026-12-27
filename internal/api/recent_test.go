package api

import (
	"testing"
)

// The Overview asks for the newest few transactions across accounts and
// depots; a depot purchase sits on both and must count once.
func TestRecentTransactions(t *testing.T) {
	schema, ctx := newTestSchema(t)

	acct := exec(t, schema, ctx, `mutation { createCashAccount(input: {displayName: "Giro", currency: "EUR"}) { id } }`, nil)["createCashAccount"].(map[string]any)["id"]
	for i, day := range []string{"2026-01-05", "2026-03-01", "2026-02-10"} {
		exec(t, schema, ctx, `mutation($a: ID!, $t: Time!, $amount: Int!) { createTransaction(input: {type: DEPOSIT_CASH, time: $t, currency: "EUR", cashAccountID: $a, cashDelta: $amount}) { id } }`,
			map[string]any{"a": acct, "t": day + "T12:00:00Z", "amount": 100 * (i + 1)})
	}

	data := exec(t, schema, ctx, `{ recentTransactions(limit: 2) { time } }`, nil)
	got := data["recentTransactions"].([]any)
	if len(got) != 2 {
		t.Fatalf("got %d transactions, want 2", len(got))
	}
	if first := got[0].(map[string]any)["time"].(string); first[:10] != "2026-03-01" {
		t.Errorf("newest first: got %s, want 2026-03-01", first)
	}
	if second := got[1].(map[string]any)["time"].(string); second[:10] != "2026-02-10" {
		t.Errorf("second: got %s, want 2026-02-10", second)
	}

	if all := exec(t, schema, ctx, `{ recentTransactions(limit: 1000) { id } }`, nil)["recentTransactions"].([]any); len(all) != 3 {
		t.Errorf("limit above the cap: got %d, want all 3", len(all))
	}
}
