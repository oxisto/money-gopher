package api

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/graph-gophers/graphql-go"

	"github.com/oxisto/money-gopher/internal/auth"
	"github.com/oxisto/money-gopher/internal/finance"
	"github.com/oxisto/money-gopher/internal/fx"
	"github.com/oxisto/money-gopher/internal/persistence"
)

// RunDividendRefresh refreshes the dividend announcements now and then at
// every interval, until ctx ends. divvyDiaryURL overrides DivvyDiary's
// address; empty means the production API.
func RunDividendRefresh(ctx context.Context, db *persistence.DB, interval time.Duration, divvyDiaryURL string) {
	r := &RootResolver{db: db, divvyDiaryURL: divvyDiaryURL}
	for {
		n, err := r.refreshDividendAnnouncements(ctx)
		if err != nil {
			slog.Warn("dividend announcements not refreshed", "err", err)
		} else if n > 0 {
			slog.Info("dividend announcements refreshed", "securities", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

// refreshDividendAnnouncements asks DivvyDiary, with each person's key, for
// the dividends of what that person holds, and stores them. A security
// several persons hold is asked for once. One that fails is logged and
// skipped: the next refresh tries again.
func (r *RootResolver) refreshDividendAnnouncements(ctx context.Context) (int, error) {
	keys, err := r.db.ListDivvyDiaryKeys(ctx)
	if err != nil {
		return 0, err
	}
	now := time.Now().UTC()
	done := map[string]bool{}
	for _, k := range keys {
		client := r.divvyDiaryClient(k.ApiKey)
		txs, err := allPersonTransactions(ctx, r.db, k.PersonID)
		if err != nil {
			return len(done), err
		}
		for _, pos := range finance.SnapshotAt(txs, now, noQuote).Positions {
			if done[pos.SecurityID] || pos.Units <= 0 {
				continue
			}
			done[pos.SecurityID] = true
			isin, err := securityISIN(ctx, r.db, pos.SecurityID)
			if err != nil {
				return len(done), err
			}
			if isin == "" {
				continue
			}
			dividends, err := client.Dividends(ctx, isin)
			if err != nil {
				slog.Warn("no dividends from DivvyDiary", "isin", isin, "err", err)
				continue
			}
			for _, d := range dividends {
				ex, err := time.Parse("2006-01-02", d.ExDate)
				if err != nil {
					continue
				}
				pay, err := time.Parse("2006-01-02", d.PayDate)
				if err != nil {
					pay = ex
				}
				amount, err := persistence.NewDecimal(strconv.FormatFloat(d.Amount, 'f', -1, 64))
				if err != nil || d.Currency == "" {
					continue
				}
				if err := r.db.UpsertDividendAnnouncement(ctx, persistence.UpsertDividendAnnouncementParams{
					SecurityID: pos.SecurityID,
					ExDate:     ex,
					PayDate:    pay,
					Amount:     amount,
					Currency:   d.Currency,
					FetchedAt:  now,
				}); err != nil {
					return len(done), err
				}
			}
		}
	}
	return len(done), nil
}

func noQuote(string, string, time.Time) (persistence.Decimal, bool) {
	return persistence.Decimal{}, false
}

// securityISIN is a security's ISIN, or empty when it has none.
func securityISIN(ctx context.Context, db *persistence.DB, securityID string) (string, error) {
	ids, err := db.ListSecurityIdentifiers(ctx, securityID)
	if err != nil {
		return "", err
	}
	for _, id := range ids {
		if id.Kind == "ISIN" {
			return id.Value, nil
		}
	}
	return "", nil
}

// AnnouncedDividendResolver resolves the AnnouncedDividend type.
type AnnouncedDividendResolver struct {
	db       *persistence.DB
	security *persistence.Security
	a        *persistence.DividendAnnouncement
	units    float64
	amount   int64
	currency string
	booked   bool
}

func (r *AnnouncedDividendResolver) Asset() *AssetResolver {
	return &AssetResolver{db: r.db, security: r.security}
}
func (r *AnnouncedDividendResolver) ExDate() graphql.Time  { return graphql.Time{Time: r.a.ExDate} }
func (r *AnnouncedDividendResolver) PayDate() graphql.Time { return graphql.Time{Time: r.a.PayDate} }
func (r *AnnouncedDividendResolver) PerShare() Decimal     { return Decimal(r.a.Amount) }
func (r *AnnouncedDividendResolver) PerShareCurrency() string {
	return r.a.Currency
}
func (r *AnnouncedDividendResolver) Units() float64 { return r.units }
func (r *AnnouncedDividendResolver) Amount() Money  { return money(r.amount, r.currency) }
func (r *AnnouncedDividendResolver) Booked() bool   { return r.booked }

// AnnouncedDividends resolves Query.announcedDividends: the dividends
// DivvyDiary reports for what the active person held at each ex-date,
// paid within [from, to). The amount is before tax, converted at the
// rates of the pay date, or the newest for one still to come.
func (r *RootResolver) AnnouncedDividends(ctx context.Context, args struct{ From, To graphql.Time }) ([]*AnnouncedDividendResolver, error) {
	person, err := auth.PersonFromContext(ctx)
	if err != nil {
		return nil, err
	}
	txs, err := allPersonTransactions(ctx, r.db, person.ID)
	if err != nil {
		return nil, err
	}
	currency := defaultCurrency
	if len(txs) > 0 {
		currency = txs[0].Currency
	}
	bySecurity := map[string][]*persistence.Transaction{}
	for _, tx := range txs {
		if tx.SecurityID.Valid && tx.PortfolioID.Valid {
			bySecurity[tx.SecurityID.String] = append(bySecurity[tx.SecurityID.String], tx)
		}
	}
	rates := &quoteCache{ctx: ctx, db: r.db, listings: map[string]*persistence.Listing{}, quotes: map[string][]*persistence.Quote{}, rates: map[string][]*persistence.FxRate{}}

	out := []*AnnouncedDividendResolver{}
	for securityID, stxs := range bySecurity {
		announcements, err := r.db.ListDividendAnnouncements(ctx, securityID)
		if err != nil {
			return nil, err
		}
		var security *persistence.Security
		for _, a := range announcements {
			if a.PayDate.Before(args.From.Time) || !a.PayDate.Before(args.To.Time) {
				continue
			}
			units := unitsBefore(stxs, a.ExDate)
			if units <= 0 {
				continue
			}
			if security == nil {
				if security, err = r.db.GetSecurity(ctx, securityID); err != nil {
					return nil, err
				}
			}
			at := a.PayDate
			if now := time.Now(); at.After(now) {
				at = now
			}
			converted, err := fx.Convert(ctx, rates, a.Amount.MulFloat(units), a.Currency, currency, at)
			if err != nil {
				// No rate to convert with: leave it out rather than show
				// a foreign amount as if it were euros.
				continue
			}
			out = append(out, &AnnouncedDividendResolver{
				db:       r.db,
				security: security,
				a:        a,
				units:    units,
				amount:   converted.MulInt(100).RoundToInt64(),
				currency: currency,
				booked:   dividendBooked(stxs, a.PayDate),
			})
		}
	}
	return out, nil
}

// unitsBefore is how many units the transactions held just before t: what
// is entitled to a dividend going ex on t.
func unitsBefore(txs []*persistence.Transaction, t time.Time) float64 {
	units := 0.0
	for _, tx := range txs {
		if !tx.Time.Before(t) {
			continue
		}
		switch tx.Type {
		case "BUY", "DELIVERY_INBOUND":
			units += tx.Units
		case "SELL", "DELIVERY_OUTBOUND":
			units -= tx.Units
		}
	}
	if units < 1e-9 {
		return 0
	}
	return units
}

// dividendBooked reports whether a dividend of the security is in the
// books within ten days of the pay date: banks credit a few days apart
// from the announced date.
func dividendBooked(txs []*persistence.Transaction, pay time.Time) bool {
	for _, tx := range txs {
		if tx.Type == "DIVIDEND" && absDuration(tx.Time.Sub(pay)) <= 10*24*time.Hour {
			return true
		}
	}
	return false
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
