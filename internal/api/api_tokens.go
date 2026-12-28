package api

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/graph-gophers/graphql-go"

	"github.com/oxisto/money-gopher/internal/auth"
	"github.com/oxisto/money-gopher/internal/persistence"
)

// APITokenResolver resolves APIToken.
type APITokenResolver struct {
	token *persistence.ApiToken
}

func (r *APITokenResolver) ID() graphql.ID { return graphql.ID(r.token.ID) }
func (r *APITokenResolver) Name() string   { return r.token.Name }
func (r *APITokenResolver) Scope() string  { return r.token.Scope }
func (r *APITokenResolver) CreatedAt() graphql.Time {
	return graphql.Time{Time: r.token.CreatedAt}
}
func (r *APITokenResolver) ExpiresAt() graphql.Time {
	return graphql.Time{Time: r.token.ExpiresAt}
}
func (r *APITokenResolver) LastUsedAt() *graphql.Time {
	if !r.token.LastUsedAt.Valid {
		return nil
	}
	return &graphql.Time{Time: r.token.LastUsedAt.Time}
}

// CreatedAPITokenResolver resolves CreatedAPIToken.
type CreatedAPITokenResolver struct {
	token    string
	apiToken *APITokenResolver
}

func (r *CreatedAPITokenResolver) Token() string               { return r.token }
func (r *CreatedAPITokenResolver) APIToken() *APITokenResolver { return r.apiToken }

// APITokens resolves Query.apiTokens.
func (r *RootResolver) APITokens(ctx context.Context) ([]*APITokenResolver, error) {
	user, err := auth.UserFromContext(ctx)
	if err != nil {
		return nil, err
	}
	tokens, err := r.db.ListAPITokens(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	out := make([]*APITokenResolver, len(tokens))
	for i, t := range tokens {
		out[i] = &APITokenResolver{token: t}
	}
	return out, nil
}

// CreateAPIToken resolves Mutation.createAPIToken.
func (r *RootResolver) CreateAPIToken(ctx context.Context, args struct {
	Name          string
	Scope         string
	ExpiresInDays int32
}) (*CreatedAPITokenResolver, error) {
	user, err := auth.UserFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if auth.APITokenFromContext(ctx) != nil {
		return nil, errors.New("a token cannot make tokens; sign in to make one")
	}
	name := strings.TrimSpace(args.Name)
	if name == "" {
		return nil, errors.New("give the token a name, to tell it apart when revoking it")
	}
	if args.ExpiresInDays < 1 || args.ExpiresInDays > 366 {
		return nil, errors.New("a token lasts between 1 and 366 days")
	}
	raw, hash, err := auth.NewToken()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	token, err := r.db.CreateAPIToken(ctx, persistence.CreateAPITokenParams{
		ID:        uuid.NewString(),
		UserID:    user.ID,
		Name:      name,
		TokenHash: hash,
		Scope:     args.Scope,
		CreatedAt: now,
		ExpiresAt: now.AddDate(0, 0, int(args.ExpiresInDays)),
	})
	if err != nil {
		return nil, err
	}
	return &CreatedAPITokenResolver{token: raw, apiToken: &APITokenResolver{token: token}}, nil
}

// RevokeAPIToken resolves Mutation.revokeAPIToken.
func (r *RootResolver) RevokeAPIToken(ctx context.Context, args struct{ ID graphql.ID }) (bool, error) {
	user, err := auth.UserFromContext(ctx)
	if err != nil {
		return false, err
	}
	n, err := r.db.DeleteAPIToken(ctx, persistence.DeleteAPITokenParams{ID: string(args.ID), UserID: user.ID})
	if err != nil {
		return false, err
	}
	return n > 0, nil
}
