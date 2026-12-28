package api

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/graph-gophers/graphql-go"

	"github.com/oxisto/money-gopher/internal/auth"
	"github.com/oxisto/money-gopher/internal/divvydiary"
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

// refreshDividendAnnouncements asks DivvyDiary for the dividends of what
// any person holds, and stores them: the data is public, so no key is
// needed, and a security several persons hold is asked for once. For
// logins with a key it also stores the tax DivvyDiary deducts for them,
// the fallback for a dividend with no history to estimate the net from.
// A security that fails is logged and skipped: the next refresh tries
// again.
func (r *RootResolver) refreshDividendAnnouncements(ctx context.Context) (int, error) {
	persons, err := r.db.ListAllPersons(ctx)
	if err != nil {
		return 0, err
	}
	public := r.divvyDiaryClient("")
	now := time.Now().UTC()
	done := map[string]bool{}
	for _, person := range persons {
		txs, err := allPersonTransactions(ctx, r.db, person.ID)
		if err != nil {
			return len(done), err
		}
		for _, pos := range finance.SnapshotAt(txs, now, noQuote).Positions {
			if done[pos.SecurityID] || pos.Units <= 0 {
				continue
			}
			done[pos.SecurityID] = true
			if err := r.refreshSecurityDividends(ctx, public, pos.SecurityID, now); err != nil {
				return len(done), err
			}
		}
	}

	keys, err := r.db.ListDivvyDiaryKeys(ctx)
	if err != nil {
		return len(done), err
	}
	for _, k := range keys {
		session, err := r.divvyDiaryClient(k.ApiKey).Session(ctx)
		if err != nil {
			slog.Warn("no DivvyDiary session", "user", k.UserID, "err", err)
			continue
		}
		rate := 0.0
		if session.Taxes {
			rate = session.DefaultTaxRate
		}
		dec, err := persistence.NewDecimal(strconv.FormatFloat(rate, 'f', -1, 64))
		if err != nil {
			continue
		}
		if err := r.db.SetDivvyDiaryTaxRate(ctx, persistence.SetDivvyDiaryTaxRateParams{TaxRate: dec, UserID: k.UserID}); err != nil {
			return len(done), err
		}
	}
	return len(done), nil
}

// refreshSecurityDividends stores what DivvyDiary knows of one security's
// dividends; a security without an ISIN or an answer is skipped.
func (r *RootResolver) refreshSecurityDividends(ctx context.Context, client *divvydiary.Client, securityID string, now time.Time) error {
	isin, err := securityISIN(ctx, r.db, securityID)
	if err != nil || isin == "" {
		return err
	}
	dividends, err := client.Dividends(ctx, isin)
	if err != nil {
		slog.Warn("no dividends from DivvyDiary", "isin", isin, "err", err)
		return nil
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
			SecurityID: securityID,
			ExDate:     ex,
			PayDate:    pay,
			Amount:     amount,
			Currency:   d.Currency,
			Forecast:   d.Forecast,
			Special:    d.Special,
			FetchedAt:  now,
		}); err != nil {
			return err
		}
	}
	return nil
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
	gross    int64
	net      int64
	basis    string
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
func (r *AnnouncedDividendResolver) Gross() Money   { return money(r.gross, r.currency) }
func (r *AnnouncedDividendResolver) Amount() Money  { return money(r.net, r.currency) }
func (r *AnnouncedDividendResolver) Basis() string  { return r.basis }
func (r *AnnouncedDividendResolver) Forecast() bool { return r.a.Forecast }
func (r *AnnouncedDividendResolver) Special() bool  { return r.a.Special }
func (r *AnnouncedDividendResolver) Booked() bool   { return r.booked }

