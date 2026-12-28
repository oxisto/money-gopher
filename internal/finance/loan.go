package finance

import (
	"sort"
	"time"

	"github.com/oxisto/money-gopher/internal/persistence"
)

// LoanMonth is one month of a loan: what was paid in, what of it went to
// interest and fees, what reduced the debt (the principal, Extra of it
// paid beyond the instalment: a Sondertilgung), what was paid out, and the
// debt left at its end. All amounts are positive minor units.
type LoanMonth struct {
	Month     time.Time
	Paid      int64
	Interest  int64
	Fees      int64
	Repayment int64
	Extra     int64
	Payout    int64
	Debt      int64
}

// SplitExtra marks what of each month's payments went beyond an annuity's
// instalment as a Sondertilgung.
func SplitExtra(months []LoanMonth, payment int64) {
	for i := range months {
		if extra := months[i].Paid - payment; extra > 0 && payment > 0 {
			months[i].Extra = extra
		}
	}
}

// LoanActuals groups a loan account's bookings by month. Payments in are
// deposits, the interest charged is INTEREST (negative on a loan), fees
// are ACCOUNT_FEES, and payouts and returned payments are withdrawals.
// The repayment is what of the payments was left after interest and fees.
func LoanActuals(txs []*persistence.Transaction) []LoanMonth {
	sorted := append([]*persistence.Transaction(nil), txs...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Time.Before(sorted[j].Time) })

	var out []LoanMonth
	var debt int64
	for _, tx := range sorted {
		month := monthOf(tx.Time)
		if len(out) == 0 || !out[len(out)-1].Month.Equal(month) {
			out = append(out, LoanMonth{Month: month, Debt: debt})
		}
		m := &out[len(out)-1]
		switch tx.Type {
		case "DEPOSIT_CASH":
			m.Paid += tx.CashDelta
		case "INTEREST":
			m.Interest -= tx.CashDelta
		case "ACCOUNT_FEES":
			m.Fees -= tx.CashDelta
		case "WITHDRAW_CASH":
			m.Payout -= tx.CashDelta
		}
		debt -= tx.CashDelta
		m.Debt = debt
		m.Repayment = m.Paid - m.Interest - m.Fees
	}
	return out
}

// LoanForecast continues an annuity loan from the debt left at the end of
// the given month: each following month charges the debt's interest at
// the nominal yearly rate (in percent), and the rest of the instalment
// repays it. It stops when the debt is paid off or after max months; ok
// is false when the instalment does not even cover the interest, so the
// loan would never be paid off.
//
// extra, when not nil, is a Sondertilgung to pay on top in a month.
func LoanForecast(debt int64, after time.Time, ratePercent persistence.Decimal, payment int64, extra func(time.Time) int64, max int) (months []LoanMonth, ok bool) {
	month := monthOf(after)
	for i := 0; i < max && debt > 0; i++ {
		month = month.AddDate(0, 1, 0)
		interest := persistence.NewDecimalFromInt64(debt).Mul(ratePercent).DivInt(1200).RoundToInt64()
		if payment-interest <= 0 {
			return months, false
		}
		var x int64
		if extra != nil {
			x = extra(month)
		}
		paid := payment + x
		repayment := paid - interest
		if repayment > debt {
			repayment = debt
			paid = debt + interest
			x = max64(0, paid-payment)
		}
		debt -= repayment
		months = append(months, LoanMonth{Month: month, Paid: paid, Interest: interest, Repayment: repayment, Extra: x, Debt: debt})
	}
	return months, true
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// ImpliedRate is the nominal yearly rate (in percent) the interest of a
// month implies on the debt it was charged on: the debt at the end of the
// month before. It is zero when there is no such month.
func ImpliedRate(actuals []LoanMonth) float64 {
	for i := len(actuals) - 1; i > 0; i-- {
		m, prev := actuals[i], actuals[i-1]
		// A month that paid out or charged nothing says nothing about the
		// rate: the debt it was charged on is not the one before.
		if m.Interest > 0 && m.Payout == 0 && prev.Debt > 0 && prev.Month.AddDate(0, 1, 0).Equal(m.Month) {
			return float64(m.Interest) * 1200 / float64(prev.Debt)
		}
	}
	return 0
}

func monthOf(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// LoanForecastInterestOnly continues an endfällig loan, which pays only
// interest and is repaid in one sum at its end: each month until the one
// of due charges the debt's interest, and the debt stays as it is.
func LoanForecastInterestOnly(debt int64, after time.Time, ratePercent persistence.Decimal, due time.Time, max int) []LoanMonth {
	var months []LoanMonth
	month, last := monthOf(after), monthOf(due)
	interest := persistence.NewDecimalFromInt64(debt).Mul(ratePercent).DivInt(1200).RoundToInt64()
	for i := 0; i < max && month.Before(last); i++ {
		month = month.AddDate(0, 1, 0)
		months = append(months, LoanMonth{Month: month, Paid: interest, Interest: interest, Debt: debt})
	}
	return months
}
