package api

import (
	"context"
	"database/sql"
	"net/http"
	"sync"
	"time"

	"github.com/oxisto/money-gopher/internal/finance"
	"github.com/oxisto/money-gopher/internal/persistence"
)

// A list of transactions resolves the same cash account, portfolio,
// schedule and document links row after row. Loaders memoise those
// lookups for the duration of one request, and load the document links
// of a whole account in one query the first time any of its
// transactions asks. Without loaders in the context — tests calling the
// schema directly — the resolvers query as before.
type loaders struct {
	mu         sync.Mutex
	accounts   map[string]*persistence.CashAccount
	people     map[string]*persistence.Person
	portfolios map[string]*persistence.Portfolio
	securities map[string]*persistence.Security
	schedules  map[string]*persistence.Schedule
	// docs by cash account: transaction ID → its documents, oldest link first.
	docs map[string]map[string][]*persistence.Document
	// docTxs by document: the transactions it describes, loaded for a
	// whole person at once (docTxsLoaded by person) the first time any
	// document asks.
	docTxs       map[string][]*persistence.Transaction
	docTxsLoaded map[string]bool
	// accountTxs by cash account: every transaction on it, oldest first.
	accountTxs map[string][]*persistence.Transaction
	// saleGains by person: every sale's realized gain by transaction ID,
	// replayed once for all of a person's bookings.
	saleGains map[string]map[string]int64
}

type loadersKey struct{}

func withLoaders(ctx context.Context) context.Context {
	return context.WithValue(ctx, loadersKey{}, &loaders{
		accounts:     map[string]*persistence.CashAccount{},
		people:       map[string]*persistence.Person{},
		portfolios:   map[string]*persistence.Portfolio{},
		securities:   map[string]*persistence.Security{},
		schedules:    map[string]*persistence.Schedule{},
		docs:         map[string]map[string][]*persistence.Document{},
		docTxs:       map[string][]*persistence.Transaction{},
		docTxsLoaded: map[string]bool{},
		accountTxs:   map[string][]*persistence.Transaction{},
		saleGains:    map[string]map[string]int64{},
	})
}

// documentTransactions is what a document describes: imported from it or
// confirmed by it. The first document of a person to ask loads them for
// all of the person's documents in one query; an import list of hundreds
// of documents asked one query each before.
func documentTransactions(ctx context.Context, db *persistence.DB, personID, documentID string) ([]*persistence.Transaction, error) {
	l := loadersFrom(ctx)
	if l == nil {
		return db.ListTransactionsByDocument(ctx, documentID)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.docTxsLoaded[personID] {
		rows, err := db.ListTransactionsByDocumentsOfPerson(ctx, personID)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			tx := row.Transaction
			l.docTxs[row.DocumentID] = append(l.docTxs[row.DocumentID], &tx)
		}
		l.docTxsLoaded[personID] = true
	}
	return l.docTxs[documentID], nil
}

// cashAccountTransactions is every transaction on the account, oldest
// first, loaded once per request: a staged row's search for a double
// asks for the same account row after row.
func cashAccountTransactions(ctx context.Context, db *persistence.DB, accountID string) ([]*persistence.Transaction, error) {
	return memo(ctx, func(l *loaders) map[string][]*persistence.Transaction { return l.accountTxs }, accountID, func() ([]*persistence.Transaction, error) {
		return db.ListTransactionsByCashAccount(ctx, sql.NullString{String: accountID, Valid: true})
	})
}

func loadersFrom(ctx context.Context) *loaders {
	l, _ := ctx.Value(loadersKey{}).(*loaders)
	return l
}

// withRequestLoaders gives every request its own loaders.
func withRequestLoaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(withLoaders(r.Context())))
	})
}

// memo runs load once per key for the request, when loaders are present.
func memo[T any](ctx context.Context, cache func(*loaders) map[string]T, key string, load func() (T, error)) (T, error) {
	l := loadersFrom(ctx)
	if l == nil {
		return load()
	}
	l.mu.Lock()
	m := cache(l)
	if v, ok := m[key]; ok {
		l.mu.Unlock()
		return v, nil
	}
	l.mu.Unlock()
	v, err := load()
	if err != nil {
		return v, err
	}
	l.mu.Lock()
	m[key] = v
	l.mu.Unlock()
	return v, nil
}

func cashAccountByID(ctx context.Context, db *persistence.DB, id, personID string) (*persistence.CashAccount, error) {
	return memo(ctx, func(l *loaders) map[string]*persistence.CashAccount { return l.accounts }, id+"|"+personID, func() (*persistence.CashAccount, error) {
		return db.GetCashAccount(ctx, persistence.GetCashAccountParams{ID: id, PersonID: personID})
	})
}