// AnnouncedDividends resolves Query.announcedDividends: the dividends
// DivvyDiary reports for what the active person held at each ex-date,
// paid within [from, to). The gross is converted at the rates of the pay
// date, or the newest for one still to come. What arrives after tax is
// estimated from the security's own past payouts, which carry every tax
// that applied to it, else with the rate DivvyDiary deducts for the
// person, else left at the gross.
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
	// The tax rate of the signed-in login's DivvyDiary account, if any.
	var taxRate persistence.Decimal
	if user, err := auth.UserFromContext(ctx); err == nil {
		taxRate, err = r.db.GetDivvyDiaryTaxRate(ctx, user.ID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	rates := &quoteCache{ctx: ctx, db: r.db, listings: map[string]*persistence.Listing{}, quotes: map[string][]*persistence.Quote{}, rates: map[string][]*persistence.FxRate{}}
	now := time.Now()

	// grossOf is what an announcement pays on units, in minor units of
	// the person's currency; false when no rate converts it.
	grossOf := func(a *persistence.DividendAnnouncement, units float64) (int64, bool) {
		at := a.PayDate
		if at.After(now) {
			at = now
		}
		converted, err := fx.Convert(ctx, rates, a.Amount.MulFloat(units), a.Currency, currency, at)
		if err != nil {
			return 0, false
		}
		return converted.MulInt(100).RoundToInt64(), true
	}

	out := []*AnnouncedDividendResolver{}
	for securityID, stxs := range bySecurity {
		announcements, err := r.db.ListDividendAnnouncements(ctx, securityID)
		if err != nil {
			return nil, err
		}
		ratio, haveRatio := pastNetRatio(announcements, stxs, now, grossOf)
		var security *persistence.Security
		for _, a := range announcements {
			if a.PayDate.Before(args.From.Time) || !a.PayDate.Before(args.To.Time) {
				continue
			}
			units := unitsBefore(stxs, a.ExDate)
			if units <= 0 {
				continue
			}
			gross, ok := grossOf(a, units)
			if !ok {
				// No rate to convert with: leave it out rather than show
				// a foreign amount as if it were the person's currency.
				continue
			}
			if security == nil {
				if security, err = r.db.GetSecurity(ctx, securityID); err != nil {
					return nil, err
				}
			}
			d := &AnnouncedDividendResolver{
				db: r.db, security: security, a: a, units: units, gross: gross, net: gross,
				basis: "GROSS", currency: currency, booked: dividendBooked(stxs, a.PayDate),
			}
			switch {
			case haveRatio:
				d.net, d.basis = int64(math.Round(float64(gross)*ratio)), "PAST_PAYOUTS"
			case taxRate.Valid:
				d.net = persistence.NewDecimalFromInt64(gross).Mul(persistence.NewDecimalFromInt64(1).Sub(taxRate)).RoundToInt64()
				d.basis = "DIVVYDIARY_TAX"
			}
			out = append(out, d)
		}
	}
	return out, nil
}

// pastNetRatio is the median share of the gross that arrived for the
// security's last four paid dividends of the past three years: what the
// bank booked, against what DivvyDiary says was paid on the units held.
// It covers withholding tax, the German taxes and any allowance as they
// applied. A ratio outside (0, 1.05] points to a mismatch and is skipped.
func pastNetRatio(announcements []*persistence.DividendAnnouncement, txs []*persistence.Transaction, now time.Time, grossOf func(*persistence.DividendAnnouncement, float64) (int64, bool)) (float64, bool) {
	var ratios []float64
	for i := len(announcements) - 1; i >= 0 && len(ratios) < 4; i-- {
		a := announcements[i]
		if a.PayDate.After(now) || a.PayDate.Before(now.AddDate(-3, 0, 0)) {
			continue
		}
		units := unitsBefore(txs, a.ExDate)
		if units <= 0 {
			continue
		}
		booked := bookedDividend(txs, a.PayDate)
		if booked == nil || booked.CashDelta <= 0 {
			continue
		}
		gross, ok := grossOf(a, units)
		if !ok || gross <= 0 {
			continue
		}
		if ratio := float64(booked.CashDelta) / float64(gross); ratio > 0 && ratio <= 1.05 {
			ratios = append(ratios, ratio)
		}
	}
	if len(ratios) == 0 {
		return 0, false
	}
	slices.Sort(ratios)
	return ratios[len(ratios)/2], true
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
	return bookedDividend(txs, pay) != nil
}

// bookedDividend is the security's dividend booked closest to the pay
// date, within ten days, or nil.
func bookedDividend(txs []*persistence.Transaction, pay time.Time) *persistence.Transaction {
	var best *persistence.Transaction
	for _, tx := range txs {
		if tx.Type != "DIVIDEND" || absDuration(tx.Time.Sub(pay)) > 10*24*time.Hour {
			continue
		}
		if best == nil || absDuration(tx.Time.Sub(pay)) < absDuration(best.Time.Sub(pay)) {
			best = tx
		}
	}
	return best
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
