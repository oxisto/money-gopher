package quotes

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/oxisto/money-gopher/internal/auth"
	"github.com/oxisto/money-gopher/internal/persistence"
)

// fake is a Provider returning a fixed quote, remembering what it was asked.
type fake struct {
	name string
	ins  []Instrument
	err  error
}

func (f *fake) Name() string { return f.name }

func (f *fake) LatestQuote(_ context.Context, ins Instrument) (Quote, error) {
	f.ins = append(f.ins, ins)
	if f.err != nil {
		return Quote{}, f.err
	}
	price, _ := persistence.NewDecimal("123.45")
	return Quote{Price: price, Time: time.Date(2026, 7, 3, 0, 0, 0, 0, time.UTC)}, nil
}

func TestUpdater(t *testing.T) {
	db, err := persistence.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB() error = %v", err)
	}
	t.Cleanup(func() { db.Close() })

	ctx := context.Background()

	// One security with an ISIN and two listings: one with a provider, one
	// without (which must be left alone).
	security, err := db.CreateSecurity(ctx, persistence.CreateSecurityParams{
		ID: "sec", DisplayName: "Test Security",
	})
	if err != nil {
		t.Fatalf("CreateSecurity() error = %v", err)
	}
	err = db.CreateSecurityIdentifier(ctx, persistence.CreateSecurityIdentifierParams{
		SecurityID: security.ID, Kind: "ISIN", Value: "IE00BK5BQT80",
	})
	if err != nil {
		t.Fatalf("CreateSecurityIdentifier() error = %v", err)
	}
	withProvider, err := db.CreateListing(ctx, persistence.CreateListingParams{
		ID: "l1", SecurityID: security.ID, Ticker: "TST", Currency: "EUR",
		QuoteProvider: sql.NullString{String: "fake", Valid: true},
	})
	if err != nil {
		t.Fatalf("CreateListing() error = %v", err)
	}
	_, err = db.CreateListing(ctx, persistence.CreateListingParams{
		ID: "l2", SecurityID: security.ID, Ticker: "TST2", Currency: "EUR",
	})
	if err != nil {
		t.Fatalf("CreateListing() error = %v", err)
	}

	provider := &fake{name: "fake"}
	updater := &Updater{DB: db, Registry: NewRegistry(provider)}

	updated, err := updater.UpdateAll(ctx)
	if err != nil {
		t.Fatalf("UpdateAll() error = %v", err)
	}
	if updated != 1 {
		t.Errorf("updated = %d, want 1", updated)
	}

	// The provider got the listing attributes and the ISIN.
	if len(provider.ins) != 1 {
		t.Fatalf("provider calls = %d, want 1", len(provider.ins))
	}
	if ins := provider.ins[0]; ins.Ticker != "TST" || ins.ISIN != "IE00BK5BQT80" {
		t.Errorf("instrument = %+v", ins)
	}

	// The quote landed in the history.
	quote, err := db.GetLatestQuote(ctx, withProvider.ID)
	if err != nil {
		t.Fatalf("GetLatestQuote() error = %v", err)
	}
	if quote.Price.StringPrec(2) != "123.45" {
		t.Errorf("stored price = %s, want 123.45", quote.Price.StringPrec(2))
	}

	// With a history provider in the registry, the daily close wins over
	// the provider's own print; when it has no history for the
	// instrument, the print is stored after all.
	hist := &historian{fake: fake{name: "hist"}}
	updater.Registry = NewRegistry(provider, hist)
	provider.ins = nil
	if updated, err := updater.UpdateAll(ctx); err != nil || updated != 1 {
		t.Fatalf("UpdateAll() with a history provider = %d, %v; want 1, nil", updated, err)
	}
	quote, err = db.GetLatestQuote(ctx, withProvider.ID)
	if err != nil || quote.Price.StringPrec(2) != "100.00" {
		t.Errorf("stored price with a history provider = %v, %v; want the close 100.00", quote, err)
	}
	if len(provider.ins) != 0 {
		t.Errorf("the listing's own provider was asked although the history had the close")
	}
	hist.err = errors.New("unknown instrument")
	if updated, err := updater.UpdateAll(ctx); err != nil || updated != 1 {
		t.Fatalf("UpdateAll() with a failing history = %d, %v; want 1, nil", updated, err)
	}
	if len(provider.ins) != 1 {
		t.Errorf("provider calls after a failing history = %d, want 1 (the print as the fallback)", len(provider.ins))
	}
	updater.Registry = NewRegistry(provider)

	// A failing provider is reported but counted as not updated.
	provider.err = errors.New("boom")
	updated, err = updater.UpdateAll(ctx)
	if updated != 0 || err == nil {
		t.Errorf("UpdateAll() with failing provider = %d, %v; want 0 and an error", updated, err)
	}

	// UpdateSecurities goes through the same path.
	provider.err = nil
	updated, err = updater.UpdateSecurities(ctx, []string{security.ID})
	if err != nil || updated != 1 {
		t.Errorf("UpdateSecurities() = %d, %v; want 1, nil", updated, err)
	}

	// A security that was bought and sold out again is skipped by the
	// scheduled run — its feed has probably dropped it, and no figure
	// depends on a fresh price — but an explicit request still fetches it.
	matured, err := db.CreateSecurity(ctx, persistence.CreateSecurityParams{ID: "matured", DisplayName: "3,00 % Matured Bond"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateListing(ctx, persistence.CreateListingParams{
		ID: "l3", SecurityID: matured.ID, Ticker: "XS0000000000", Currency: "EUR",
		QuoteProvider: sql.NullString{String: "fake", Valid: true},
	}); err != nil {
		t.Fatal(err)
	}
	// Trades settle against an account, which belongs to a person.
	_, person, err := auth.EnsureDevUser(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	account, err := db.CreateCashAccount(ctx, persistence.CreateCashAccountParams{
		ID: "acct", PersonID: person.ID, DisplayName: "Giro", Currency: "EUR",
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, trade := range []struct {
		typ   string
		units float64
	}{{"BUY", 50}, {"SELL", 20}, {"SELL", 30}} {
		if _, err := db.CreateTransaction(ctx, persistence.CreateTransactionParams{
			ID: fmt.Sprintf("trade%d", i), Type: trade.typ, Time: time.Date(2025, time.Month(i+1), 1, 0, 0, 0, 0, time.UTC),
			SecurityID:    sql.NullString{String: matured.ID, Valid: true},
			CashAccountID: sql.NullString{String: account.ID, Valid: true},
			Units:         trade.units, Currency: "EUR",
		}); err != nil {
			t.Fatal(err)
		}
	}
	provider.ins = nil
	if updated, err := updater.UpdateAll(ctx); err != nil || updated != 1 {
		t.Errorf("UpdateAll() with a sold-out security = %d, %v; want 1, nil", updated, err)
	}
	for _, ins := range provider.ins {
		if ins.Ticker == "XS0000000000" {
			t.Errorf("UpdateAll() fetched the sold-out security")
		}
	}
	if updated, err := updater.UpdateSecurities(ctx, []string{matured.ID}); err != nil || updated != 1 {
		t.Errorf("UpdateSecurities() for the sold-out security = %d, %v; want 1, nil", updated, err)
	}
}

// historian is a HistoryProvider returning one quote per day asked for,
// remembering the period.
type historian struct {
	fake
	from, to time.Time
	// currency marks the quotes as another exchange's; empty for the
	// instrument's own.
	currency string
}

func (h *historian) History(_ context.Context, ins Instrument, from, to time.Time) ([]Quote, error) {
	h.ins = append(h.ins, ins)
	h.from, h.to = from, to
	if h.err != nil {
		return nil, h.err
	}
	price, _ := persistence.NewDecimal("100")
	var quotes []Quote
	for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
		quotes = append(quotes, Quote{Price: price, Time: day, Currency: h.currency})
	}
	return quotes, nil
}

// TestBackfill fills the past of a listing up to its first stored quote,
// through the registry's history provider when the listing's own has
// none, and leaves a listing alone whose history already reaches back.
func TestBackfill(t *testing.T) {
	db, err := persistence.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB() error = %v", err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()

	security, err := db.CreateSecurity(ctx, persistence.CreateSecurityParams{ID: "sec", DisplayName: "Test Security"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.CreateSecurityIdentifier(ctx, persistence.CreateSecurityIdentifierParams{SecurityID: security.ID, Kind: "ISIN", Value: "IE00BK5BQT80"}); err != nil {
		t.Fatal(err)
	}
	listing, err := db.CreateListing(ctx, persistence.CreateListingParams{
		ID: "l1", SecurityID: security.ID, Ticker: "IE00BK5BQT80", Currency: "EUR",
		QuoteProvider: sql.NullString{String: "fake", Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	first := time.Date(2026, 7, 3, 16, 0, 0, 0, time.UTC)
	price, _ := persistence.NewDecimal("123.45")
	if err := db.CreateQuote(ctx, persistence.CreateQuoteParams{ListingID: listing.ID, Time: first, Price: price}); err != nil {
		t.Fatal(err)
	}

	// The listing's provider knows no history: the backfill fails for it.
	updater := &Updater{DB: db, Registry: NewRegistry(&fake{name: "fake"})}
	if filled, err := updater.Backfill(ctx, time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)); filled != 0 || err == nil {
		t.Errorf("Backfill() without a history provider = %d, %v; want 0 and an error", filled, err)
	}

	// With one, the days before the first stored quote are filled, and
	// the day of that quote is left to it.
	hist := &historian{fake: fake{name: "hist"}}
	updater.Registry = NewRegistry(&fake{name: "fake"}, hist)
	from := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	filled, err := updater.Backfill(ctx, from)
	if err != nil || filled != 1 {
		t.Fatalf("Backfill() = %d, %v; want 1, nil", filled, err)
	}
	if len(hist.ins) != 1 || hist.ins[0].ISIN != "IE00BK5BQT80" || !hist.from.Equal(from) || !hist.to.Equal(first) {
		t.Errorf("history asked with %+v from %v to %v", hist.ins, hist.from, hist.to)
	}
	quotes, err := db.ListQuotes(ctx, persistence.ListQuotesParams{ListingID: listing.ID, Time: time.Time{}, Time_2: time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(quotes) != 4 { // 1, 2, 3 July from the history, the stored one
		t.Fatalf("quotes = %d, want 4", len(quotes))
	}
	if !quotes[0].Time.Equal(from) || quotes[0].Price.StringPrec(2) != "100.00" {
		t.Errorf("quotes[0] = %s at %v", quotes[0].Price.StringPrec(2), quotes[0].Time)
	}
	if !quotes[3].Time.Equal(first) || quotes[3].Price.StringPrec(2) != "123.45" {
		t.Errorf("the stored quote was replaced: %s at %v", quotes[3].Price.StringPrec(2), quotes[3].Time)
	}

	// The history now reaches back to from: a second run asks nothing.
	hist.ins = nil
	if filled, err := updater.Backfill(ctx, from); err != nil || filled != 0 || len(hist.ins) != 0 {
		t.Errorf("Backfill() again = %d, %v, %d calls; want 0, nil, 0", filled, err, len(hist.ins))
	}

	// A history in dollars for a euro listing is converted at the day's
	// rate; a day without a rate is left out rather than stored unconverted.
	foreign, err := db.CreateListing(ctx, persistence.CreateListingParams{
		ID: "l2", SecurityID: security.ID, Ticker: "US4592001014", Currency: "EUR",
		QuoteProvider: sql.NullString{String: "fake", Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	rate, _ := persistence.NewDecimal("1.25")
	if err := db.CreateFxRate(ctx, persistence.CreateFxRateParams{Currency: "USD", Time: from.AddDate(0, 0, 1), Rate: rate}); err != nil {
		t.Fatal(err)
	}
	hist.currency = "USD"
	if filled, err := updater.Backfill(ctx, from); err != nil || filled != 1 {
		t.Fatalf("Backfill() of the foreign listing = %d, %v; want 1, nil", filled, err)
	}
	quotes, err = db.ListQuotes(ctx, persistence.ListQuotesParams{ListingID: foreign.ID, Time: time.Time{}, Time_2: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if len(quotes) == 0 || !quotes[0].Time.Equal(from.AddDate(0, 0, 1)) {
		t.Fatalf("foreign quotes = %+v, want the first on the first day with a rate", quotes)
	}
	if quotes[0].Price.StringPrec(2) != "80.00" {
		t.Errorf("converted price = %s, want 80.00 (100 USD at 1.25)", quotes[0].Price.StringPrec(2))
	}
}
