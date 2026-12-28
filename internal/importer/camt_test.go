package importer

import (
	"os"
	"testing"
)

func TestCAMT(t *testing.T) {
	type want struct {
		typ  string
		date string
		cash int64
		note string
	}
	tests := []struct {
		file  string
		wants []want
	}{
		{"testdata/camt/camt052v8.xml", []want{
			{"INTEREST", "2026-01-30", -41250, "Darlehenszinsen"},
			// The pending entry is left out.
			{"DEPOSIT_CASH", "2026-01-15", 150000, "Echtzeit-Gutschrift Max Mustermann · Rate Januar"},
		}},
		{"testdata/camt/camt053v2.xml", []want{
			{"ACCOUNT_FEES", "2026-02-28", -490, "Kontoführung"},
			{"WITHDRAW_CASH", "2026-02-10", -6320, "Lastschrift Stadtwerke · Abschlag Februar"},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			raw, err := os.ReadFile(tt.file)
			if err != nil {
				t.Fatal(err)
			}
			text := string(raw)
			p, ok := detect(DefaultParsers(), text)
			if !ok || p.Name() != "camt" {
				t.Fatalf("detect() = %v, want camt", p)
			}
			txs, err := CAMT{}.Parse(text)
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if len(txs) != len(tt.wants) {
				t.Fatalf("Parse() = %d rows, want %d: %+v", len(txs), len(tt.wants), txs)
			}
			for i, w := range tt.wants {
				tx := txs[i]
				if tx.Type != w.typ || tx.Time.Format("2006-01-02") != w.date || tx.CashDelta != w.cash || tx.Note != w.note || tx.Currency != "EUR" {
					t.Errorf("row %d = %s %s %d %s %q, want %+v", i, tx.Type, tx.Time.Format("2006-01-02"), tx.CashDelta, tx.Currency, tx.Note, w)
				}
				if tx.SettlementIBAN != "DE00123456789012345678" {
					t.Errorf("row %d IBAN = %q", i, tx.SettlementIBAN)
				}
			}
		})
	}
}
