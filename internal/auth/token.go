package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/oxisto/money-gopher/internal/persistence"
)

// TokenPrefix starts every personal access token, so that one is easy to
// recognise in a config file or a secret scanner.
const TokenPrefix = "mg_"

// Token scopes: a READ token reaches the API's queries and downloads only.
const (
	ScopeRead  = "READ"
	ScopeWrite = "WRITE"
)

// PersonHeader picks the person a token request acts for, among those the
// token's login may see; a session keeps that choice instead.
const PersonHeader = "X-Person-ID"

// touchInterval is how stale a token's last use may get before a request
// writes it again: every statement costs, and the hour is all it shows.
const touchInterval = time.Hour

type tokenKey struct{}

// NewToken returns a fresh token and the hash that is stored for it.
func NewToken() (token, hash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	token = TokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	return token, HashToken(token), nil
}

// HashToken is what a token is looked up and stored by.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// APITokenFromContext returns the token a request authenticated with, or
// nil for a request on a session.
func APITokenFromContext(ctx context.Context) *persistence.ApiToken {
	t, _ := ctx.Value(tokenKey{}).(*persistence.ApiToken)
	return t
}

// ReadOnly reports whether the request may only read.
func ReadOnly(ctx context.Context) bool {
	t := APITokenFromContext(ctx)
	return t != nil && t.Scope != ScopeWrite
}

// TokenMiddleware serves a request carrying "Authorization: Bearer mg_…"
// as the token's login, and hands every other request to session. A token
// request never touches a session or sets a cookie.
func TokenMiddleware(db *persistence.DB, next, session http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			session.ServeHTTP(w, r)
			return
		}
		raw = strings.TrimSpace(raw)
		if !strings.HasPrefix(raw, TokenPrefix) {
			http.Error(w, "not a Money Gopher token", http.StatusUnauthorized)
			return
		}
		token, err := db.GetAPITokenByHash(r.Context(), HashToken(raw))
		if err != nil {
			http.Error(w, "token invalid or expired", http.StatusUnauthorized)
			return
		}
		if token.Scope != ScopeWrite && r.Method != http.MethodGet && r.Method != http.MethodHead && r.URL.Path != "/graphql" {
			// The GraphQL handler serves a read token from a schema
			// without mutations; everything else that is not a GET writes.
			http.Error(w, "this token may only read", http.StatusForbidden)
			return
		}
		user, err := db.GetUser(r.Context(), token.UserID)
		if err != nil {
			http.Error(w, "user not found", http.StatusUnauthorized)
			return
		}
		persons, err := db.ListPersonsForUser(r.Context(), user.ID)
		if err != nil || len(persons) == 0 {
			http.Error(w, "no accessible person found", http.StatusUnauthorized)
			return
		}
		person := persons[0]
		if want := strings.TrimSpace(r.Header.Get(PersonHeader)); want != "" {
			person = nil
			for _, p := range persons {
				if p.ID == want {
					person = p
				}
			}
			if person == nil {
				http.Error(w, "this login has no access to person "+want, http.StatusForbidden)
				return
			}
		}

		now := time.Now().UTC()
		if !token.LastUsedAt.Valid || now.Sub(token.LastUsedAt.Time) > touchInterval {
			_ = db.TouchAPIToken(r.Context(), persistence.TouchAPITokenParams{
				LastUsedAt: sql.NullTime{Time: now, Valid: true},
				ID:         token.ID,
			})
		}

		ctx := WithUser(r.Context(), user)
		ctx = WithPerson(ctx, person)
		ctx = context.WithValue(ctx, tokenKey{}, token)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
