package importer

import (
	"os"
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
