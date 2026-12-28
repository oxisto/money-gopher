package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/oxisto/money-gopher/internal/auth"
	"github.com/oxisto/money-gopher/internal/persistence"
	"github.com/oxisto/money-gopher/internal/quotes"
)

// TestAPITokens serves requests through the token middleware the way
// moneyd mounts it: a READ token reads and cannot write, a WRITE token
// writes but cannot make tokens, a revoked one is turned away.
func TestAPITokens(t *testing.T) {
	db, err := persistence.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	user, person, err := auth.EnsureDevUser(context.Background(), db)
	if err != nil {
		t.Fatalf("EnsureDevUser: %v", err)
	}
	ctx := auth.WithPerson(auth.WithUser(context.Background(), user), person)
	updater := &quotes.Updater{DB: db, Registry: quotes.NewRegistry()}
	schema := NewSchema(db, updater)

	create := func(scope string) (token, id string) {
		data, _ := json.Marshal(exec(t, schema, ctx, `mutation ($scope: APITokenScope!) { createAPIToken(name: "script", scope: $scope, expiresInDays: 30) { token apiToken { id scope } } }`, map[string]any{"scope": scope}))
		var out struct {
			CreateAPIToken struct {
				Token    string
				APIToken struct{ ID, Scope string }
			}
		}
		if err := json.Unmarshal(data, &out); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(out.CreateAPIToken.Token, auth.TokenPrefix) || out.CreateAPIToken.APIToken.Scope != scope {
			t.Fatalf("createAPIToken = %+v", out)
		}
		return out.CreateAPIToken.Token, out.CreateAPIToken.APIToken.ID
	}
	read, readID := create(auth.ScopeRead)
	write, _ := create(auth.ScopeWrite)

	var sessionHit bool
	session := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sessionHit = true
		http.Error(w, "not authenticated", http.StatusUnauthorized)
	})
	mux := http.NewServeMux()
	mux.Handle("/graphql", NewHandler(schema, NewReadOnlySchema(db, updater)))
	mux.Handle("/upload", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	h := auth.TokenMiddleware(db, mux, session)

	do := func(method, path, token, query string, header ...string) (int, string) {
		body, _ := json.Marshal(map[string]string{"query": query})
		req := httptest.NewRequest(method, path, strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	const mutation = `mutation { createCashAccount(input: { displayName: "Giro", currency: "EUR" }) { id } }`

	if code, body := do("POST", "/graphql", read, `{ me { activePerson { id } } }`); code != 200 || !strings.Contains(body, person.ID) {
		t.Errorf("read query = %d %s", code, body)
	}
	if _, body := do("POST", "/graphql", read, mutation); !strings.Contains(body, "no mutations") {
		t.Errorf("read token ran a mutation: %s", body)
	}
	if code, _ := do("POST", "/upload", read, ""); code != http.StatusForbidden {
		t.Errorf("read token upload = %d, want 403", code)
	}
	if code, body := do("POST", "/graphql", write, mutation); code != 200 || strings.Contains(body, "errors") {
		t.Errorf("write mutation = %d %s", code, body)
	}
	if _, body := do("POST", "/graphql", write, `mutation { createAPIToken(name: "more", scope: WRITE) { token } }`); !strings.Contains(body, "cannot make tokens") {
		t.Errorf("a token made a token: %s", body)
	}
	if code, _ := do("POST", "/graphql", read, `{ version }`, auth.PersonHeader, "someone-else"); code != http.StatusForbidden {
		t.Errorf("foreign person = %d, want 403", code)
	}
	if code, body := do("POST", "/graphql", read, `{ me { activePerson { id } } }`, auth.PersonHeader, person.ID); code != 200 || !strings.Contains(body, person.ID) {
		t.Errorf("own person = %d %s", code, body)
	}
	if code, _ := do("POST", "/graphql", "mg_wrong", `{ version }`); code != http.StatusUnauthorized {
		t.Errorf("unknown token = %d, want 401", code)
	}
	if do("POST", "/graphql", "", `{ version }`); !sessionHit {
		t.Error("a request without a token did not reach the session")
	}

	data, _ := json.Marshal(exec(t, schema, ctx, `{ apiTokens { id lastUsedAt } }`, nil))
	if !strings.Contains(string(data), readID) || strings.Contains(string(data), `"lastUsedAt":null`) {
		t.Errorf("apiTokens = %s, want both with a last use", data)
	}
	exec(t, schema, ctx, `mutation ($id: ID!) { revokeAPIToken(id: $id) }`, map[string]any{"id": readID})
	if code, _ := do("POST", "/graphql", read, `{ version }`); code != http.StatusUnauthorized {
		t.Errorf("revoked token = %d, want 401", code)
	}
}
