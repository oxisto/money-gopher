package api

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/graph-gophers/graphql-go"

	"github.com/oxisto/money-gopher/internal/finance"
	"github.com/oxisto/money-gopher/internal/fx"
	"github.com/oxisto/money-gopher/internal/persistence"
)

// defaultCurrency is used for the totals of an empty snapshot, which have no
// transactions to take a currency from.
const defaultCurrency = "EUR"

// SnapshotResolver resolves the PortfolioSnapshot GraphQL type. It keeps the
// transactions and the quote lookup around so that performance() can replay
// them over arbitrary periods.
type SnapshotResolver struct {
	db    *persistence.DB
	txs   []*persistence.Transaction
	snap  *finance.Snapshot
	quote finance.QuoteFunc
}

// Snapshot resolves Portfolio.snapshot.
func (r *PortfolioResolver) Snapshot(ctx context.Context, args struct{ Time *graphql.Time }) (*SnapshotResolver, error) {
	at := time.Now()
	if args.Time != nil {
		at = args.Time.Time
	}

	txs, err := r.db.ListTransactionsByPortfolio(ctx, sql.NullString{String: r.portfolio.ID, Valid: true})
	if err != nil {
		return nil, err
	}

	quote := latestQuote(ctx, r.db)

	return &SnapshotResolver{
		db:    r.db,
		txs:   txs,
		snap:  finance.SnapshotAt(txs, at, quote),
		quote: quote,
	}, nil
}

// latestQuote returns a QuoteFunc that prices a security in a currency at
// a time, converted from the listing's currency to the requested one at
// the exchange rate of that time. Securities without listings or quotes,
// and quotes in a currency no rate is known for, report ok == false,
// making calculations fall back to the purchase price rather than mixing
// currencies.
//
// A time-weighted return values every position at every transaction
// date, and the portfolio page asks for seven of them, so one request
// prices a security thousands of times. Each security's listing, its
// quotes and the rates of the currencies involved are loaded once on
// first use and every later price is a binary search in memory.
func latestQuote(ctx context.Context, db *persistence.DB) finance.QuoteFunc {
	c := &quoteCache{ctx: ctx, db: db, listings: map[string]*persistence.Listing{}, quotes: map[string][]*persistence.Quote{}, rates: map[string][]*persistence.FxRate{}}
	return c.price
}

// quoteCache is the per-request store behind latestQuote. It also serves
// as the fx.RateStore for the conversion, answering GetFxRateBefore from
// the rates it loaded.
type quoteCache struct {
	ctx      context.Context
	db       *persistence.DB
	mu       sync.Mutex
	listings map[string]*persistence.Listing  // by security ID; nil when it has none
	quotes   map[string][]*persistence.Quote  // by listing ID, by time
	rates    map[string][]*persistence.FxRate // by currency, by time
}

func (c *quoteCache) price(securityID, currency string, at time.Time) (persistence.Decimal, bool) {
	listing, quotes, ok := c.load(securityID)
	if !ok {
		return persistence.Decimal{}, false
	}
	i := sort.Search(len(quotes), func(i int) bool { return quotes[i].Time.After(at) }) - 1
	if i < 0 {
		return persistence.Decimal{}, false
	}
	price, err := fx.Convert(c.ctx, c, quotes[i].Price, listing.Currency, currency, at)
	if err != nil {
		return persistence.Decimal{}, false
	}
	return price, true
}

// load fetches the security's first listing and that listing's quotes
// the first time the security is priced.
func (c *quoteCache) load(securityID string) (*persistence.Listing, []*persistence.Quote, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	listing, seen := c.listings[securityID]
	if !seen {
		listings, err := c.db.ListListings(c.ctx, securityID)
		if err == nil && len(listings) > 0 {
			listing = listings[0]
		}
		c.listings[securityID] = listing
		if listing != nil {
			quotes, err := c.db.ListQuotes(c.ctx, persistence.ListQuotesParams{ListingID: listing.ID, Time: time.Time{}, Time_2: farFuture})
			if err != nil {
				c.listings[securityID] = nil
				return nil, nil, false
			}
			c.quotes[listing.ID] = quotes
		}
	}
	if listing == nil {
		return nil, nil, false
	}
	return listing, c.quotes[listing.ID], true
}

