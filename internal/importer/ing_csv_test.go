package importer

import (
	"os"
	"testing"
)

func TestINGCSV(t *testing.T) {
	raw, err := os.ReadFile("testdata/ing_csv/umsatzanzeige.csv")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw) // ISO-8859-1, as ING sends it
	if !(INGCSV{}).Matches(text) {
		t.Fatal("Matches() = false for an ING export")
	}
	for _, other := range []Parser{ING{}, LBS{}, Consors{}, Allianz{}, CSV{}} {
		if other.Matches(text) {
			t.Errorf("%s also matches an ING export", other.Name())
		}
	}

	txs, err := INGCSV{}.Parse(text)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	type want struct {
		typ         string
		date        string
		cash, taxes int64
		note        string
	}
	wants := []want{
		{"DEPOSIT_CASH", "2026-02-19", 500000, 0, "Gutschrift Echtzeitüberweisung Max Mustermann · Sparen für später"},
		{"WITHDRAW_CASH", "2026-02-03", -120000, 0, "Überweisung Müller GmbH · Rechnung 42"},
		// 40.00 interest, 10.68 withheld for both holders: 29.32 arrive.
		{"INTEREST", "2025-12-30", 2932, 1068, "Abschluss · Zinsertrag 01.10.2025 - 31.12.2025"},
	}
	if len(txs) != len(wants) {
		t.Fatalf("Parse() = %d rows, want %d (securities rows and folded taxes left out): %+v", len(txs), len(wants), txs)
	}
	for i, w := range wants {
		tx := txs[i]
		if tx.Type != w.typ || tx.Time.Format("2006-01-02") != w.date || tx.CashDelta != w.cash || tx.Taxes != w.taxes || tx.Note != w.note {
			t.Errorf("row %d = %s %s %d (taxes %d) %q, want %+v", i, tx.Type, tx.Time.Format("2006-01-02"), tx.CashDelta, tx.Taxes, tx.Note, w)
		}
		if tx.SettlementIBAN != "DE00123456789012345678" {
			t.Errorf("row %d IBAN = %q", i, tx.SettlementIBAN)
		}
	}
}
