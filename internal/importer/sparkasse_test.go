package importer

import (
	"os"
	"testing"
)

func TestSparkasse(t *testing.T) {
	raw, err := os.ReadFile("testdata/sparkasse/kontoauszug.txt")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	p, ok := detect(DefaultParsers(), text)
	if !ok || p.Name() != "sparkasse" {
		t.Fatalf("detect() = %v, want sparkasse", p)
	}
	txs, err := Sparkasse{}.Parse(text)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	type want struct {
		typ, date string
		cash      int64
		note      string
	}
	wants := []want{
		{"DEPOSIT_CASH", "2025-04-08", 20000000, "GutschriftÜberweis · Max Mustermann Uebertrag"},
		{"DEPOSIT_CASH", "2025-04-10", 15000000, "Darlehnsauszahlung · Max Mustermann Erika Mustermann Darlehensvalutierung"},
		{"WITHDRAW_CASH", "2025-04-11", -34995000, "Überweis.Schalterserv · Muster Bau GmbH 2. KP-Rate Rechnung G-2025 01 Haus 1.1, Bauweg 2, Musterstadt"},
		// The closing that settles nothing is left out.
		{"ACCOUNT_FEES", "2025-06-30", -495, "Abrechnung 30.06.2025 / Wert: 01.07.2025 · siehe Anlage Nr. 1"},
		{"WITHDRAW_CASH", "2025-07-15", -4505, "Überweisung entgeltfr · Max Mustermann Restguthaben"},
	}
	if len(txs) != len(wants) {
		t.Fatalf("Parse() = %d rows, want %d: %+v", len(txs), len(wants), txs)
	}
	for i, w := range wants {
		tx := txs[i]
		if tx.Type != w.typ || tx.Time.Format("2006-01-02") != w.date || tx.CashDelta != w.cash || tx.Note != w.note {
			t.Errorf("row %d = %s %s %d %q, want %+v", i, tx.Type, tx.Time.Format("2006-01-02"), tx.CashDelta, tx.Note, w)
		}
		if tx.SettlementIBAN != "DE00123456789012345678" {
			t.Errorf("row %d IBAN = %q", i, tx.SettlementIBAN)
		}
	}
}
