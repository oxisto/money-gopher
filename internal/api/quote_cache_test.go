package api

import (
	"context"
	"testing"
	"time"

	"github.com/oxisto/money-gopher/internal/auth"
	"github.com/oxisto/money-gopher/internal/persistence"
	"github.com/oxisto/money-gopher/internal/quotes"
)

// TestLatestQuoteFromMemory checks the per-request quote function: the
// newest quote at or before the time, converted at the newest rate at or
// before it, nothing before the first quote or for an unlisted security,
// and one load per request — a quote stored after the first price is not
// seen by the same function.
func TestLatestQuoteFromMemory(t *testing.T) {
	db, err := persistence.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB() error = %v", err)
	}
	t.Cleanup(func() { db.Close() })
	user, person, err := auth.EnsureDevUser(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := auth.WithPerson(auth.WithUser(context.Background(), user), person)
	schema := NewSchema(db, &quotes.Updater{DB: db, Registry: quotes.NewRegistry()})
	data := exec(t, schema, ctx, `mutation {
		createAsset(input: {
			displayName: "Pfizer Inc."
			identifiers: [{ kind: "ISIN", value: "US7170811035" }]
			listings: [{ ticker: "PFE", currency: "USD" }]
		}) { id listings { id } }
	}`, nil)
	security := data["createAsset"].(map[string]any)
	securityID := security["id"].(string)
	listingID := security["listings"].([]any)[0].(map[string]any)["id"].(string)

	day := func(month, d int) time.Time { return time.Date(2026, time.Month(month), d, 0, 0, 0, 0, time.UTC) }
	for _, q := range []struct {
		at    time.Time
		price string
	}{{day(1, 1), "100"}, {day(2, 1), "110"}, {day(3, 1), "120"}} {
		p, _ := persistence.NewDecimal(q.price)
		if err := db.CreateQuote(ctx, persistence.CreateQuoteParams{ListingID: listingID, Time: q.at, Price: p}); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range []struct {
		at   time.Time
		rate string
	}{{day(1, 1), "1.0"}, {day(2, 15), "1.1"}} {
		rate, _ := persistence.NewDecimal(r.rate)
		if err := db.CreateFxRate(ctx, persistence.CreateFxRateParams{Currency: "USD", Time: r.at, Rate: rate}); err != nil {
			t.Fatal(err)
		}
	}

	quote := latestQuote(ctx, db)
	want := func(at time.Time, currency, price string) {
		t.Helper()
		got, ok := quote(securityID, currency, at)
		if !ok {
			t.Errorf("quote at %s in %s: no price, want %s", at.Format("2006-01-02"), currency, price)
			return
		}
		if got.String() != price {
			t.Errorf("quote at %s in %s = %s, want %s", at.Format("2006-01-02"), currency, got, price)
		}
	}
	if _, ok := quote(securityID, "EUR", time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)); ok {
		t.Error("a price before the first quote")
	}
	want(day(1, 15), "USD", "100.00000000")
	want(day(1, 15), "EUR", "100.00000000") // 100 / 1.0
	want(day(2, 20), "EUR", "100.00000000") // 110 / 1.1
	want(day(3, 5), "EUR", "109.09090909")  // 120 / 1.1
	want(day(1, 1), "EUR", "100.00000000")  // a quote exactly at the time counts
	if _, ok := quote("no-such-security", "EUR", day(3, 5)); ok {
		t.Error("a price for an unlisted security")
	}

	// A later quote stored now belongs to the next request.
	later, _ := persistence.NewDecimal("130")
	if err := db.CreateQuote(ctx, persistence.CreateQuoteParams{ListingID: listingID, Time: day(4, 1), Price: later}); err != nil {
		t.Fatal(err)
	}
	want(day(4, 5), "USD", "120.00000000")
	fresh := latestQuote(ctx, db)
	if got, _ := fresh(securityID, "USD", day(4, 5)); got.String() != "130.00000000" {
		t.Errorf("fresh quote function = %s, want 130.00000000", got)
	}
}
