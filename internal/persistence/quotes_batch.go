package persistence

import (
	"context"
	"strings"
)

// CreateQuotes stores many quotes of a listing in one statement per
// chunk, replacing the quote at an equal time like CreateQuote does.
// lightsql charges every statement a cost that grows with the table, a
// multi-row INSERT the same as a single one, so a history of a few
// thousand rows is written in a handful of statements rather than one
// per row.
func (q *Queries) CreateQuotes(ctx context.Context, quotes []CreateQuoteParams) error {
	const chunk = 500
	for start := 0; start < len(quotes); start += chunk {
		end := min(start+chunk, len(quotes))
		var sb strings.Builder
		sb.WriteString("INSERT INTO quotes (listing_id, time, price) VALUES ")
		args := make([]any, 0, 3*(end-start))
		for i, p := range quotes[start:end] {
			if i > 0 {
				sb.WriteString(", ")
			}
			sb.WriteString("(?, ?, ?)")
			args = append(args, p.ListingID, p.Time, p.Price)
		}
		sb.WriteString(" ON CONFLICT (listing_id, time) DO UPDATE SET price = excluded.price")
		if _, err := q.db.ExecContext(ctx, sb.String(), args...); err != nil {
			return err
		}
	}
	return nil
}