func personByID(ctx context.Context, db *persistence.DB, id string) (*persistence.Person, error) {
	return memo(ctx, func(l *loaders) map[string]*persistence.Person { return l.people }, id, func() (*persistence.Person, error) {
		return db.GetPerson(ctx, id)
	})
}

func portfolioByID(ctx context.Context, db *persistence.DB, id, personID string) (*persistence.Portfolio, error) {
	return memo(ctx, func(l *loaders) map[string]*persistence.Portfolio { return l.portfolios }, id+"|"+personID, func() (*persistence.Portfolio, error) {
		return db.GetPortfolio(ctx, persistence.GetPortfolioParams{ID: id, PersonID: personID})
	})
}

func securityByID(ctx context.Context, db *persistence.DB, id string) (*persistence.Security, error) {
	return memo(ctx, func(l *loaders) map[string]*persistence.Security { return l.securities }, id, func() (*persistence.Security, error) {
		return db.GetSecurity(ctx, id)
	})
}

func scheduleByID(ctx context.Context, db *persistence.DB, id, personID string) (*persistence.Schedule, error) {
	return memo(ctx, func(l *loaders) map[string]*persistence.Schedule { return l.schedules }, id+"|"+personID, func() (*persistence.Schedule, error) {
		return db.GetSchedule(ctx, persistence.GetScheduleParams{ID: id, PersonID: personID})
	})
}

// lightDocument is a document row without its file and extracted text.
func lightDocument(id, filename, contentType, state string, detectedBank, errText, iban sql.NullString, txDate sql.NullTime, createdAt time.Time, personID string, hash sql.NullString) *persistence.Document {
	return &persistence.Document{
		ID: id, Filename: filename, ContentType: contentType, State: state,
		DetectedBank: detectedBank, Error: errText, SettlementIban: iban,
		TransactionDate: txDate, CreatedAt: createdAt, PersonID: personID, ContentHash: hash,
	}
}

// transactionDocuments is the documents describing tx. With loaders, the
// first transaction of an account loads the links of the whole account.
func transactionDocuments(ctx context.Context, db *persistence.DB, tx *persistence.Transaction) ([]*persistence.Document, error) {
	l := loadersFrom(ctx)
	if l == nil || !tx.CashAccountID.Valid {
		rows, err := db.ListTransactionDocuments(ctx, tx.ID)
		if err != nil {
			return nil, err
		}
		out := make([]*persistence.Document, 0, len(rows))
		for _, r := range rows {
			out = append(out, lightDocument(r.ID, r.Filename, r.ContentType, r.State, r.DetectedBank, r.Error, r.SettlementIban, r.TransactionDate, r.CreatedAt, r.PersonID, r.ContentHash))
		}
		return out, nil
	}
	// The rows of a list resolve in parallel: the lock is held across the
	// load, or every row that asks before the first load lands runs the
	// same query again.
	account := tx.CashAccountID.String
	l.mu.Lock()
	defer l.mu.Unlock()
	byTx, ok := l.docs[account]
	if !ok {
		rows, err := db.ListTransactionDocumentsByCashAccount(ctx, tx.CashAccountID)
		if err != nil {
			return nil, err
		}
		byTx = map[string][]*persistence.Document{}
		for _, r := range rows {
			byTx[r.TransactionID] = append(byTx[r.TransactionID], lightDocument(r.ID, r.Filename, r.ContentType, r.State, r.DetectedBank, r.Error, r.SettlementIban, r.TransactionDate, r.CreatedAt, r.PersonID, r.ContentHash))
		}
		l.docs[account] = byTx
	}
	return byTx[tx.ID], nil
}

// saleGain is the realized gain of the sale transactionID. A list of
// bookings asks it for every sale; the first to ask replays all of the
// person's bookings once and keeps every sale's gain for the others.
func saleGain(ctx context.Context, db *persistence.DB, personID, transactionID string) (int64, bool, error) {
	l := loadersFrom(ctx)
	if l == nil {
		txs, err := allPersonTransactions(ctx, db, personID)
		if err != nil {
			return 0, false, err
		}
		amount, ok := finance.RealizedGainOf(txs, transactionID)
		return amount, ok, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	gains, ok := l.saleGains[personID]
	if !ok {
		txs, err := allPersonTransactions(ctx, db, personID)
		if err != nil {
			return 0, false, err
		}
		gains = map[string]int64{}
		for _, g := range finance.RealizedGains(txs, time.Time{}, time.Unix(1<<62, 0)) {
			if g.Type == "SELL" {
				gains[g.TransactionID] = g.Amount
			}
		}
		l.saleGains[personID] = gains
	}
	amount, ok := gains[transactionID]
	return amount, ok, nil
}
