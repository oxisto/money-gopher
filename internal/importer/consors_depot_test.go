package importer

import (
	"errors"
	"math/big"
	"os"
	"strings"
	"testing"
	"time"
)

// consorsFixture reads a depot fixture and checks that only the
// Consorsbank parser claims it.
func consorsFixture(t *testing.T, name string) string {
	t.Helper()
	text, err := os.ReadFile("testdata/consors/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if !(Consors{}).Matches(string(text)) {
		t.Fatalf("Consors does not match %s", name)
	}
	for _, other := range []Parser{ING{}, LBS{}, Allianz{}} {
		if other.Matches(string(text)) {
			t.Errorf("%s also matches %s", other.Name(), name)
		}
	}
	return string(text)
}

func TestConsors_ParseTrade(t *testing.T) {
	txs, err := (Consors{}).Parse(consorsFixture(t, "kauf.txt"))
	if err != nil {
		t.Fatalf("Parse(kauf) error = %v", err)
	}
	if len(txs) != 1 {
		t.Fatalf("len = %d, want 1", len(txs))
	}
	buy := txs[0]
	if buy.Type != "BUY" || !buy.Time.Equal(time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("type/time = %s %v", buy.Type, buy.Time)
	}
	if buy.Units != 0.5 || buy.Price.StringPrec(2) != "56.00" || buy.Fees != 42+195 || buy.Taxes != 0 || buy.CashDelta != -3037 {
		t.Errorf("buy = %+v", buy)
	}
	if buy.ISIN != "US1912161007" || buy.SecurityHint != "COCA-COLA CO. DL-,25" || buy.SecurityKind != "STOCK" {
		t.Errorf("security = %q %q %q", buy.ISIN, buy.SecurityHint, buy.SecurityKind)
	}
	if buy.AccountHint != "Verrechnungskonto 0123456780" || buy.SettlementIBAN != consorsIBAN("0123456780") {
		t.Errorf("account = %q %q", buy.AccountHint, buy.SettlementIBAN)
	}

	txs, err = (Consors{}).Parse(consorsFixture(t, "verkauf.txt"))
	if err != nil {
		t.Fatalf("Parse(verkauf) error = %v", err)
	}
	sell := txs[0]
	if sell.Type != "SELL" || !sell.Time.Equal(time.Date(2024, 5, 17, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("type/time = %s %v", sell.Type, sell.Time)
	}
	// Three fee lines; the gain is offset against the loss pot, so no tax.
	if sell.Units != 20 || sell.Price.StringPrec(2) != "170.00" || sell.Fees != 1340 || sell.Taxes != 0 || sell.CashDelta != 338660 {
		t.Errorf("sell = %+v", sell)
	}
	if sell.ISIN != "DE0007236101" || sell.SecurityHint != "SIEMENS AG NA O.N." {
		t.Errorf("security = %q %q", sell.ISIN, sell.SecurityHint)
	}
}

// TestConsors_ParseForeignTrade covers a bond bought by face value in
// dollars, with accrued interest and the bank's own euro figures, and a
// takeover's cash settlement: a sale without a time of day, priced in
// dollars, taxed at the source.
func TestConsors_ParseForeignTrade(t *testing.T) {
	txs, err := (Consors{}).Parse(consorsFixture(t, "kauf_anleihe_usd.txt"))
	if err != nil {
		t.Fatalf("Parse(kauf_anleihe_usd) error = %v", err)
	}
	bond := txs[0]
	if bond.Type != "BUY" || !bond.Time.Equal(time.Date(2023, 1, 9, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("type/time = %s %v", bond.Type, bond.Time)
	}
	// 10,000 face value at 98 % = 100 lots at 98; priced in USD at 1.12.
	if bond.Units != 100 || bond.Price.StringPrec(2) != "98.00" || bond.PriceCurrency != "USD" || bond.FxRate.StringPrec(4) != "1.1200" {
		t.Errorf("bond = units %g price %s %s fx %s", bond.Units, bond.Price.StringPrec(2), bond.PriceCurrency, bond.FxRate.StringPrec(4))
	}
	// Accrued interest in euros (8,782.50 − 8,750.00) plus the four fee lines.
	if bond.Fees != 3250+250+1200+2000+495 || bond.Taxes != 0 || bond.CashDelta != -882195 || bond.Currency != "EUR" {
		t.Errorf("bond = fees %d taxes %d cash %d %s", bond.Fees, bond.Taxes, bond.CashDelta, bond.Currency)
	}
	if bond.SecurityKind != "BOND" || bond.ISIN != "US172967JT97" || bond.SecurityHint != "4,4 % CITIGROUP INC. 2025 10.JD" {
		t.Errorf("security = %q %q %q", bond.SecurityKind, bond.ISIN, bond.SecurityHint)
	}

	txs, err = (Consors{}).Parse(consorsFixture(t, "verkauf_kapitalmassnahme.txt"))
	if err != nil {
		t.Fatalf("Parse(verkauf_kapitalmassnahme) error = %v", err)
	}
	cash := txs[0]
	if cash.Type != "SELL" || !cash.Time.Equal(time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("type/time = %s %v", cash.Type, cash.Time)
	}
	if cash.Units != 10 || cash.Price.StringPrec(2) != "30.00" || cash.PriceCurrency != "USD" || cash.FxRate.StringPrec(2) != "1.20" {
		t.Errorf("sale = units %g price %s %s fx %s", cash.Units, cash.Price.StringPrec(2), cash.PriceCurrency, cash.FxRate.StringPrec(2))
	}
	if cash.Fees != 0 || cash.Taxes != 2451+135+196 || cash.CashDelta != 22218 {
		t.Errorf("sale = fees %d taxes %d cash %d", cash.Fees, cash.Taxes, cash.CashDelta)
	}
}

// TestConsors_IBAN checks the derived IBAN against the standard's own
// test: the rearranged number is 1 modulo 97.
func TestConsors_IBAN(t *testing.T) {
	iban := consorsIBAN("123456780")
	if len(iban) != 22 || iban[:2] != "DE" || iban[4:12] != consorsBLZ || iban[12:] != "0123456780" {
		t.Fatalf("iban = %q", iban)
	}
	digits := ""
	for _, c := range iban[4:] + "1314" + iban[2:4] {
		if c >= 'A' && c <= 'Z' {
			digits += big.NewInt(int64(c - 'A' + 10)).String()
		} else {
			digits += string(c)
		}
	}
	n, _ := new(big.Int).SetString(digits, 10)
	if rem := new(big.Int).Mod(n, big.NewInt(97)); rem.Int64() != 1 {
		t.Errorf("iban %s fails the check: remainder %d", iban, rem.Int64())
	}
}

func TestConsors_ParsePayout(t *testing.T) {
	txs, err := (Consors{}).Parse(consorsFixture(t, "dividende_usd.txt"))
	if err != nil {
		t.Fatalf("Parse(dividende) error = %v", err)
	}
	div := txs[0]
	if div.Type != "DIVIDEND" || !div.Time.Equal(time.Date(2025, 5, 15, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("type/time = %s %v", div.Type, div.Time)
	}
	// The net in euros; the German taxes without the foreign withholding.
	if div.Units != 10 || div.CashDelta != 165 || div.Taxes != 27 || div.Currency != "EUR" {
		t.Errorf("dividend = %+v", div)
	}
	if div.ISIN != "US0378331005" || div.SecurityHint != "Apple Inc. Registered Shares o.N." || div.SecurityKind != "STOCK" {
		t.Errorf("security = %q %q %q", div.ISIN, div.SecurityHint, div.SecurityKind)
	}
	if div.SettlementIBAN != "DE00123456789012345678" {
		t.Errorf("iban = %q", div.SettlementIBAN)
	}

	txs, err = (Consors{}).Parse(consorsFixture(t, "zinsgutschrift.txt"))
	if err != nil {
		t.Fatalf("Parse(zinsgutschrift) error = %v", err)
	}
	coupon := txs[0]
	if coupon.Type != "DIVIDEND" || !coupon.Time.Equal(time.Date(2025, 6, 10, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("type/time = %s %v", coupon.Type, coupon.Time)
	}
	// A bond's holding is a face value, not Stück: no units.
	if coupon.Units != 0 || coupon.CashDelta != 14436 || coupon.Taxes != 5564 || coupon.SecurityKind != "BOND" {
		t.Errorf("coupon = %+v", coupon)
	}
	if coupon.ISIN != "US172967JT97" || coupon.SecurityHint != "Citigroup Inc. DL-Notes 2015(25)" {
		t.Errorf("security = %q %q", coupon.ISIN, coupon.SecurityHint)
	}
}

// TestConsors_ParseStorno: a payout taken back after a tax
// reclassification is a negative dividend with the taxes refunded.
func TestConsors_ParseStorno(t *testing.T) {
	text := strings.ReplaceAll(consorsFixture(t, "dividende_usd.txt"), "Netto zugunsten", "Netto zulasten") +
		"\nStorno wegen geänderter steuerrelevanter Daten, US-Reklassifizierung. Es erfolgen 2 Neuabrechnungen.\n"
	txs, err := (Consors{}).Parse(text)
	if err != nil {
		t.Fatalf("Parse(storno) error = %v", err)
	}
	if tx := txs[0]; tx.Type != "DIVIDEND" || tx.CashDelta != -165 || tx.Taxes != -27 || tx.Note != "Storno" {
		t.Errorf("storno = %+v", tx)
	}
}

func TestConsors_ParseStatement(t *testing.T) {
	txs, err := (Consors{}).Parse(consorsFixture(t, "kontoauszug.txt"))
	if err != nil {
		t.Fatalf("Parse(kontoauszug) error = %v", err)
	}
	// The payout and the trade settlement are left to their own
	// documents; the tax refund and the two transfers remain.
	if len(txs) != 3 {
		t.Fatalf("len = %d, want 3: %+v", len(txs), txs)
	}
	want := []struct {
		typ  string
		date string
		cash int64
		note string
	}{
		{"TAX_REFUND", "2025-10-05", 1, "KAPST1 GUTS. Nachtr. Verlustverrechnung · vom 03.10.2025 Nr. 00003 1234567890/10001/2025 KAPITALERTRAGSTEUER"},
		{"WITHDRAW_CASH", "2025-10-26", -1000000, "EURO-UEBERW. Allianz Lebensversicherungs-AG · ParkDepot AL-1234567890 Zuzahlung"},
		{"WITHDRAW_CASH", "2025-10-26", -400000, "EURO-UEBERW. Max Mustermann · Uebertrag"},
	}
	for i, w := range want {
		tx := txs[i]
		if tx.Type != w.typ || tx.Time.Format("2006-01-02") != w.date || tx.CashDelta != w.cash || tx.Note != w.note {
			t.Errorf("txs[%d] = %s %s %d %q, want %+v", i, tx.Type, tx.Time.Format("2006-01-02"), tx.CashDelta, tx.Note, w)
		}
		if tx.SettlementIBAN != "DE00123456789012345678" {
			t.Errorf("txs[%d].SettlementIBAN = %q", i, tx.SettlementIBAN)
		}
	}

	// A December row on a January statement belongs to the year before.
	jan := time.Date(2026, 1, 30, 0, 0, 0, 0, time.UTC)
	if d, err := consorsRowDate("29.12.", jan); err != nil || d.Format("2006-01-02") != "2025-12-29" {
		t.Errorf("consorsRowDate(29.12., January 2026) = %v, %v", d, err)
	}
	if d, err := consorsRowDate("05.01.", jan); err != nil || d.Format("2006-01-02") != "2026-01-05" {
		t.Errorf("consorsRowDate(05.01., January 2026) = %v, %v", d, err)
	}
}

func TestConsors_ParseNotice(t *testing.T) {
	closing := "Consorsbank • 90318 Nürnberg\n ** ABSCHLUSS FÜR KONTO 0123 456 780 VOM 30.06.2025 BIS 30.09.2025/EUR **\n SUMME DER ABSCHLUSSPOSTEN  0,00\n RECHNUNGSABSCHLUSSSALDO  PER 30.09.2025  318,90 H\n"
	if !(Consors{}).Matches(closing) {
		t.Error("a Kontoabschluss is not recognised")
	}
	if _, err := (Consors{}).Parse(closing); !errors.Is(err, ErrSkipped) {
		t.Errorf("Parse(Kontoabschluss without items) error = %v, want ErrSkipped", err)
	}
	// Overdraft interest charged at the quarter's close.
	charged := "Consorsbank • 90318 Nürnberg\n  IBAN  DE00123456789012345678\n ** ABSCHLUSS FÜR KONTO 0123 456 780 VOM 30.06.2024 BIS 30.09.2024/EUR **\n ZINSEN\n  15,50000 % UEBERZIEHUNGSZINSEN  02.07.24-17.09.24  3,66 S\n SUMME DER ABSCHLUSSPOSTEN  3,66 S\n RECHNUNGSABSCHLUSSSALDO  PER 30.09.2024  2.353,35 H\n WIR HABEN DEN ABSCHLUSSBETRAG AUF KONTO 0123456780 BELASTET.\n"
	txs, err := (Consors{}).Parse(charged)
	if err != nil || len(txs) != 1 {
		t.Fatalf("Parse(Kontoabschluss with items) = %v, %v; want one row", txs, err)
	}
	if tx := txs[0]; tx.Type != "ACCOUNT_FEES" || tx.CashDelta != -366 || tx.Time.Format("2006-01-02") != "2024-09-30" || tx.SettlementIBAN != "DE00123456789012345678" || tx.Note != "Kontoabschluss · ueberziehungszinsen" {
		t.Errorf("charged interest = %+v", tx)
	}

	rates := "Consorsbank • 90318 Nürnberg\nZinsinformation\n Aktuelle Zinssätze (Stand: 01.10.2025)\n Habenzins  0,00000 %\n"
	if _, err := (Consors{}).Parse(rates); !errors.Is(err, ErrSkipped) {
		t.Errorf("Parse(Zinsinformation) error = %v, want ErrSkipped", err)
	}
}