// GetFxRateBefore implements fx.RateStore from the loaded rates: the
// newest rate of the currency at or before the time, or sql.ErrNoRows.
func (c *quoteCache) GetFxRateBefore(ctx context.Context, arg persistence.GetFxRateBeforeParams) (*persistence.FxRate, error) {
	c.mu.Lock()
	rates, seen := c.rates[arg.Currency]
	if !seen {
		var err error
		if rates, err = c.db.ListFxRates(ctx, arg.Currency); err != nil {
			c.mu.Unlock()
			return nil, err
		}
		c.rates[arg.Currency] = rates
	}
	c.mu.Unlock()
	i := sort.Search(len(rates), func(i int) bool { return rates[i].Time.After(arg.Time) }) - 1
	if i < 0 {
		return nil, sql.ErrNoRows
	}
	return rates[i], nil
}

// farFuture bounds the quote listing, which wants an upper time.
var farFuture = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)

func (r *SnapshotResolver) Time() graphql.Time {
	return graphql.Time{Time: r.snap.Time}
}

func (r *SnapshotResolver) FirstTransactionTime() *graphql.Time {
	if r.snap.FirstTransactionTime.IsZero() {
		return nil
	}
	return &graphql.Time{Time: r.snap.FirstTransactionTime}
}

// Positions resolves PortfolioSnapshot.positions, sorted by security name.
func (r *SnapshotResolver) Positions(ctx context.Context) ([]*PositionResolver, error) {
	resolvers := make([]*PositionResolver, 0, len(r.snap.Positions))
	for _, position := range r.snap.Positions {
		security, err := r.db.GetSecurity(ctx, position.SecurityID)
		if err != nil {
			return nil, fmt.Errorf("could not load security %q: %w", position.SecurityID, err)
		}

		resolvers = append(resolvers, &PositionResolver{db: r.db, position: position, security: security})
	}

	sort.Slice(resolvers, func(i, j int) bool {
		return resolvers[i].security.DisplayName < resolvers[j].security.DisplayName
	})

	return resolvers, nil
}

// currency is the currency of the snapshot totals.
func (r *SnapshotResolver) currency() string {
	if r.snap.Currency == "" {
		return defaultCurrency
	}
	return r.snap.Currency
}

func (r *SnapshotResolver) TotalPurchaseValue() Money {
	return money(r.snap.TotalPurchaseValue, r.currency())
}

func (r *SnapshotResolver) TotalMarketValue() Money {
	return money(r.snap.TotalMarketValue, r.currency())
}

func (r *SnapshotResolver) TotalProfitOrLoss() Money {
	return money(r.snap.TotalProfitOrLoss(), r.currency())
}

func (r *SnapshotResolver) TotalGains() float64 {
	return r.snap.TotalGains()
}

// Performance resolves PortfolioSnapshot.performance.
func (r *SnapshotResolver) Performance(args struct{ Period string }) (*PerformanceResolver, error) {
	to := r.snap.Time

	from, err := periodStart(args.Period, to, r.snap.FirstTransactionTime)
	if err != nil {
		return nil, err
	}

	return &PerformanceResolver{
		period: args.Period,
		from:   from,
		to:     to,
		twr:    finance.TimeWeightedReturn(r.txs, from, to, r.quote),
	}, nil
}

