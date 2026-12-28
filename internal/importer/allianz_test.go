package importer

import (
	"os"
	"strings"
	"testing"
)

func TestAllianz_ParseContractPrint(t *testing.T) {
	text, err := os.ReadFile("testdata/allianz/parkdepot.txt")
	if err != nil {
		t.Fatal(err)
	}

	p := Allianz{}
	if !p.Matches(string(text)) {
		t.Fatal("Matches() = false")
	}
	for _, other := range []Parser{ING{}, LBS{}, CSV{}} {
		if other.Matches(string(text)) {
			t.Errorf("%s also matches an Allianz print", other.Name())
		}
	}

	txs, err := p.Parse(string(text))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	// Oldest first: the opening payment, an interest credit without any
	// tax, a payment out, a payment in, and an interest credit whose tax
	// lines straddle a page break. The provisional interest is not there.
	want := []struct {
		typ   string
		date  string
		cash  int64
		taxes int64
		note  string
	}{
		{"DEPOSIT_CASH", "2024-10-07", 2250000, 0, "Einzahlung"},
		{"INTEREST", "2025-12-31", 15000, 0, "Zinsbetrag bei 2,00 %"},
		{"WITHDRAW_CASH", "2026-02-18", -250000, 0, "Auszahlung"},
		{"DEPOSIT_CASH", "2026-08-05", 100000, 0, "Zuzahlung"},
		{"INTEREST", "2026-09-30", 10435, 4015, "Zinsbetrag bei 2,25 %"},
	}
	if len(txs) != len(want) {
		t.Fatalf("len = %d, want %d: %+v", len(txs), len(want), txs)
	}
	for i, w := range want {
		tx := txs[i]
		if tx.Type != w.typ || tx.Time.Format("2006-01-02") != w.date || tx.CashDelta != w.cash || tx.Taxes != w.taxes || tx.Note != w.note || tx.AccountHint != "ParkDepot AL-1234567890" || tx.Currency != "EUR" {
			t.Errorf("row %d = %s %s cash=%d taxes=%d note=%q hint=%q, want %+v", i, tx.Type, tx.Time.Format("2006-01-02"), tx.CashDelta, tx.Taxes, tx.Note, tx.AccountHint, w)
		}
	}
}

// A print of the page's blob: view carries no page title; the footer's
// allianz.de address identifies it instead.
func TestAllianz_MatchesPrintWithoutTitle(t *testing.T) {
	text, err := os.ReadFile("testdata/allianz/parkdepot.txt")
	if err != nil {
		t.Fatal(err)
	}
	untitled := strings.ReplaceAll(string(text), "Meine Vertragsdetails | Allianz", "blob:https://www.allianz.de/a9edff62-8180-4d49-a4ae-2e1a00000000")
	if strings.Contains(untitled, "Meine Vertragsdetails") {
		t.Fatal("fixture still carries the title")
	}
	if !(Allianz{}).Matches(untitled) {
		t.Fatal("Matches() = false for a print without its title")
	}
	want, _ := Allianz{}.Parse(string(text))
	got, err := Allianz{}.Parse(untitled)
	if err != nil || len(got) != len(want) {
		t.Fatalf("Parse() = %d rows, %v; want %d", len(got), err, len(want))
	}
	if (Allianz{}).Matches("ParkDepot of some other bank") {
		t.Error("Matches() accepted a text with ParkDepot but nothing of Allianz")
	}
}
