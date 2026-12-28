package api

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/oxisto/money-gopher/internal/auth"
	"github.com/oxisto/money-gopher/internal/importer"
	"github.com/oxisto/money-gopher/internal/persistence"
	"github.com/oxisto/money-gopher/internal/quotes"
)

// TestTransferBetweenPersons hands money from a person's own account to
// the household both can see: by linking the withdrawal the person's
// statement booked, and as an import's "paid from". Neither side counts
// it as income or spending, and a person the login cannot see is not
// reachable.
func TestTransferBetweenPersons(t *testing.T) {
	db, err := persistence.OpenDB(":memory:")
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	bg := context.Background()
	user, me, err := auth.EnsureDevUser(bg, db)
	if err != nil {
		t.Fatalf("EnsureDevUser: %v", err)
	}
	schema := NewSchema(db, &quotes.Updater{DB: db, Registry: quotes.NewRegistry()})
	asMe := auth.WithPerson(auth.WithUser(bg, user), me)
	data := exec(t, schema, asMe, `mutation { createPerson(displayName: "Household") { id } }`, nil)
	household, err := db.GetPerson(bg, data["createPerson"].(map[string]any)["id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	asHousehold := auth.WithPerson(auth.WithUser(bg, user), household)

	mine := transferHelpers{t, schema, asMe}
	ours := transferHelpers{t, schema, asHousehold}
	tagesgeld := mine.account("Tagesgeld", "SAVINGS", nil)
	bau := ours.account("Baukonto", "CASH", nil)

	// A stranger's account: a person this login has no access to.
	stranger, _ := db.CreatePerson(bg, persistence.CreatePersonParams{ID: uuid.NewString(), DisplayName: "Stranger"})
	foreign, _ := db.CreateCashAccount(bg, persistence.CreateCashAccountParams{ID: uuid.NewString(), PersonID: stranger.ID, DisplayName: "Theirs", Currency: "EUR"})

	book := func(ctx context.Context, typ, account, day string, delta int) string {
		data := exec(t, schema, ctx, `mutation ($typ: TransactionType!, $acct: ID!, $time: Time!, $delta: Int!) {
			createTransaction(input: { type: $typ, time: $time, currency: "EUR", cashAccountID: $acct, cashDelta: $delta }) { id }
		}`, map[string]any{"typ": typ, "acct": account, "time": day + "T00:00:00Z", "delta": delta})
		return data["createTransaction"].(map[string]any)["id"].(string)
	}
	out := book(asMe, "WITHDRAW_CASH", tagesgeld, "2025-04-07", -20000000)
	in := book(asHousehold, "DEPOSIT_CASH", bau, "2025-04-08", 20000000)

	data = exec(t, schema, asHousehold, `mutation ($tx: ID!, $to: ID!) { linkTransfer(transactionID: $tx, counterpartAccountID: $to) {
		from { id cashAccount { displayName person { displayName } otherPerson { displayName } } } to { id cashAccount { otherPerson { id } } } } }`, map[string]any{"tx": in, "to": tagesgeld})
	from := data["linkTransfer"].(map[string]any)["from"].(map[string]any)
	if from["id"] != out || from["cashAccount"].(map[string]any)["person"].(map[string]any)["displayName"] != me.DisplayName {
		t.Errorf("from = %v, want my existing withdrawal on my Tagesgeld", from)
	}
	if from["cashAccount"].(map[string]any)["otherPerson"] == nil || data["linkTransfer"].(map[string]any)["to"].(map[string]any)["cashAccount"].(map[string]any)["otherPerson"] != nil {
		t.Errorf("otherPerson = %v: set for my account seen from the household, null for the household's own", data["linkTransfer"])
	}

	// The household's statement: another payment from my Tagesgeld, which
	// my statement has not booked; the import writes my side too.
	svc := importer.NewService(db)
	doc, err := svc.Upload(asHousehold, household.ID, "bau.csv", "text/csv", []byte("Date,Type,Security,ISIN,Units,Price,Fees,Taxes,CashDelta,Currency\n2025-05-10,DEPOSIT_CASH,,,,,,,500.00,EUR\n"))
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if err := svc.Process(asHousehold, doc.ID, household.ID); err != nil {
		t.Fatalf("Process: %v", err)
	}
	exec(t, schema, asHousehold, `mutation ($id: ID!, $acct: ID!, $from: ID!) { confirmImport(documentID: $id, input: { cashAccountID: $acct, depositsFromCashAccountID: $from, transactions: [] }) { id } }`, map[string]any{"id": doc.ID, "acct": bau, "from": tagesgeld})
	if got := mine.balance(tagesgeld); got != -20050000 {
		t.Errorf("my Tagesgeld = %v, want both payments out: -20050000", got)
	}

	data = exec(t, schema, asHousehold, `{ cashFlow(from: "2025-05-01T00:00:00Z", months: 1) { months { actualIn { amount } actualOut { amount } } } }`, nil)
	m := data["cashFlow"].(map[string]any)["months"].([]any)[0].(map[string]any)
	if m["actualIn"].(map[string]any)["amount"] != 0.0 {
		t.Errorf("household May = %v: money from a member is no income", m)
	}

	data = exec(t, schema, asHousehold, `{ me { persons { displayName cashAccounts { id } } } }`, nil)
	for _, p := range data["me"].(map[string]any)["persons"].([]any) {
		p := p.(map[string]any)
		if p["displayName"] == me.DisplayName && len(p["cashAccounts"].([]any)) != 1 {
			t.Errorf("my accounts as seen from the household = %v", p)
		}
	}

	resp := schema.Exec(asHousehold, `mutation ($tx: ID!, $to: ID!) { linkTransfer(transactionID: $tx, counterpartAccountID: $to) { id } }`, "", map[string]any{"tx": book(asHousehold, "DEPOSIT_CASH", bau, "2025-06-01", 100), "to": foreign.ID})
	if len(resp.Errors) == 0 || !strings.Contains(resp.Errors[0].Message, "not found") {
		t.Errorf("a stranger's account was reachable: %v", resp.Errors)
	}
}
