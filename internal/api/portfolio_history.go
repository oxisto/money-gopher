package api

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/graph-gophers/graphql-go"

	"github.com/oxisto/money-gopher/internal/finance"
)

// PortfolioPointResolver resolves the PortfolioPoint type.
type PortfolioPointResolver struct {
	time     time.Time
	market   int64
	purchase int64
	currency string
}

func (r *PortfolioPointResolver) Time() graphql.Time   { return graphql.Time{Time: r.time} }
func (r *PortfolioPointResolver) MarketValue() Money   { return money(r.market, r.currency) }
func (r *PortfolioPointResolver) PurchaseValue() Money { return money(r.purchase, r.currency) }

// History resolves Portfolio.history: the depot's market value and the
// purchase value of what it held, at points evenly spread over the
// period, the last one at the given time or now. Each point values the positions held then
// at the newest quote at or before it.
func (r *PortfolioResolver) History(ctx context.Context, args struct {
	Period string
	Points int32
	At     *graphql.Time
}) ([]*PortfolioPointResolver, error) {
	if args.Points < 2 || args.Points > 365 {
		return nil, fmt.Errorf("points must be between 2 and 365, got %d", args.Points)
	}
	txs, err := r.db.ListTransactionsByPortfolio(ctx, sql.NullString{String: r.portfolio.ID, Valid: true})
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
	if args.At != nil {
		to = args.At.Time
	}
	from, err := periodStart(args.Period, to, first)
	if err != nil {
		return nil, err
	}
	quote := latestQuote(ctx, r.db)
	step := to.Sub(from) / time.Duration(args.Points-1)
	out := make([]*PortfolioPointResolver, args.Points)
	for i := range out {
		at := from.Add(step * time.Duration(i))
		if i == len(out)-1 {
			at = to
		}
		snap := finance.SnapshotAt(txs, at, quote)
		currency := snap.Currency
		if currency == "" {
			currency = defaultCurrency
		}
		out[i] = &PortfolioPointResolver{time: at, market: snap.TotalMarketValue, purchase: snap.TotalPurchaseValue, currency: currency}
	}
	return out, nil
}
