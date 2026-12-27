package api

import (
	"context"
	"testing"

	"github.com/oxisto/money-gopher/internal/auth"
	"github.com/oxisto/money-gopher/internal/persistence"
	"github.com/oxisto/money-gopher/internal/quotes"
)

// A signed-in user may only rename a person, or decide who sees it, when
// they see that person themselves.
func TestPersonAccessMutationsRequireAccess(t *testing.T) {
	db, err := persistence.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB() error = %v", err)
	}
	t.Cleanup(func() { db.Close() })
	bg := context.Background()

	owner, ownerPerson, err := auth.EnsureDevUser(bg, db)
	if err != nil {
		t.Fatalf("EnsureDevUser() error = %v", err)
	}
	stranger, err := db.CreateUser(bg, persistence.CreateUserParams{ID: "stranger", Issuer: "https://idp.example", Subject: "userid:2", DisplayName: "Stranger"})
	if err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	strangerPerson, err := db.CreatePersonWithAccess(bg, persistence.CreatePersonParams{ID: "stranger-person", DisplayName: "Stranger"}, stranger.ID)
	if err != nil {
		t.Fatalf("CreatePersonWithAccess() error = %v", err)
	}

	schema := NewSchema(db, &quotes.Updater{DB: db, Registry: quotes.NewRegistry()})
	asStranger := auth.WithPerson(auth.WithUser(bg, stranger), strangerPerson)
	asOwner := auth.WithPerson(auth.WithUser(bg, owner), ownerPerson)

	vars := map[string]any{"person": ownerPerson.ID, "user": stranger.ID}
	execExpectError(t, schema, asStranger, `mutation($person: ID!, $user: ID!) { grantPersonAccess(personID: $person, userID: $user) { id } }`, vars)
	execExpectError(t, schema, asStranger, `mutation($person: ID!, $user: ID!) { revokePersonAccess(personID: $person, userID: $user) { id } }`, map[string]any{"person": ownerPerson.ID, "user": owner.ID})
	execExpectError(t, schema, asStranger, `mutation($person: ID!) { updatePerson(id: $person, displayName: "Mine now") { id } }`, map[string]any{"person": ownerPerson.ID})

	if n, err := db.CheckPersonAccess(bg, persistence.CheckPersonAccessParams{UserID: stranger.ID, PersonID: ownerPerson.ID}); err != nil || n != 0 {
		t.Fatalf("stranger gained access: count %d, err %v", n, err)
	}

	// The owner still can share their person.
	exec(t, schema, asOwner, `mutation($person: ID!, $user: ID!) { grantPersonAccess(personID: $person, userID: $user) { id } }`, vars)
	if n, _ := db.CheckPersonAccess(bg, persistence.CheckPersonAccessParams{UserID: stranger.ID, PersonID: ownerPerson.ID}); n != 1 {
		t.Fatalf("owner's grant did not land")
	}
}
