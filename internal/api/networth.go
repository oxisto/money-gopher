package api

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/graph-gophers/graphql-go"

	"github.com/oxisto/money-gopher/internal/auth"
	"github.com/oxisto/money-gopher/internal/finance"
	"github.com/oxisto/money-gopher/internal/persistence"
)

// NetWorthHistory resolves Query.netWorthHistory.
func (r *RootResolver) NetWorthHistory(ctx context.Context, args struct {
	Period string
	Points int32
}) ([]*NetWorthPointResolver, error) {
	if args.Points < 2 || args.Points > 365 {
		return nil, fmt.Errorf("points must be between 2 and 365, got %d", args.Points)
	}

	person, err := auth.PersonFromContext(ctx)
	if err != nil {
		return nil, err
	}

	txs, estimated, currency, err := netWorthInputs(ctx, r.db, person.ID)
	if err != nil {
		return nil, err
	}

	var first time.Time
	for _, tx := range txs {
		if first.IsZero() || tx.Time.Before(first) {
			first = tx.Time
		}
	}

	to := time.Now()
	from, err := periodStart(args.Period, to, first)
	if err != nil {
		return nil, err
	}

	step := to.Sub(from) / time.Duration(args.Points-1)
	times := make([]time.Time, args.Points)
	for i := range times {
		times[i] = from.Add(step * time.Duration(i))
	}
	// Land exactly on now, so the last point matches the current balances.
	times[len(times)-1] = to

	quote := latestQuote(ctx, r.db)
	points := finance.NetWorthAt(txs, estimated, times, quote)
	resolvers := make([]*NetWorthPointResolver, len(points))
	for i := range points {
		resolvers[i] = &NetWorthPointResolver{point: points[i], currency: currency, inputs: &netWorthInputsOf{db: r.db, personID: person.ID, txs: txs, estimated: estimated, quote: quote}}
	}
	return resolvers, nil
}

// netWorthInputs gathers what finance.NetWorthAt needs for a person: every
// transaction, the declared balances of the estimated accounts (constants
// in the net worth), and the currency. All of a person's accounts share
// one currency for now; it is taken from the transactions, like the
// snapshot totals do.
// NetWorthAt resolves Query.netWorthAt.
func (r *RootResolver) NetWorthAt(ctx context.Context, args struct{ Times []graphql.Time }) ([]*NetWorthPointResolver, error) {
	if len(args.Times) == 0 || len(args.Times) > 366 {
		return nil, fmt.Errorf("times must hold between 1 and 366 entries, got %d", len(args.Times))
	}
	person, err := auth.PersonFromContext(ctx)
	if err != nil {
		return nil, err
	}
	txs, estimated, currency, err := netWorthInputs(ctx, r.db, person.ID)
	if err != nil {
		return nil, err
	}
	times := make([]time.Time, len(args.Times))
	for i, t := range args.Times {
		times[i] = t.Time
	}
	quote := latestQuote(ctx, r.db)
	points := finance.NetWorthAt(txs, estimated, times, quote)
	resolvers := make([]*NetWorthPointResolver, len(points))
	for i := range points {
		resolvers[i] = &NetWorthPointResolver{point: points[i], currency: currency, inputs: &netWorthInputsOf{db: r.db, personID: person.ID, txs: txs, estimated: estimated, quote: quote}}
	}
	return resolvers, nil
}

func netWorthInputs(ctx context.Context, db *persistence.DB, personID string) (txs []*persistence.Transaction, estimated map[string]int64, currency string, err error) {
	txs, err = allPersonTransactions(ctx, db, personID)
	if err != nil {
		return nil, nil, "", err
	}
	currency = defaultCurrency
	if len(txs) > 0 {
		currency = txs[0].Currency
	}
	accounts, err := db.ListCashAccounts(ctx, personID)
	if err != nil {
		return nil, nil, "", err
	}
	estimated = map[string]int64{}
	for _, a := range accounts {
		if a.EstimatedBalance.Valid {
			estimated[a.ID] = a.EstimatedBalance.Int64
		}
	}
	return txs, estimated, currency, nil
}

// NetWorthPointResolver resolves the NetWorthPoint GraphQL type.
type NetWorthPointResolver struct {
	point    finance.NetWorthPoint
	currency string
	// inputs is what valuing the holdings at the point needs, shared by
	// the points of one request.
	inputs *netWorthInputsOf
}

// netWorthInputsOf is a person's transactions, estimated balances and
// quote lookup, as gathered once per request.
type netWorthInputsOf struct {
	db        *persistence.DB
	personID  string
	txs       []*persistence.Transaction
	estimated map[string]int64
	quote     finance.QuoteFunc
}

// Holdings resolves NetWorthPoint.holdings: every security held at the
// time, valued then, largest first.
func (r *NetWorthPointResolver) Holdings(ctx context.Context) ([]*HeldValueResolver, error) {
	values := finance.ValuesAt(r.inputs.txs, r.point.Time, r.inputs.quote)
	sort.SliceStable(values, func(i, j int) bool { return values[i].Value > values[j].Value })
	out := make([]*HeldValueResolver, 0, len(values))
	for _, v := range values {
		security, err := r.inputs.db.GetSecurity(ctx, v.SecurityID)
		if err != nil {
			return nil, err
		}
		out = append(out, &HeldValueResolver{db: r.inputs.db, security: security, value: v, currency: r.currency})
	}
	return out, nil
}

