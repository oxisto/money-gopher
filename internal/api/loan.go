package api

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/graph-gophers/graphql-go"

	"github.com/oxisto/money-gopher/internal/auth"
	"github.com/oxisto/money-gopher/internal/finance"
	"github.com/oxisto/money-gopher/internal/persistence"
)

// loanHorizon caps a forecast at fifty years.
const loanHorizon = 600

// LoanTermsResolver resolves LoanTerms.
type LoanTermsResolver struct {
	account *persistence.CashAccount
}

func (r *LoanTermsResolver) Type() string  { return r.account.LoanType.String }
func (r *LoanTermsResolver) Rate() Decimal { return Decimal(r.account.LoanRate) }
func (r *LoanTermsResolver) Payment() *Money {
	if !r.account.LoanPayment.Valid {
		return nil
	}
	m := money(r.account.LoanPayment.Int64, r.account.Currency)
	return &m
}
func (r *LoanTermsResolver) Until() *graphql.Time {
	if !r.account.LoanUntil.Valid {
		return nil
	}
	return &graphql.Time{Time: r.account.LoanUntil.Time}
}

// LoanTerms resolves CashAccount.loanTerms.
func (r *CashAccountResolver) LoanTerms() *LoanTermsResolver {
	if !r.account.LoanType.Valid || !r.account.LoanRate.Valid {
		return nil
	}
	return &LoanTermsResolver{account: r.account}
}

// LoanMonthResolver resolves LoanMonth.
type LoanMonthResolver struct {
	m        finance.LoanMonth
	currency string
}

func (r *LoanMonthResolver) Month() graphql.Time { return graphql.Time{Time: r.m.Month} }
func (r *LoanMonthResolver) Paid() Money         { return money(r.m.Paid, r.currency) }
func (r *LoanMonthResolver) Interest() Money     { return money(r.m.Interest, r.currency) }
func (r *LoanMonthResolver) Fees() Money         { return money(r.m.Fees, r.currency) }
func (r *LoanMonthResolver) Repayment() Money    { return money(r.m.Repayment, r.currency) }
func (r *LoanMonthResolver) Extra() Money        { return money(r.m.Extra, r.currency) }
func (r *LoanMonthResolver) Payout() Money       { return money(r.m.Payout, r.currency) }
func (r *LoanMonthResolver) Debt() Money         { return money(r.m.Debt, r.currency) }

// LoanRepaymentResolver resolves LoanRepayment.
type LoanRepaymentResolver struct {
	actuals, forecast []finance.LoanMonth
	// baseline is the forecast without the Sondertilgungen asked about,
	// to compare with; nil when none were.
	baseline []finance.LoanMonth
	currency string
	terms    *persistence.CashAccount
	paidOff  bool
}

func sumOf(ms []finance.LoanMonth, f func(finance.LoanMonth) int64) (n int64) {
	for _, m := range ms {
		n += f(m)
	}
	return
}

// Repaid is the principal repaid so far, Sondertilgungen included.
func (r *LoanRepaymentResolver) Repaid() Money {
	return money(sumOf(r.actuals, func(m finance.LoanMonth) int64 { return m.Repayment }), r.currency)
}

// InterestPaid is the interest charged so far.
func (r *LoanRepaymentResolver) InterestPaid() Money {
	return money(sumOf(r.actuals, func(m finance.LoanMonth) int64 { return m.Interest }), r.currency)
}

// ForecastInterest is the interest the forecast charges until it ends.
func (r *LoanRepaymentResolver) ForecastInterest() Money {
	return money(sumOf(r.forecast, func(m finance.LoanMonth) int64 { return m.Interest }), r.currency)
}

// BaselineInterest is ForecastInterest without the Sondertilgungen.
func (r *LoanRepaymentResolver) BaselineInterest() *Money {
	if r.baseline == nil {
		return nil
	}
	m := money(sumOf(r.baseline, func(m finance.LoanMonth) int64 { return m.Interest }), r.currency)
	return &m
}

// BaselinePayoffMonth is PayoffMonth without the Sondertilgungen.
func (r *LoanRepaymentResolver) BaselinePayoffMonth() *graphql.Time {
	if len(r.baseline) == 0 || r.baseline[len(r.baseline)-1].Debt != 0 {
		return nil
	}
	return &graphql.Time{Time: r.baseline[len(r.baseline)-1].Month}
}

func (r *LoanRepaymentResolver) months(ms []finance.LoanMonth) []*LoanMonthResolver {
	out := make([]*LoanMonthResolver, len(ms))
	for i, m := range ms {
		out[i] = &LoanMonthResolver{m: m, currency: r.currency}
	}
	return out
}

func (r *LoanRepaymentResolver) Months() []*LoanMonthResolver   { return r.months(r.actuals) }
func (r *LoanRepaymentResolver) Forecast() []*LoanMonthResolver { return r.months(r.forecast) }

func (r *LoanRepaymentResolver) ImpliedRate() *float64 {
	rate := finance.ImpliedRate(r.actuals)
	if rate == 0 {
		return nil
	}
	return &rate
}

// DebtAtUntil is the debt left when the fixed-rate period ends, or what
// an interest-only loan owes when it falls due.
func (r *LoanRepaymentResolver) DebtAtUntil() *Money {
	if r.terms == nil || !r.terms.LoanUntil.Valid {
		return nil
	}
	until := time.Date(r.terms.LoanUntil.Time.Year(), r.terms.LoanUntil.Time.Month(), 1, 0, 0, 0, 0, time.UTC)
	var debt *int64
	for _, m := range r.forecast {
		if m.Month.After(until) {
			break
		}
		d := m.Debt
		debt = &d
	}
	if debt == nil {
		return nil
	}
	m := money(*debt, r.currency)
	return &m
}

