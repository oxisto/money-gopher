// Package quotes provides pluggable quote providers and the updater that
// periodically fetches quotes for all listings and appends them to the
// quote history.
package quotes

import (
	"context"
	"errors"
	"time"

	"github.com/oxisto/money-gopher/internal/persistence"
)

// ErrEmptyResult is returned when a provider responded, but without a quote.
var ErrEmptyResult = errors.New("provider returned an empty result")

// Instrument carries everything a provider might need to identify a listed
// security: the listing's own attributes plus the security's external
// identifiers. Not every provider uses every field — Yahoo goes by ticker,
// ING by ISIN.
type Instrument struct {
	Ticker   string
	Exchange string
	// Currency is the ISO 4217 code the listing's quotes are denominated in.
	Currency string
	ISIN     string
	WKN      string
}

// Quote is one price observation returned by a provider.
type Quote struct {
	// Price in major units of the listing currency, e.g. "192.53". An exact
	// Decimal, converted directly from the provider's float64 via
	// persistence.DecimalFromFloat — see that function for why: it's the
	// single, unavoidable float64 boundary, done once, with no further
	// arithmetic (like a *100 minor-units conversion) folded into it.
	Price persistence.Decimal
	// Time is when the price was observed, as reported by the provider.
	Time time.Time
	// Currency is the ISO 4217 code the price is denominated in when it
	// is not the instrument's: a history found only on another exchange.
	// Empty means the instrument's own.
	Currency string
}

// Provider fetches quotes from one external source.
type Provider interface {
	// Name is the identifier stored in a listing's quote_provider column.
	Name() string
	// LatestQuote returns the most recent quote for the instrument.
	LatestQuote(ctx context.Context, ins Instrument) (Quote, error)
}

// HistoryProvider is a Provider that also has the past: one quote per
// trading day over a period.
type HistoryProvider interface {
	Provider
	// History returns the instrument's quotes within [from, to], oldest
	// first. A provider that does not know the instrument returns
	// ErrEmptyResult.
	History(ctx context.Context, ins Instrument, from, to time.Time) ([]Quote, error)
}

// Registry holds the available providers by name.
type Registry struct {
	providers map[string]Provider
	// history answers for the past of listings whose own provider has
	// none: the first HistoryProvider given to NewRegistry.
	history HistoryProvider
}

// NewRegistry builds a registry from the given providers.
func NewRegistry(providers ...Provider) *Registry {
	r := &Registry{providers: make(map[string]Provider, len(providers))}
	for _, p := range providers {
		r.providers[p.Name()] = p
		if h, ok := p.(HistoryProvider); ok && r.history == nil {
			r.history = h
		}
	}
	return r
}

// DefaultRegistry contains all built-in providers.
func DefaultRegistry() *Registry {
	return NewRegistry(NewYahoo(), NewING())
}

// Get returns the provider with the given name.
func (r *Registry) Get(name string) (Provider, bool) {
	p, ok := r.providers[name]
	return p, ok
}

// History returns the provider that has the past of a listing: its own,
// when it keeps one, otherwise the registry's fallback.
func (r *Registry) History(name string) (HistoryProvider, bool) {
	if h, ok := r.providers[name].(HistoryProvider); ok {
		return h, true
	}
	return r.history, r.history != nil
}

// Names returns the names of all registered providers, for display purposes.
func (r *Registry) Names() []string {
	names := make([]string, 0, len(r.providers))
	for name := range r.providers {
		names = append(names, name)
	}
	return names
}