// Allocation resolves NetWorthPoint.allocation: the net worth by kind at
// the time. The cash side is each tracked account's balance then, or
// the declared balance of an estimated one.
func (r *NetWorthPointResolver) Allocation(ctx context.Context) ([]*AllocationSliceResolver, error) {
	byKind := map[string]int64{}
	for _, v := range finance.ValuesAt(r.inputs.txs, r.point.Time, r.inputs.quote) {
		security, err := r.inputs.db.GetSecurity(ctx, v.SecurityID)
		if err != nil {
			return nil, err
		}
		kind := "OTHER"
		if security.AssetKind.Valid && security.AssetKind.String != "" {
			kind = security.AssetKind.String
		}
		byKind[kind] += v.Value
	}

	accounts, err := r.inputs.db.ListCashAccounts(ctx, r.inputs.personID)
	if err != nil {
		return nil, err
	}
	balances := map[string]int64{}
	for _, tx := range r.inputs.txs {
		if tx.CashAccountID.Valid && !tx.Time.After(r.point.Time) {
			balances[tx.CashAccountID.String] += tx.CashDelta
		}
	}
	for _, a := range accounts {
		balance, declared := r.inputs.estimated[a.ID]
		if !declared {
			balance = balances[a.ID]
		}
		kind := "CASH"
		if a.Kind.Valid && a.Kind.String == "LOAN" {
			kind = "LOAN"
		}
		byKind[kind] += balance
	}

	out := make([]*AllocationSliceResolver, 0, len(byKind))
	for kind, value := range byKind {
		if value == 0 {
			continue
		}
		out = append(out, &AllocationSliceResolver{kind: kind, value: value, currency: r.currency})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].value > out[j].value })
	return out, nil
}

// HeldValueResolver resolves the HeldValue GraphQL type.
type HeldValueResolver struct {
	db       *persistence.DB
	security *persistence.Security
	value    finance.SecurityValue
	currency string
}

func (r *HeldValueResolver) Asset() *AssetResolver {
	return &AssetResolver{db: r.db, security: r.security}
}
func (r *HeldValueResolver) Units() float64 { return r.value.Units }
func (r *HeldValueResolver) Value() Money   { return money(r.value.Value, r.currency) }

// AllocationSliceResolver resolves the AllocationSlice GraphQL type.
type AllocationSliceResolver struct {
	kind     string
	value    int64
	currency string
}

func (r *AllocationSliceResolver) Kind() string { return r.kind }
func (r *AllocationSliceResolver) Value() Money { return money(r.value, r.currency) }

// SecurityReturns resolves Query.securityReturns: the person's portfolio
// transactions grouped by security, each group through the same
// arithmetic as a portfolio's returns.
func (r *RootResolver) SecurityReturns(ctx context.Context, args struct{ From, To graphql.Time }) ([]*SecurityReturnsResolver, error) {
	person, err := auth.PersonFromContext(ctx)
	if err != nil {
		return nil, err
	}
	txs, _, _, err := netWorthInputs(ctx, r.db, person.ID)
	if err != nil {
		return nil, err
	}
	bySecurity := map[string][]*persistence.Transaction{}
	for _, tx := range txs {
		if tx.SecurityID.Valid {
			bySecurity[tx.SecurityID.String] = append(bySecurity[tx.SecurityID.String], tx)
		}
	}
	quote := latestQuote(ctx, r.db)
	from, to := args.From.Time, args.To.Time
	out := make([]*SecurityReturnsResolver, 0, len(bySecurity))
	for id, group := range bySecurity {
		held := false
		for _, tx := range group {
			if !tx.Time.After(to) {
				held = true
				break
			}
		}
		if !held {
			continue
		}
		returns := finance.ReturnsOver(group, from, to, quote)
		if returns.Realized == 0 && returns.Income == 0 && returns.Costs == 0 && returns.ValueChange == 0 {
			continue
		}
		security, err := r.db.GetSecurity(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, &SecurityReturnsResolver{
			asset:   &AssetResolver{db: r.db, security: security},
			returns: &ReturnsResolver{r: returns, twr: finance.TimeWeightedReturn(group, from, to, quote)},
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].returns.r.Total > out[j].returns.r.Total })
	return out, nil
}

// SecurityReturnsResolver resolves the SecurityReturns GraphQL type.
type SecurityReturnsResolver struct {
	asset   *AssetResolver
	returns *ReturnsResolver
}

func (r *SecurityReturnsResolver) Asset() *AssetResolver     { return r.asset }
func (r *SecurityReturnsResolver) Returns() *ReturnsResolver { return r.returns }

func (r *NetWorthPointResolver) Time() graphql.Time { return graphql.Time{Time: r.point.Time} }
func (r *NetWorthPointResolver) NetWorth() Money    { return money(r.point.NetWorth, r.currency) }
func (r *NetWorthPointResolver) Invested() Money    { return money(r.point.Invested, r.currency) }
func (r *NetWorthPointResolver) Estimated() Money   { return money(r.point.Estimated, r.currency) }
