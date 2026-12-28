package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/oxisto/money-gopher/internal/auth"
	"github.com/oxisto/money-gopher/internal/persistence"
)

// reachableAccount returns a cash account of the active person, or of
// another person the signed-in login may see: the other side of a
// transfer between people, a contribution to a household. Any other
// account is not found.
func reachableAccount(ctx context.Context, db *persistence.DB, id string) (*persistence.CashAccount, error) {
	person, err := auth.PersonFromContext(ctx)
	if err != nil {
		return nil, err
	}
	account, err := db.GetCashAccountAnyPerson(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("cash account %q not found", id)
	} else if err != nil {
		return nil, err
	}
	if account.PersonID == person.ID {
		return account, nil
	}
	user, err := auth.UserFromContext(ctx)
	if err != nil {
		return nil, err
	}
	n, err := db.CheckPersonAccess(ctx, persistence.CheckPersonAccessParams{UserID: user.ID, PersonID: account.PersonID})
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, fmt.Errorf("cash account %q not found", id)
	}
	return account, nil
}

// counterpartReachable reports whether the other leg of a transfer sits
// on an account the login may see; one it cannot is not its to change.
func counterpartReachable(ctx context.Context, db *persistence.DB, tx *persistence.Transaction) error {
	if !tx.TransferID.Valid {
		return nil
	}
	other, err := db.GetTransferCounterpart(ctx, persistence.GetTransferCounterpartParams{TransferID: tx.TransferID, ID: tx.ID})
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	if !other.CashAccountID.Valid {
		return nil
	}
	if _, err := reachableAccount(ctx, db, other.CashAccountID.String); err != nil {
		return errors.New("the other side of this transfer is an account of a person you cannot see")
	}
	return nil
}

// Person resolves CashAccount.person.
func (r *CashAccountResolver) Person(ctx context.Context) (*PersonResolver, error) {
	p, err := personByID(ctx, r.db, r.account.PersonID)
	if err != nil {
		return nil, err
	}
	return &PersonResolver{db: r.db, person: p}, nil
}

// OtherPerson resolves CashAccount.otherPerson: who the account belongs
// to when that is not the active person.
func (r *CashAccountResolver) OtherPerson(ctx context.Context) (*PersonResolver, error) {
	active, err := auth.PersonFromContext(ctx)
	if err != nil || active.ID == r.account.PersonID {
		return nil, err
	}
	return r.Person(ctx)
}

// CashAccounts resolves Person.cashAccounts.
func (r *PersonResolver) CashAccounts(ctx context.Context) ([]*CashAccountResolver, error) {
	user, err := auth.UserFromContext(ctx)
	if err != nil {
		return nil, err
	}
	n, err := r.db.CheckPersonAccess(ctx, persistence.CheckPersonAccessParams{UserID: user.ID, PersonID: r.person.ID})
	if err != nil || n == 0 {
		return []*CashAccountResolver{}, err
	}
	accounts, err := r.db.ListCashAccounts(ctx, r.person.ID)
	if err != nil {
		return nil, err
	}
	out := make([]*CashAccountResolver, len(accounts))
	for i, a := range accounts {
		out[i] = &CashAccountResolver{db: r.db, account: a}
	}
	return out, nil
}
