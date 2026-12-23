package api

import (
	"context"
	"fmt"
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

	points := finance.NetWorthAt(txs, estimated, times, latestQuote(ctx, r.db))
	resolvers := make([]*NetWorthPointResolver, len(points))
	for i := range points {
		resolvers[i] = &NetWorthPointResolver{point: points[i], currency: currency}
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
	points := finance.NetWorthAt(txs, estimated, times, latestQuote(ctx, r.db))
	resolvers := make([]*NetWorthPointResolver, len(points))
	for i := range points {
		resolvers[i] = &NetWorthPointResolver{point: points[i], currency: currency}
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
}

func (r *NetWorthPointResolver) Time() graphql.Time { return graphql.Time{Time: r.point.Time} }
func (r *NetWorthPointResolver) NetWorth() Money    { return money(r.point.NetWorth, r.currency) }
func (r *NetWorthPointResolver) Invested() Money    { return money(r.point.Invested, r.currency) }
func (r *NetWorthPointResolver) Estimated() Money   { return money(r.point.Estimated, r.currency) }
