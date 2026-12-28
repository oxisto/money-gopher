// Package api wires up the GraphQL API of moneyd. The schema in
// api/schema.graphql is the source of truth; resolver structs in this package
// are verified against it when the schema is parsed at startup.
package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"sync"
	"time"

	"github.com/graph-gophers/graphql-go"
	"github.com/graph-gophers/graphql-go/relay"

	"github.com/oxisto/money-gopher/api"
	"github.com/oxisto/money-gopher/internal/auth"
	"github.com/oxisto/money-gopher/internal/persistence"
	"github.com/oxisto/money-gopher/internal/quotes"
)

// Version is the moneyd version reported by the API. Overridden at build time
// via -ldflags "-X github.com/oxisto/money-gopher/internal/api.Version=...".
var Version = "dev"

// RootResolver is the root GraphQL resolver; all queries and mutations hang
// off it.
type RootResolver struct {
	db     *persistence.DB
	quotes *quotes.Updater
	// divvyDiaryURL is DivvyDiary's API, overridable for tests.
	divvyDiaryURL string
	// ddCache remembers DivvyDiary accounts' portfolios briefly, by key.
	ddMu    sync.Mutex
	ddCache map[string]cachedPortfolios
}

// Option adjusts the schema's resolvers.
type Option func(*RootResolver)

// WithDivvyDiaryURL points the DivvyDiary integration at another server,
// a fake in tests.
func WithDivvyDiaryURL(url string) Option {
	return func(r *RootResolver) { r.divvyDiaryURL = url }
}

// Version resolves Query.version.
func (r *RootResolver) Version() string {
	return Version
}

// NewSchema parses the embedded schema and binds it to the root resolver. It
// panics if the resolvers do not match the schema, which is exercised by
// tests, so a mismatch cannot reach a release.
func NewSchema(db *persistence.DB, updater *quotes.Updater, opts ...Option) *graphql.Schema {
	root := &RootResolver{db: db, quotes: updater}
	for _, opt := range opts {
		opt(root)
	}
	return graphql.MustParseSchema(
		api.Schema,
		root,
		graphql.UseFieldResolvers(),
	)
}

// NewReadOnlySchema is NewSchema with the query root only: the engine
// itself refuses every mutation, which is how a READ token is served.
func NewReadOnlySchema(db *persistence.DB, updater *quotes.Updater, opts ...Option) *graphql.Schema {
	root := &RootResolver{db: db, quotes: updater}
	for _, opt := range opts {
		opt(root)
	}
	return graphql.MustParseSchema(
		"schema { query: Query }\n"+api.Schema,
		root,
		graphql.UseFieldResolvers(),
	)
}

// NewHandler returns the HTTP handler serving the GraphQL API: from schema,
// or from readOnly for a request that may only read. Without readOnly such
// a request is refused.
func NewHandler(schema, readOnly *graphql.Schema) http.Handler {
	full := &relay.Handler{Schema: schema}
	var limited http.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "this token may only read", http.StatusForbidden)
	})
	if readOnly != nil {
		limited = &relay.Handler{Schema: readOnly}
	}
	return withTiming(withGzip(withRequestLoaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth.ReadOnly(r.Context()) {
			limited.ServeHTTP(w, r)
			return
		}
		full.ServeHTTP(w, r)
	}))))
}

// operationName finds a request's operation name: the one it states, else
// the name in its query text, else "anonymous".
var operationNamePattern = regexp.MustCompile(`^\s*(?:query|mutation|subscription)\s+([_A-Za-z][_0-9A-Za-z]*)`)

func operationName(body []byte) string {
	var req struct {
		Query         string `json:"query"`
		OperationName string `json:"operationName"`
	}
	if json.Unmarshal(body, &req) != nil {
		return "unparsable"
	}
	if req.OperationName != "" {
		return req.OperationName
	}
	if m := operationNamePattern.FindStringSubmatch(req.Query); m != nil {
		return m[1]
	}
	return "anonymous"
}

// countingWriter counts the bytes of a response.
type countingWriter struct {
	http.ResponseWriter
	n int
}

func (w *countingWriter) Write(b []byte) (int, error) {
	n, err := w.ResponseWriter.Write(b)
	w.n += n
	return n, err
}

// withTiming logs every GraphQL request with its operation name, duration
// and response size: on lightsql every statement has a fixed cost, so which
// page is slow on which machine is only visible from the server.
func withTiming(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
		if err != nil {
			http.Error(w, "could not read request", http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		start := time.Now()
		cw := &countingWriter{ResponseWriter: w}
		next.ServeHTTP(cw, r)
		slog.Info("graphql",
			"op", operationName(body),
			"ms", time.Since(start).Milliseconds(),
			"bytes", cw.n)
	})
}
