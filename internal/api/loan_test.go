package api

import (
	"strings"
	"testing"
)

// TestLoanRepayment books a loan's first months and asks for its
// repayment: the months so far from the bookings and, with the terms, the
// forecast of an annuity and of an endfällig loan.
func TestLoanRepayment(t *testing.T) {
	schema, ctx := newTestSchema(t)
	h := transferHelpers{t, schema, ctx}
	loan := h.account("Kredit", "LOAN", nil)
	book := func(typ, day string, delta int) {
		exec(t, schema, ctx, `mutation ($typ: TransactionType!, $acct: ID!, $time: Time!, $delta: Int!) {
			createTransaction(input: { type: $typ, time: $time, currency: "EUR", cashAccountID: $acct, cashDelta: $delta }) { id }
		}`, map[string]any{"typ": typ, "acct": loan, "time": day + "T00:00:00Z", "delta": delta})
	}
	book("WITHDRAW_CASH", "2026-09-10", -10000000) // 100,000.00 paid out
	book("INTEREST", "2026-09-30", -20000)
	book("DEPOSIT_CASH", "2026-10-30", 100000)
	book("INTEREST", "2026-10-31", -30000)

	exec(t, schema, ctx, `mutation ($id: ID!) { setLoanTerms(accountID: $id, terms: { type: ANNUITY, rate: "3.6", payment: 100000, until: "2035-10-31T00:00:00Z" }) { id } }`, map[string]any{"id": loan})
	q := `query ($id: ID!) { cashAccount(id: $id) { loanTerms { type rate payment { amount } }
		repayment { months { month paid { amount } interest { amount } repayment { amount } debt { amount } }
			forecast { month interest { amount } repayment { amount } debt { amount } }
			impliedRate debtAtUntil { amount } payoffMonth neverPaidOff } } }`
	data := exec(t, schema, ctx, q, map[string]any{"id": loan})
	acct := data["cashAccount"].(map[string]any)
	if terms := acct["loanTerms"].(map[string]any); terms["type"] != "ANNUITY" || !strings.HasPrefix(terms["rate"].(string), "3.6") {
		t.Errorf("loanTerms = %v", terms)
	}
	rep := acct["repayment"].(map[string]any)
	months := rep["months"].([]any)
	oct := months[len(months)-1].(map[string]any)
	if oct["repayment"].(map[string]any)["amount"] != 70000.0 || oct["debt"].(map[string]any)["amount"] != 9950000.0 {
		t.Errorf("October = %v, want 700.00 repaid of 1,000.00 and 99,500.00 owed", oct)
	}
	forecast := rep["forecast"].([]any)
	first := forecast[0].(map[string]any)
	// November: 3.6 % of 99,500.00 a month is 298.50.
	if first["month"].(string)[:7] != "2026-11" || first["interest"].(map[string]any)["amount"] != 29850.0 {
		t.Errorf("first forecast month = %v", first)
	}
	if rep["payoffMonth"] == nil || rep["neverPaidOff"] != false || rep["debtAtUntil"] == nil {
		t.Errorf("repayment = payoff %v never %v at until %v", rep["payoffMonth"], rep["neverPaidOff"], rep["debtAtUntil"])
	}
	if r, ok := rep["impliedRate"].(float64); !ok || r < 3.59 || r > 3.61 {
		t.Errorf("impliedRate = %v, want about 3.6", rep["impliedRate"])
	}

	// Endfällig: interest only until it falls due, the debt unchanged.
	exec(t, schema, ctx, `mutation ($id: ID!) { setLoanTerms(accountID: $id, terms: { type: INTEREST_ONLY, rate: "2.4", until: "2027-02-28T00:00:00Z" }) { id } }`, map[string]any{"id": loan})
	rep = exec(t, schema, ctx, q, map[string]any{"id": loan})["cashAccount"].(map[string]any)["repayment"].(map[string]any)
	forecast = rep["forecast"].([]any)
	if len(forecast) != 4 || rep["debtAtUntil"].(map[string]any)["amount"] != 9950000.0 {
		t.Errorf("interest-only forecast = %d months, due %v; want November to February and 99,500.00", len(forecast), rep["debtAtUntil"])
	}

	exec(t, schema, ctx, `mutation ($id: ID!) { setLoanTerms(accountID: $id, terms: null) { id } }`, map[string]any{"id": loan})
	if acct := exec(t, schema, ctx, q, map[string]any{"id": loan})["cashAccount"].(map[string]any); acct["loanTerms"] != nil || len(acct["repayment"].(map[string]any)["forecast"].([]any)) != 0 {
		t.Errorf("cleared terms = %v", acct)
	}
}

