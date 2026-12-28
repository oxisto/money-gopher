package importer

import (
	"encoding/csv"
	"fmt"
	"strings"
	"unicode/utf8"
)

// INGCSV reads ING's transaction export ("Umsatzanzeige"), a CSV file
// online banking hands out for any account: a header with the IBAN and
// the account's name and balance, then one row per booking, newest first.
//
// It reads the account's own movements as the PDF statement does: money
// in and out, the quarterly closing's interest with the taxes withheld on
// it, fees. Securities rows (purchases, sales, dividends) are left out:
// they come with their fees and taxes only on the depot's own documents,
// which book them on this account already.
type INGCSV struct{}

func (INGCSV) Name() string { return "ing-csv" }

func (INGCSV) Matches(text string) bool {
	text = latin1ToUTF8(text)
	return strings.HasPrefix(strings.TrimLeft(text, "\uFEFF"), "Umsatzanzeige;") &&
		strings.Contains(text, "\nBank;ING") &&
		strings.Contains(text, "\nBuchung;Wertstellungsdatum;")
}

func (INGCSV) Parse(text string) ([]StagedTransaction, error) {
	text = latin1ToUTF8(strings.TrimLeft(text, "\uFEFF"))
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")

	iban := ""
	header := -1
	for i, l := range lines {
		if v, ok := strings.CutPrefix(l, "IBAN;"); ok {
			iban = strings.ReplaceAll(strings.TrimSpace(strings.Split(v, ";")[0]), " ", "")
		}
		if strings.HasPrefix(l, "Buchung;Wertstellungsdatum;") {
			header = i
			break
		}
	}
	if header < 0 {
		return nil, fmt.Errorf("no booking table in the ING export")
	}

	r := csv.NewReader(strings.NewReader(strings.Join(lines[header:], "\n")))
	r.Comma = ';'
	r.FieldsPerRecord = -1
	records, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("invalid ING export: %w", err)
	}
	col := map[string]int{}
	for i, name := range records[0] {
		if _, seen := col[name]; !seen { // "Währung" appears twice; the first is the balance's
			col[name] = i
		}
	}
	for _, name := range []string{"Buchung", "Auftraggeber/Empfänger", "Buchungstext", "Verwendungszweck", "Betrag"} {
		if _, ok := col[name]; !ok {
			return nil, fmt.Errorf("the ING export has no column %q", name)
		}
	}
	field := func(rec []string, name string) string {
		if i := col[name]; i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}

	var rows []ingCSVRow
	hasInterest := map[string]bool{}
	taxes := map[string]int64{}
	for _, rec := range records[1:] {
		if len(rec) < 2 || field(rec, "Buchung") == "" {
			continue
		}
		amount, err := parseGermanAmount(field(rec, "Betrag"))
		if err != nil {
			return nil, fmt.Errorf("booking of %s: %w", field(rec, "Buchung"), err)
		}
		text := field(rec, "Buchungstext")
		if ingCSVIsSecurities(text) {
			continue
		}
		r := ingCSVRow{date: field(rec, "Buchung"), text: text, amount: amount}
		r.note = strings.TrimSpace(text + " " + field(rec, "Auftraggeber/Empfänger"))
		if purpose := field(rec, "Verwendungszweck"); purpose != "" {
			r.note += " · " + purpose
		}
		if ingCSVIsInterest(r) {
			hasInterest[r.date] = true
		}
		rows = append(rows, r)
	}
	// The taxes withheld at a closing stand on rows of their own, the
	// second account holder's apart; they fold into that day's interest,
	// as the PDF statement does.
	for _, r := range rows {
		if ingKontoTaxLabel(r.text) && hasInterest[r.date] {
			taxes[r.date] += -r.amount
		}
	}

	var out []StagedTransaction
	folded := map[string]bool{}
	for _, r := range rows {
		if ingKontoTaxLabel(r.text) && hasInterest[r.date] {
			continue
		}
		t, err := ingDate(r.date)
		if err != nil {
			return nil, err
		}
		tx := StagedTransaction{Time: t, CashDelta: r.amount, Currency: "EUR", SettlementIBAN: iban, Note: r.note}
		switch {
		case ingCSVIsInterest(r):
			tx.Type = "INTEREST"
			if !folded[r.date] {
				tx.Taxes = taxes[r.date]
				tx.CashDelta -= tx.Taxes
				folded[r.date] = true
			}
		case r.text == "Abschluss" && r.amount < 0,
			strings.Contains(r.text, "Entgelt"), strings.Contains(r.text, "Gebühr"):
			tx.Type = "ACCOUNT_FEES"
		case ingKontoTaxLabel(r.text):
			// A tax row with no closing that day: a correction, which can
			// net to a charge as easily as a refund.
			tx.Type = "TAX_REFUND"
		case r.amount < 0:
			tx.Type = "WITHDRAW_CASH"
		default:
			tx.Type = "DEPOSIT_CASH"
		}
		out = append(out, tx)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no account bookings in the ING export, only securities rows")
	}
	return out, nil
}

// ingCSVRow is one booking of the export, securities rows left out.
type ingCSVRow struct {
	date, text, note string
	amount           int64
}

// ingCSVIsSecurities is a securities settlement row: a trade or a payout,
// which the depot's documents book with their fees and taxes.
func ingCSVIsSecurities(text string) bool {
	compact := strings.ReplaceAll(text, " ", "")
	return strings.HasPrefix(text, "Wertpapier") || strings.HasPrefix(compact, "Zins/DividendeWP")
}

// ingCSVIsInterest is the quarterly closing's interest, or another row
// that names interest coming in.
func ingCSVIsInterest(r ingCSVRow) bool {
	return r.amount > 0 && (r.text == "Abschluss" || strings.Contains(r.text, "Zins"))
}

// parseGermanAmount reads "1.234,56" or "-0,08" into minor units.
func parseGermanAmount(s string) (int64, error) {
	return parseDecimal(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(s), ".", ""), ",", "."))
}

// latin1ToUTF8 turns ISO-8859-1 text, as ING's export is encoded, into
// UTF-8; text that is valid UTF-8 already is returned as it is.
func latin1ToUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + len(s)/8)
	for i := 0; i < len(s); i++ {
		b.WriteRune(rune(s[i]))
	}
	return b.String()
}
