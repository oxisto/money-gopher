package api

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/graph-gophers/graphql-go"

	"github.com/oxisto/money-gopher/internal/auth"
	"github.com/oxisto/money-gopher/internal/persistence"
	"github.com/oxisto/money-gopher/internal/quotes"
)

// The benchmarks run the queries of the heaviest pages against a
// generated household: a settlement account with about 1,400 bookings,
// two depots trading ten securities monthly over three years, and a
// year of daily quotes for each. They compare machines and changes with
// the same work; `go test -c` builds them into one binary to copy over.

type benchFixture struct {
	schema    *graphql.Schema
	ctx       context.Context
	account   string
	portfolio string
}

var (
	benchOnce sync.Once
	bench     benchFixture
	benchErr  error
)

func benchExec(tb testing.TB, f benchFixture, query string, vars map[string]any) map[string]any {
	tb.Helper()
	// Each query gets fresh per-request loaders, as the HTTP handler
	// gives every request.
	resp := f.schema.Exec(withLoaders(f.ctx), query, "", vars)
	if len(resp.Errors) > 0 {
		tb.Fatalf("query errors: %v", resp.Errors)
	}
	var data map[string]any
	if err := json.Unmarshal(resp.Data, &data); err != nil {
		tb.Fatal(err)
	}
	return data
}

func benchSetup(tb testing.TB) benchFixture {
	tb.Helper()
	benchOnce.Do(func() { bench, benchErr = buildBenchFixture() })
	if benchErr != nil {
		tb.Fatal(benchErr)
	}
	return bench
}

func buildBenchFixture() (benchFixture, error) {
	db, err := persistence.OpenDB(":memory:")
	if err != nil {
		return benchFixture{}, err
	}
	user, person, err := auth.EnsureDevUser(context.Background(), db)
	if err != nil {
		return benchFixture{}, err
	}
	f := benchFixture{
		schema: NewSchema(db, &quotes.Updater{DB: db, Registry: quotes.NewRegistry()}),
		ctx:    auth.WithPerson(auth.WithUser(context.Background(), user), person),
	}
	run := func(query string, vars map[string]any) (map[string]any, error) {
		resp := f.schema.Exec(f.ctx, query, "", vars)
		if len(resp.Errors) > 0 {
			return nil, fmt.Errorf("%v", resp.Errors)
		}
		var data map[string]any
		return data, json.Unmarshal(resp.Data, &data)
	}
	id := func(d map[string]any, field string) string { return d[field].(map[string]any)["id"].(string) }

	d, err := run(`mutation { createCashAccount(input: { displayName: "Giro", currency: "EUR" }) { id } }`, nil)
	if err != nil {
		return f, err
	}
	f.account = id(d, "createCashAccount")
	var depots []string
	for _, name := range []string{"Depot A", "Depot B"} {
		d, err := run(`mutation ($a: ID!, $n: String!) { createPortfolio(input: { displayName: $n, cashAccountID: $a }) { id } }`, map[string]any{"a": f.account, "n": name})
		if err != nil {
			return f, err
		}
		depots = append(depots, id(d, "createPortfolio"))
	}
	f.portfolio = depots[0]

	book := func(input string, vars map[string]any) error {
		vars["a"] = f.account
		_, err := run(`mutation ($a: ID!, $p: ID, $s: ID, $t: Time!) { createTransaction(input: { cashAccountID: $a, portfolioID: $p, assetID: $s, time: $t, currency: "EUR", `+input+` }) { id } }`, vars)
		return err
	}
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := book(`type: DEPOSIT_CASH, cashDelta: 100000000`, map[string]any{"t": start}); err != nil {
		return f, err
	}

	// Ten securities, a listing each with daily quotes from the start: a
	// gentle random walk, the same on every run.
	end := time.Now().UTC()
	for i := range 10 {
		d, err := run(`mutation ($n: String!, $t: String!) { createAsset(input: { displayName: $n, kind: STOCK, listings: [{ ticker: $t, currency: "EUR" }] }) { id listings { id } } }`,
			map[string]any{"n": fmt.Sprintf("Security %d", i), "t": fmt.Sprintf("SEC%d", i)})
		if err != nil {
			return f, err
		}
		asset := d["createAsset"].(map[string]any)
		listing := asset["listings"].([]any)[0].(map[string]any)["id"].(string)
		var qs []persistence.CreateQuoteParams
		price := 50.0 + float64(i)*10
		for day, t := 0, start; t.Before(end); day, t = day+1, t.AddDate(0, 0, 1) {
			price *= 1 + 0.01*math.Sin(float64(day*(i+3))/7)
			qs = append(qs, persistence.CreateQuoteParams{ListingID: listing, Time: t, Price: persistence.DecimalFromFloat(math.Round(price*100) / 100)})
		}
		if err := db.CreateQuotes(context.Background(), qs); err != nil {
			return f, err
		}

		// Monthly purchases, a sale every quarter, a dividend every quarter.
		for m, t := 0, start.AddDate(0, 0, i); t.Before(end); m, t = m+1, t.AddDate(0, 1, 0) {
			vars := map[string]any{"p": depots[m%2], "s": asset["id"], "t": t}
			if err := book(`type: BUY, units: 10, price: "50.00", fees: 150`, vars); err != nil {
				return f, err
			}
			if m%3 == 2 {
				vars["t"] = t.AddDate(0, 0, 10)
				if err := book(`type: SELL, units: 12, price: "55.00", fees: 150, taxes: 200`, vars); err != nil {
					return f, err
				}
				vars["t"] = t.AddDate(0, 0, 15)
				if err := book(`type: DIVIDEND, cashDelta: 1200, taxes: 300`, vars); err != nil {
					return f, err
				}
			}
		}
	}

	// The account's own life: salary, rent, card payments.
	for day, t := 0, start; t.Before(end); day, t = day+1, t.AddDate(0, 0, 1) {
		var err error
		switch {
		case t.Day() == 1:
			err = book(`type: DEPOSIT_CASH, cashDelta: 400000, note: "Salary"`, map[string]any{"t": t})
		case t.Day() == 3:
			err = book(`type: WITHDRAW_CASH, cashDelta: -120000, note: "Rent"`, map[string]any{"t": t})
		case day%2 == 0:
			err = book(`type: WITHDRAW_CASH, cashDelta: -4500, note: "Card"`, map[string]any{"t": t})
		}
		if err != nil {
			return f, err
		}
	}
	return f, nil
}