// TestLoanSondertilgung pays more than the instalment one month: that is
// a Sondertilgung, it counts as repaid, and asking what a yearly one would
// do pays the loan off sooner with less interest.
func TestLoanSondertilgung(t *testing.T) {
	schema, ctx := newTestSchema(t)
	h := transferHelpers{t, schema, ctx}
	loan := h.account("Kredit", "LOAN", nil)
	book := func(typ, day string, delta int) {
		exec(t, schema, ctx, `mutation ($typ: TransactionType!, $acct: ID!, $time: Time!, $delta: Int!) {
			createTransaction(input: { type: $typ, time: $time, currency: "EUR", cashAccountID: $acct, cashDelta: $delta }) { id }
		}`, map[string]any{"typ": typ, "acct": loan, "time": day + "T00:00:00Z", "delta": delta})
	}
	book("WITHDRAW_CASH", "2026-09-10", -10000000)
	book("DEPOSIT_CASH", "2026-10-30", 100000)
	book("DEPOSIT_CASH", "2026-10-30", 500000) // the Sondertilgung
	book("INTEREST", "2026-10-31", -30000)
	exec(t, schema, ctx, `mutation ($id: ID!) { setLoanTerms(accountID: $id, terms: { type: ANNUITY, rate: "3.6", payment: 100000 }) { id } }`, map[string]any{"id": loan})

	q := `query ($id: ID!, $x: Int) { cashAccount(id: $id) { repayment(extraPerYear: $x) {
		months { extra { amount } repayment { amount } } repaid { amount } interestPaid { amount }
		payoffMonth baselinePayoffMonth forecastInterest { amount } baselineInterest { amount } } } }`
	rep := exec(t, schema, ctx, q, map[string]any{"id": loan})["cashAccount"].(map[string]any)["repayment"].(map[string]any)
	months := rep["months"].([]any)
	oct := months[len(months)-1].(map[string]any)
	if oct["extra"].(map[string]any)["amount"] != 500000.0 || oct["repayment"].(map[string]any)["amount"] != 570000.0 {
		t.Errorf("October = %v, want a 5,000.00 Sondertilgung in 5,700.00 repaid", oct)
	}
	if rep["repaid"].(map[string]any)["amount"] != 570000.0 || rep["interestPaid"].(map[string]any)["amount"] != 30000.0 || rep["baselinePayoffMonth"] != nil {
		t.Errorf("totals = %v", rep)
	}

	rep = exec(t, schema, ctx, q, map[string]any{"id": loan, "x": 500000})["cashAccount"].(map[string]any)["repayment"].(map[string]any)
	if rep["baselinePayoffMonth"] == nil || rep["payoffMonth"].(string) >= rep["baselinePayoffMonth"].(string) ||
		rep["forecastInterest"].(map[string]any)["amount"].(float64) >= rep["baselineInterest"].(map[string]any)["amount"].(float64) {
		t.Errorf("what if = payoff %v vs %v, interest %v vs %v: want sooner and less", rep["payoffMonth"], rep["baselinePayoffMonth"], rep["forecastInterest"], rep["baselineInterest"])
	}
}
