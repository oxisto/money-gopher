package quotes

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/oxisto/money-gopher/internal/fx"
	"github.com/oxisto/money-gopher/internal/persistence"
)

// Updater fetches the latest quotes for listings from their configured
// providers and appends them to the quote history.
type Updater struct {
	DB       *persistence.DB
	Registry *Registry
	// FX, when set, is refreshed along with the quotes: a price is only as
	// useful as the rate that values it in the portfolio's currency.
	FX *fx.Updater
}

// UpdateAll updates every listing that has a quote provider, and the
// exchange rates. It returns the number of listings that got a new quote
// and the collected errors of the ones that failed; one broken provider
// does not stop the others.
func (u *Updater) UpdateAll(ctx context.Context) (int, error) {
	listings, err := u.DB.ListListingsWithProvider(ctx)
	if err != nil {
		return 0, err
	}

	updated, errs := u.update(ctx, listings)
	if u.FX != nil {
		if _, err := u.FX.UpdateAll(ctx); err != nil {
			errs = errors.Join(errs, fmt.Errorf("fx rates: %w", err))
		}
	}
	return updated, errs
}

// UpdateSecurities updates all provider-backed listings of the given
// securities.
func (u *Updater) UpdateSecurities(ctx context.Context, securityIDs []string) (int, error) {
	var listings []*persistence.Listing
	for _, id := range securityIDs {
		ls, err := u.DB.ListListings(ctx, id)
		if err != nil {
			return 0, err
		}
		for _, l := range ls {
			if l.QuoteProvider.Valid {
				listings = append(listings, l)
			}
		}
	}

	return u.update(ctx, listings)
}

func (u *Updater) update(ctx context.Context, listings []*persistence.Listing) (updated int, errs error) {
	for _, listing := range listings {
		if err := u.updateListing(ctx, listing); err != nil {
			errs = errors.Join(errs, fmt.Errorf("listing %s (%s): %w", listing.ID, listing.Ticker, err))
			continue
		}
		updated++
	}

	return updated, errs
}

// Backfill fills the quote history of every provided listing from `from`
// up to its first stored quote, the sold-out ones included, so that past
// snapshots value positions at what they were worth and not at what they
// cost. A listing whose history already reaches back to `from` is left
// alone, so is everything from its first stored quote on. The exchange
// rates get their full history too. It returns the number of listings
// that received quotes and the collected errors of the ones that failed.
func (u *Updater) Backfill(ctx context.Context, from time.Time) (filled int, errs error) {
	listings, err := u.DB.ListProvidedListings(ctx)
	if err != nil {
		return 0, err
	}

	// The rates first: a history found only in another currency is
	// converted with them as it is stored.
	if u.FX != nil {
		if _, err := u.FX.Backfill(ctx); err != nil {
			errs = errors.Join(errs, fmt.Errorf("fx rates: %w", err))
		}
	}

	for _, listing := range listings {
		n, err := u.backfillListing(ctx, listing, from)
		if err != nil {
			errs = errors.Join(errs, fmt.Errorf("listing %s (%s): %w", listing.ID, listing.Ticker, err))
			continue
		}
		if n > 0 {
			filled++
		}
	}
	return filled, errs
}

