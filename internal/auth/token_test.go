package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/oxisto/money-gopher/internal/persistence"
)

func TestTokenMiddleware(t *testing.T) {
	db, err := persistence.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	user, person, err := EnsureDevUser(ctx, db)
	if err != nil {
		t.Fatalf("EnsureDevUser: %v", err)
	}
	mk := func(scope string, expires time.Duration) string {
		token, hash, err := NewToken()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(token, TokenPrefix) || HashToken(token) != hash {
			t.Fatalf("NewToken = %q, %q", token, hash)
		}
		now := time.Now().UTC()
		if _, err := db.CreateAPIToken(ctx, persistence.CreateAPITokenParams{
			ID: uuid.NewString(), UserID: user.ID, Name: scope, TokenHash: hash, Scope: scope,
			CreatedAt: now, ExpiresAt: now.Add(expires),
		}); err != nil {
			t.Fatal(err)
		}
		return token
	}
	read := mk(ScopeRead, time.Hour)
	write := mk(ScopeWrite, time.Hour)
	expired := mk(ScopeWrite, -time.Hour)

	var seen struct {
		person   string
		readOnly bool
		token    bool
	}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, _ := PersonFromContext(r.Context())
		seen.person = p.ID
		seen.readOnly = ReadOnly(r.Context())
		seen.token = APITokenFromContext(r.Context()) != nil
	})
	session := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "session", http.StatusTeapot)
	})
	h := TokenMiddleware(db, next, session)
	do := func(method, path, auth, person string) int {
		req := httptest.NewRequest(method, path, nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		if person != "" {
			req.Header.Set(PersonHeader, person)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	tests := []struct {
		name               string
		method, path, auth string
		person             string
		want               int
		readOnly, viaToken bool
	}{
		{"no token goes to the session", "POST", "/graphql", "", "", http.StatusTeapot, false, false},
		{"read token on graphql", "POST", "/graphql", "Bearer " + read, "", 200, true, true},
		{"read token downloads", "GET", "/documents/x", "Bearer " + read, "", 200, true, true},
		{"read token cannot upload", "POST", "/upload", "Bearer " + read, "", http.StatusForbidden, false, false},
		{"write token uploads", "POST", "/upload", "Bearer " + write, "", 200, false, true},
		{"own person by header", "POST", "/graphql", "Bearer " + write, person.ID, 200, false, true},
		{"foreign person", "POST", "/graphql", "Bearer " + write, "nobody", http.StatusForbidden, false, false},
		{"expired token", "POST", "/graphql", "Bearer " + expired, "", http.StatusUnauthorized, false, false},
		{"unknown token", "POST", "/graphql", "Bearer mg_nothing", "", http.StatusUnauthorized, false, false},
		{"not ours", "POST", "/graphql", "Bearer eyJhbGciOi", "", http.StatusUnauthorized, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seen.person, seen.readOnly, seen.token = "", false, false
			if got := do(tt.method, tt.path, tt.auth, tt.person); got != tt.want {
				t.Fatalf("status = %d, want %d", got, tt.want)
			}
			if tt.want != 200 {
				return
			}
			if seen.person != person.ID || seen.readOnly != tt.readOnly || seen.token != tt.viaToken {
				t.Errorf("context = %+v, want person %s, read-only %v", seen, person.ID, tt.readOnly)
			}
		})
	}
}