// PayoffMonth is the month an annuity's forecast pays the debt off.
func (r *LoanRepaymentResolver) PayoffMonth() *graphql.Time {
	if !r.paidOff || len(r.forecast) == 0 || r.forecast[len(r.forecast)-1].Debt != 0 {
		return nil
	}
	return &graphql.Time{Time: r.forecast[len(r.forecast)-1].Month}
}

// NeverPaidOff is true when an annuity's instalment does not cover even
// the interest.
func (r *LoanRepaymentResolver) NeverPaidOff() bool {
	return r.terms != nil && r.terms.LoanType.String == "ANNUITY" && !r.paidOff
}

// Repayment resolves CashAccount.repayment: for a loan, its months so far
// from the bookings and, given its terms, the months ahead.
func (r *CashAccountResolver) Repayment(ctx context.Context, args struct {
	ExtraPerYear *int32
	ExtraMonth   *int32
}) (*LoanRepaymentResolver, error) {
	if kindOf(r.account) != "LOAN" {
		return nil, nil
	}
	txs, err := r.db.ListTransactionsByCashAccount(ctx, sql.NullString{String: r.account.ID, Valid: true})
	if err != nil {
		return nil, err
	}
	out := &LoanRepaymentResolver{actuals: finance.LoanActuals(txs), currency: r.account.Currency, paidOff: true}
	if r.account.LoanType.String == "ANNUITY" && r.account.LoanPayment.Valid {
		finance.SplitExtra(out.actuals, r.account.LoanPayment.Int64)
	}

	// The forecast goes on from the last booked month: its debt is the
	// last one known, whenever that was.
	var debt int64
	after := time.Now().UTC().AddDate(0, -1, 0)
	if n := len(out.actuals); n > 0 {
		debt, after = out.actuals[n-1].Debt, out.actuals[n-1].Month
	}
	if r.account.EstimatedBalance.Valid {
		debt = -r.account.EstimatedBalance.Int64
	}
	if t := r.LoanTerms(); t != nil && debt > 0 {
		out.terms = r.account
		switch r.account.LoanType.String {
		case "ANNUITY":
			if r.account.LoanPayment.Valid {
				payment := r.account.LoanPayment.Int64
				var extra func(time.Time) int64
				if args.ExtraPerYear != nil && *args.ExtraPerYear > 0 {
					month := time.December
					if args.ExtraMonth != nil && *args.ExtraMonth >= 1 && *args.ExtraMonth <= 12 {
						month = time.Month(*args.ExtraMonth)
					}
					amount := int64(*args.ExtraPerYear)
					extra = func(m time.Time) int64 {
						if m.Month() == month {
							return amount
						}
						return 0
					}
					out.baseline, _ = finance.LoanForecast(debt, after, r.account.LoanRate, payment, nil, loanHorizon)
				}
				out.forecast, out.paidOff = finance.LoanForecast(debt, after, r.account.LoanRate, payment, extra, loanHorizon)
			}
		case "INTEREST_ONLY":
			if r.account.LoanUntil.Valid {
				out.forecast = finance.LoanForecastInterestOnly(debt, after, r.account.LoanRate, r.account.LoanUntil.Time, loanHorizon)
			}
		}
	}
	return out, nil
}

// LoanTermsInput is the GraphQL input of setLoanTerms.
type LoanTermsInput struct {
	Type    string
	Rate    Decimal
	Payment *int32
	Until   *graphql.Time
}

// SetLoanTerms resolves Mutation.setLoanTerms; null terms clear them.
func (r *RootResolver) SetLoanTerms(ctx context.Context, args struct {
	AccountID graphql.ID
	Terms     *LoanTermsInput
}) (*CashAccountResolver, error) {
	person, err := auth.PersonFromContext(ctx)
	if err != nil {
		return nil, err
	}
	account, err := r.db.GetCashAccount(ctx, persistence.GetCashAccountParams{ID: string(args.AccountID), PersonID: person.ID})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("cash account not found")
	} else if err != nil {
		return nil, err
	}
	params := persistence.SetCashAccountLoanTermsParams{ID: account.ID, PersonID: person.ID}
	if t := args.Terms; t != nil {
		if kindOf(account) != "LOAN" {
			return nil, errors.New("only a loan has loan terms")
		}
		rate := persistence.Decimal(t.Rate)
		if !rate.Valid || rate.Sign() < 0 {
			return nil, errors.New("the rate is a yearly percentage, zero or more")
		}
		params.LoanType = sql.NullString{String: t.Type, Valid: true}
		params.LoanRate = rate
		if t.Until != nil {
			params.LoanUntil = sql.NullTime{Time: t.Until.Time.UTC(), Valid: true}
		}
		switch t.Type {
		case "ANNUITY":
			if t.Payment == nil || *t.Payment <= 0 {
				return nil, errors.New("an annuity needs its monthly instalment")
			}
			params.LoanPayment = sql.NullInt64{Int64: int64(*t.Payment), Valid: true}
		case "INTEREST_ONLY":
			if t.Until == nil {
				return nil, errors.New("an interest-only loan needs the day it falls due")
			}
		}
	}
	updated, err := r.db.SetCashAccountLoanTerms(ctx, params)
	if err != nil {
		return nil, err
	}
	return &CashAccountResolver{db: r.db, account: updated}, nil
}