// backfillListing fetches and stores the quotes of one listing between
// `from` and its first stored quote, and returns how many it stored. A
// history quoted in another currency, a US stock that ING lists in
// euros but Yahoo knows on the NYSE, is converted at the ECB reference
// rate of each day; a day without a rate is left out.
func (u *Updater) backfillListing(ctx context.Context, listing *persistence.Listing, from time.Time) (int, error) {
	to := time.Now()
	first, err := u.DB.GetFirstQuote(ctx, listing.ID)
	switch {
	case err == nil:
		if !first.Time.After(from) {
			return 0, nil
		}
		to = first.Time
	case !errors.Is(err, sql.ErrNoRows):
		return 0, err
	}

	provider, ok := u.Registry.History(listing.QuoteProvider.String)
	if !ok {
		return 0, fmt.Errorf("no provider keeps a history for %q", listing.QuoteProvider.String)
	}

	ins, err := u.instrument(ctx, listing)
	if err != nil {
		return 0, err
	}

	// The fetch has a minute; the store afterwards must not inherit a
	// deadline a slow feed has used up, or the transaction is rolled
	// back under it.
	fetchCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()

	quotes, err := provider.History(fetchCtx, ins, from, to)
	if err != nil {
		return 0, err
	}

	// A history in another currency is converted before the store, with
	// the rates loaded once: a lookup per quote inside the transaction
	// held the database for a minute per listing.
	rates, err := u.rates(ctx, quotes, listing.Currency)
	if err != nil {
		return 0, err
	}
	var params []persistence.CreateQuoteParams
	for _, quote := range quotes {
		if !quote.Time.Before(to) {
			continue
		}
		price := quote.Price
		if quote.Currency != "" && quote.Currency != listing.Currency {
			if price, err = fx.Convert(ctx, rates, price, quote.Currency, listing.Currency, quote.Time); err != nil {
				continue
			}
		}
		params = append(params, persistence.CreateQuoteParams{ListingID: listing.ID, Time: quote.Time.UTC(), Price: price})
	}

	err = u.DB.Tx(ctx, func(q *persistence.Queries) error {
		for _, p := range params {
			if err := q.CreateQuote(ctx, p); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(params), nil
}

// rates loads the ECB rates the quotes' currencies and the listing's
// need, once each, into a store that answers from memory.
func (u *Updater) rates(ctx context.Context, quotes []Quote, currency string) (*rateStore, error) {
	store := &rateStore{rates: map[string][]*persistence.FxRate{}}
	for _, quote := range quotes {
		for _, c := range []string{quote.Currency, currency} {
			if c == "" || c == "EUR" {
				continue
			}
			if _, seen := store.rates[c]; seen {
				continue
			}
			rates, err := u.DB.ListFxRates(ctx, c)
			if err != nil {
				return nil, err
			}
			store.rates[c] = rates
		}
	}
	return store, nil
}

// rateStore implements fx.RateStore from rates loaded once per currency,
// oldest first.
type rateStore struct {
	rates map[string][]*persistence.FxRate
}

func (s *rateStore) GetFxRateBefore(_ context.Context, arg persistence.GetFxRateBeforeParams) (*persistence.FxRate, error) {
	rates := s.rates[arg.Currency]
	i := sort.Search(len(rates), func(i int) bool { return rates[i].Time.After(arg.Time) }) - 1
	if i < 0 {
		return nil, sql.ErrNoRows
	}
	return rates[i], nil
}

// instrument describes a listing to a provider: its own attributes and
// the security's external identifiers, which providers like ING go by.
func (u *Updater) instrument(ctx context.Context, listing *persistence.Listing) (Instrument, error) {
	ins := Instrument{
		Ticker:   listing.Ticker,
		Exchange: listing.Exchange.String,
		Currency: listing.Currency,
	}

	identifiers, err := u.DB.ListSecurityIdentifiers(ctx, listing.SecurityID)
	if err != nil {
		return ins, err
	}
	for _, id := range identifiers {
		switch id.Kind {
		case "ISIN":
			ins.ISIN = id.Value
		case "WKN":
			ins.WKN = id.Value
		}
	}
	return ins, nil
}

// updateListing fetches and stores one quote: the latest daily bar of
// the history provider when it knows the instrument, since that is an
// exchange's own price, and the listing's provider's last print
// otherwise. ING's header quotes Tradegate's last trade, which for a
// thinly traded stock can sit well away from the Xetra close; a bond is
// on no history feed and keeps the header.
func (u *Updater) updateListing(ctx context.Context, listing *persistence.Listing) error {
	provider, ok := u.Registry.Get(listing.QuoteProvider.String)
	if !ok {
		return fmt.Errorf("unknown quote provider %q", listing.QuoteProvider.String)
	}

	ins, err := u.instrument(ctx, listing)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()

	quote, ok := u.latestClose(ctx, listing, ins)
	if !ok {
		if quote, err = provider.LatestQuote(ctx, ins); err != nil {
			return err
		}
	}

	return u.DB.CreateQuote(ctx, persistence.CreateQuoteParams{
		ListingID: listing.ID,
		// Stored in UTC so the string representation sorts chronologically.
		Time:  quote.Time.UTC(),
		Price: quote.Price,
	})
}

// latestClose is the last daily bar the history provider has for the
// instrument, in the listing's currency, or false when it has none.
func (u *Updater) latestClose(ctx context.Context, listing *persistence.Listing, ins Instrument) (Quote, bool) {
	history, ok := u.Registry.History(listing.QuoteProvider.String)
	if !ok {
		return Quote{}, false
	}
	now := time.Now()
	quotes, err := history.History(ctx, ins, now.AddDate(0, 0, -7), now)
	if err != nil || len(quotes) == 0 {
		return Quote{}, false
	}
	quote := quotes[len(quotes)-1]
	if quote.Currency != "" && quote.Currency != listing.Currency {
		price, err := fx.Convert(ctx, u.DB, quote.Price, quote.Currency, listing.Currency, quote.Time)
		if err != nil {
			return Quote{}, false
		}
		quote.Price, quote.Currency = price, ""
	}
	return quote, true
}

// Run updates all quotes now and then every interval, until the context is
// cancelled. Errors are logged, not fatal.
func (u *Updater) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		updated, err := u.UpdateAll(ctx)
		if err != nil {
			slog.Error("quote update failed", "err", err, "updated", updated)
		} else if updated > 0 {
			slog.Info("quotes updated", "listings", updated)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
