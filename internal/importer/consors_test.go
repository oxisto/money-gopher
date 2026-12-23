package importer

import (
	"os"
	"testing"
)

func TestConsors_ParseUmsatz(t *testing.T) {
	text, err := os.ReadFile("testdata/consors/umsatz.csv")
	if err != nil {
		t.Fatal(err)
	}

	p := Consors{}
	if !p.Matches(string(text)) {
		t.Fatal("Matches() = false")
	}
	for _, other := range []Parser{ING{}, LBS{}, CSV{}} {
		if other.Matches(string(text)) {
			t.Errorf("%s also matches a Consorsbank export", other.Name())
		}
	}

	txs, err := p.Parse(string(text))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	// Two transfers in, one out, and the quarter's interest with its
	// same-day tax folded in: four rows, oldest first although the export
	// lists the newest first.
	if len(txs) != 4 {
		t.Fatalf("len = %d, want 4", len(txs))
	}

	want := []struct {
		typ   string
		date  string
		cash  int64
		taxes int64
		hint  string
		note  string
	}{
		{"DEPOSIT_CASH", "2026-02-24", 477205, 0, "Tagesgeld 123456789", "ECHTZEIT EURO-UEBERW. Max Mustermann Ing.-Büro · Entnahme für privat"},
		{"WITHDRAW_CASH", "2026-08-15", -250000, 0, "Tagesgeld 123456789", "EURO-UEBERW. Max Mustermann · Entnahme für privat"},
		{"INTEREST", "2026-09-30", 7362, 2638, "Tagesgeld 123456789", "Abschluss"},
		{"DEPOSIT_CASH", "2026-11-30", 1000000, 0, "Tagesgeld 123456789", "ECHTZEIT EURO-UEBERW. Max Mustermann · Übertrag"},
	}
	for i, w := range want {
		tx := txs[i]
		if tx.Type != w.typ || tx.Time.Format("2006-01-02") != w.date || tx.CashDelta != w.cash || tx.Taxes != w.taxes || tx.AccountHint != w.hint || tx.Note != w.note || tx.Currency != "EUR" {
			t.Errorf("row %d = %s %s cash=%d taxes=%d hint=%q note=%q, want %+v", i, tx.Type, tx.Time.Format("2006-01-02"), tx.CashDelta, tx.Taxes, tx.AccountHint, tx.Note, w)
		}
	}
}