const benchActivityFields = `id type time units price { amount } fees { amount } taxes { amount } cashDelta { amount }
	gain { amount } asset { id displayName } portfolio { id displayName } cashAccount { id displayName }
	documents { id } counterpart { id } schedule { id } note`

func BenchmarkCashAccountPage(b *testing.B) {
	f := benchSetup(b)
	q := `query ($id: ID!) { cashAccount(id: $id) { balance { amount } transactions { ` + benchActivityFields + ` }
		suggestedSchedules { name } } }`
	n := len(benchExec(b, f, q, map[string]any{"id": f.account})["cashAccount"].(map[string]any)["transactions"].([]any))
	b.ReportMetric(float64(n), "bookings")
	for b.Loop() {
		benchExec(b, f, q, map[string]any{"id": f.account})
	}
}

func BenchmarkPortfolioPage(b *testing.B) {
	f := benchSetup(b)
	q := `query ($id: ID!) { portfolio(id: $id) { snapshot {
		totalMarketValue { amount } positions { units marketValue { amount } }
		ytd: returns(period: YEAR_TO_DATE) { total { amount } timeWeightedReturn }
		oneYear: returns(period: ONE_YEAR) { total { amount } timeWeightedReturn }
		allTime: returns(period: ALL_TIME) { total { amount } timeWeightedReturn }
		returnsByYear { total { amount } timeWeightedReturn } }
		transactions { ` + benchActivityFields + ` } } }`
	for b.Loop() {
		benchExec(b, f, q, map[string]any{"id": f.portfolio})
	}
}

func BenchmarkPortfolioHistory(b *testing.B) {
	f := benchSetup(b)
	q := `query ($id: ID!) { portfolio(id: $id) { history(period: ALL_TIME) { marketValue { amount } } } }`
	for b.Loop() {
		benchExec(b, f, q, map[string]any{"id": f.portfolio})
	}
}

func BenchmarkNetWorthHistory(b *testing.B) {
	f := benchSetup(b)
	q := `{ netWorthHistory(period: ALL_TIME, points: 90) { netWorth { amount } } }`
	for b.Loop() {
		benchExec(b, f, q, nil)
	}
}
