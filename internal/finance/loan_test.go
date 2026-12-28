package finance

import (
	"testing"
	"time"

	"github.com/oxisto/money-gopher/internal/persistence"
)

func day(s string) time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return t
}

func TestLoanActuals(t *testing.T) {
	txs := []*persistence.Transaction{
		{Type: "WITHDRAW_CASH", Time: day("2025-04-11"), CashDelta: -10000000}, // paid out
		{Type: "INTEREST", Time: day("2025-04-30"), CashDelta: -15000},
		{Type: "DEPOSIT_CASH", Time: day("2025-05-30"), CashDelta: 50000},
		{Type: "INTEREST", Time: day("2025-05-31"), CashDelta: -30000},
		{Type: "ACCOUNT_FEES", Time: day("2025-05-31"), CashDelta: -500},
	}
	got := LoanActuals(txs)
	if len(got) != 2 {
		t.Fatalf("%d months, want 2", len(got))
	}
	if got[0].Payout != 10000000 || got[0].Interest != 15000 || got[0].Debt != 10015000 {
		t.Errorf("April = %+v", got[0])
	}
	may := got[1]
	if may.Paid != 50000 || may.Interest != 30000 || may.Fees != 500 || may.Repayment != 19500 || may.Debt != 10015000-19500 {
		t.Errorf("May = %+v", may)
	}
	if r := ImpliedRate(got); r < 3.59 || r > 3.60 { // 300.00 on 100,150.00 a month
		t.Errorf("ImpliedRate = %v, want about 3.59", r)
	}
}

func TestLoanForecast(t *testing.T) {
	rate, _ := persistence.NewDecimal("3.6")
	// 100,000.00 at 3.6 %: 300.00 interest in the first month, so an
	// instalment of 1,000.00 repays 700.00 of it.
	months, ok := LoanForecast(10000000, day("2026-11-30"), rate, 100000, nil, 600)
	if !ok {
		t.Fatal("not paid off")
	}
	first := months[0]
	if !first.Month.Equal(day("2026-12-01")) || first.Interest != 30000 || first.Repayment != 70000 || first.Debt != 9930000 {
		t.Errorf("first month = %+v", first)
	}
	last := months[len(months)-1]
	if last.Debt != 0 || last.Paid > 100000 {
		t.Errorf("last month = %+v, want the rest paid off", last)
	}
	var repaid int64
	for _, m := range months {
		repaid += m.Repayment
	}
	if repaid != 10000000 {
		t.Errorf("repaid %d, want the whole debt", repaid)
	}
	// An instalment below the interest never pays it off.
	if _, ok := LoanForecast(10000000, day("2026-11-30"), rate, 20000, nil, 600); ok {
		t.Error("an instalment below the interest paid the loan off")
	}
}

func TestLoanForecastInterestOnly(t *testing.T) {
	rate, _ := persistence.NewDecimal("2.4")
	months := LoanForecastInterestOnly(19000000, day("2026-11-30"), rate, day("2027-03-31"), 600)
	if len(months) != 4 || !months[3].Month.Equal(day("2027-03-01")) {
		t.Fatalf("months = %+v, want December to March", months)
	}
	for _, m := range months {
		if m.Interest != 38000 || m.Repayment != 0 || m.Debt != 19000000 {
			t.Errorf("%v = %+v, want 380.00 interest and the debt unchanged", m.Month, m)
		}
	}
}

func TestLoanForecastExtra(t *testing.T) {
	rate, _ := persistence.NewDecimal("3.6")
	plain, _ := LoanForecast(10000000, day("2026-11-30"), rate, 100000, nil, 600)
	// 5,000.00 on top every December.
	december := func(m time.Time) int64 {
		if m.Month() == time.December {
			return 500000
		}
		return 0
	}
	extra, ok := LoanForecast(10000000, day("2026-11-30"), rate, 100000, december, 600)
	if !ok {
		t.Fatal("not paid off")
	}
	if extra[0].Extra != 500000 || extra[0].Repayment != 570000 || extra[1].Extra != 0 {
		t.Errorf("first months = %+v %+v", extra[0], extra[1])
	}
	if len(extra) >= len(plain) {
		t.Errorf("with Sondertilgungen %d months, without %d: want it paid off sooner", len(extra), len(plain))
	}

	months := []LoanMonth{{Paid: 100000}, {Paid: 600000}, {Paid: 0}}
	SplitExtra(months, 100000)
	if months[0].Extra != 0 || months[1].Extra != 500000 || months[2].Extra != 0 {
		t.Errorf("SplitExtra = %+v", months)
	}
}