// periodStart returns the start of a Period ending at to. ALL_TIME starts at
// first, the earliest transaction, or at to if there is none.
func periodStart(period string, to, first time.Time) (time.Time, error) {
	switch period {
	case "ONE_WEEK":
		return to.AddDate(0, 0, -7), nil
	case "ONE_MONTH":
		return to.AddDate(0, -1, 0), nil
	case "SIX_MONTHS":
		return to.AddDate(0, -6, 0), nil
	case "YEAR_TO_DATE":
		return time.Date(to.Year(), time.January, 1, 0, 0, 0, 0, to.Location()), nil
	case "ONE_YEAR":
		return to.AddDate(-1, 0, 0), nil
	case "ALL_TIME":
		if first.IsZero() {
			return to, nil
		}
		return first, nil
	default:
		return time.Time{}, fmt.Errorf("unknown period %q", period)
	}
}

// PositionResolver resolves the Position GraphQL type.
type PositionResolver struct {
	db       *persistence.DB
	position *finance.Position
	security *persistence.Security
}

func (r *PositionResolver) Asset() *AssetResolver {
	return &AssetResolver{db: r.db, security: r.security}
}

func (r *PositionResolver) Units() float64 {
	return r.position.Units
}

func (r *PositionResolver) PurchaseValue() Money {
	return money(r.position.PurchaseValue, r.position.Currency)
}

func (r *PositionResolver) PurchasePrice() Price {
	return price(r.position.PurchasePrice(), r.position.Currency)
}

func (r *PositionResolver) MarketPrice() Price {
	return price(r.position.MarketPrice, r.position.Currency)
}

func (r *PositionResolver) MarketValue() Money {
	return money(r.position.MarketValue, r.position.Currency)
}

func (r *PositionResolver) ProfitOrLoss() Money {
	return money(r.position.ProfitOrLoss(), r.position.Currency)
}

func (r *PositionResolver) Gains() float64 {
	return r.position.Gains()
}

// PerformanceResolver resolves the Performance GraphQL type.
type PerformanceResolver struct {
	period string
	from   time.Time
	to     time.Time
	twr    float64
}

func (r *PerformanceResolver) Period() string {
	return r.period
}

func (r *PerformanceResolver) From() graphql.Time {
	return graphql.Time{Time: r.from}
}

func (r *PerformanceResolver) To() graphql.Time {
	return graphql.Time{Time: r.to}
}

func (r *PerformanceResolver) TimeWeightedReturn() float64 {
	return r.twr
}

// ReturnsResolver resolves the Returns GraphQL type.
type ReturnsResolver struct {
	period *string
	r      finance.Returns
	twr    float64
}

func (r *ReturnsResolver) Period() *string             { return r.period }
func (r *ReturnsResolver) From() graphql.Time          { return graphql.Time{Time: r.r.From} }
func (r *ReturnsResolver) To() graphql.Time            { return graphql.Time{Time: r.r.To} }
func (r *ReturnsResolver) Realized() Money             { return money(r.r.Realized, r.currency()) }
func (r *ReturnsResolver) Income() Money               { return money(r.r.Income, r.currency()) }
func (r *ReturnsResolver) Costs() Money                { return money(r.r.Costs, r.currency()) }
func (r *ReturnsResolver) ValueChange() Money          { return money(r.r.ValueChange, r.currency()) }
func (r *ReturnsResolver) Total() Money                { return money(r.r.Total, r.currency()) }
func (r *ReturnsResolver) TimeWeightedReturn() float64 { return r.twr }
func (r *ReturnsResolver) currency() string {
	if r.r.Currency != "" {
		return r.r.Currency
	}
	return defaultCurrency
}

// Returns resolves PortfolioSnapshot.returns.
func (r *SnapshotResolver) Returns(args struct{ Period string }) (*ReturnsResolver, error) {
	to := r.snap.Time
	from, err := periodStart(args.Period, to, r.snap.FirstTransactionTime)
	if err != nil {
		return nil, err
	}
	// The window is (from, to]; a transaction exactly at the period's
	// start — the first one ever for ALL_TIME, one dated 1 January for
	// YEAR_TO_DATE — belongs to it, so the start moves a second before.
	// Whole seconds: a browser rounds finer fractions up.
	from = from.Add(-time.Second)
	period := args.Period
	return &ReturnsResolver{
		period: &period,
		r:      finance.ReturnsOver(r.txs, from, to, r.quote),
		twr:    finance.TimeWeightedReturn(r.txs, from, to, r.quote),
	}, nil
}

