package persistence

import (
	"context"
	"testing"
	"time"
)

// TestCreateQuotes writes more than a chunk and replaces an existing
// quote, like CreateQuote would one by one.
func TestCreateQuotes(t *testing.T) {
	db, err := OpenDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.CreateSecurity(ctx, CreateSecurityParams{ID: "sec", DisplayName: "Test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateListing(ctx, CreateListingParams{ID: "l1", SecurityID: "sec", Ticker: "TST", Currency: "EUR"}); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
	old, _ := NewDecimal("1")
	if err := db.CreateQuote(ctx, CreateQuoteParams{ListingID: "l1", Time: base, Price: old}); err != nil {
		t.Fatal(err)
	}
	price, _ := NewDecimal("2.5")
	var quotes []CreateQuoteParams
	for i := 0; i < 1203; i++ {
		quotes = append(quotes, CreateQuoteParams{ListingID: "l1", Time: base.AddDate(0, 0, i), Price: price})
	}
	if err := db.CreateQuotes(ctx, quotes); err != nil {
		t.Fatalf("CreateQuotes() error = %v", err)
	}
	stored, err := db.ListQuotes(ctx, ListQuotesParams{ListingID: "l1", Time: time.Time{}, Time_2: base.AddDate(10, 0, 0)})
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 1203 {
		t.Fatalf("stored = %d, want 1203", len(stored))
	}
	if stored[0].Price.StringPrec(1) != "2.5" {
		t.Errorf("the existing quote was not replaced: %s", stored[0].Price.StringPrec(1))
	}
}