// ClosedPositions resolves PortfolioSnapshot.closedPositions: the
// securities whose units net to nothing by the snapshot time although
// they had transactions, each with its lifetime returns.
func (r *SnapshotResolver) ClosedPositions(ctx context.Context) ([]*ClosedPositionResolver, error) {
	type group struct {
		units    float64
		closedAt time.Time
		txs      []*persistence.Transaction
	}
	groups := map[string]*group{}
	var order []string
	for _, tx := range r.txs {
		if !tx.SecurityID.Valid || tx.Time.After(r.snap.Time) {
			continue
		}
		g, seen := groups[tx.SecurityID.String]
		if !seen {
			g = &group{}
			groups[tx.SecurityID.String] = g
			order = append(order, tx.SecurityID.String)
		}
		g.txs = append(g.txs, tx)
		switch tx.Type {
		case "BUY", "DELIVERY_INBOUND":
			g.units += tx.Units
		case "SELL", "DELIVERY_OUTBOUND":
			g.units -= tx.Units
			if tx.Time.After(g.closedAt) {
				g.closedAt = tx.Time
			}
		}
	}

	out := []*ClosedPositionResolver{}
	for _, id := range order {
		g := groups[id]
		if g.closedAt.IsZero() || g.units > 1e-6 {
			continue
		}
		security, err := r.db.GetSecurity(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, &ClosedPositionResolver{
			asset:    &AssetResolver{db: r.db, security: security},
			closedAt: g.closedAt,
			returns:  finance.ReturnsOver(g.txs, time.Time{}, r.snap.Time, r.quote),
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].closedAt.After(out[j].closedAt) })
	return out, nil
}

// ClosedPositionResolver resolves the ClosedPosition GraphQL type.
type ClosedPositionResolver struct {
	asset    *AssetResolver
	closedAt time.Time
	returns  finance.Returns
}

func (r *ClosedPositionResolver) Asset() *AssetResolver  { return r.asset }
func (r *ClosedPositionResolver) ClosedAt() graphql.Time { return graphql.Time{Time: r.closedAt} }
func (r *ClosedPositionResolver) Realized() Money {
	return money(r.returns.Realized, r.returns.Currency)
}
func (r *ClosedPositionResolver) Income() Money { return money(r.returns.Income, r.returns.Currency) }
func (r *ClosedPositionResolver) Costs() Money  { return money(r.returns.Costs, r.returns.Currency) }
func (r *ClosedPositionResolver) Total() Money  { return money(r.returns.Total, r.returns.Currency) }

// ReturnsByYear resolves PortfolioSnapshot.returnsByYear: one Returns per
// calendar year from the first transaction's to the snapshot's, the last
// one ending at the snapshot time.
func (r *SnapshotResolver) ReturnsByYear() []*ReturnsResolver {
	out := []*ReturnsResolver{}
	if r.snap.FirstTransactionTime.IsZero() {
		return out
	}
	to := r.snap.Time
	for year := r.snap.FirstTransactionTime.Year(); year <= to.Year(); year++ {
		from := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC).Add(-time.Second)
		end := time.Date(year+1, time.January, 1, 0, 0, 0, 0, time.UTC).Add(-time.Second)
		if end.After(to) {
			end = to
		}
		out = append(out, &ReturnsResolver{
			r:   finance.ReturnsOver(r.txs, from, end, r.quote),
			twr: finance.TimeWeightedReturn(r.txs, from, end, r.quote),
		})
	}
	return out
}
