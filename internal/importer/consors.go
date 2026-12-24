package importer

import (
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strings"
)

// Consorsbank's Umsatzübersicht is the CSV export of one cash account
// (a Tagesgeld or Giro). A header block names the account number and the
// current balance; "Kontoumsätze" starts the rows, one per booking, with
// the counterparty, its IBAN and BIC, the booking type and the purpose.
// The export never carries the account's own IBAN, so the rows are tagged
// with "Tagesgeld <account number>" and the review matches that number
// against the accounts' stored reference.
//
// Interest closes a quarter as an "Abschluss" row with its withholding
// tax as a same-day "Steuer" row; the tax is folded into the interest
// row's Taxes, as the ING statement does.
type Consors struct{}

func (Consors) Name() string { return "consors" }

func (Consors) Matches(text string) bool {
	if consorsIsUmsatz(text) {
		return true
	}
	return strings.Contains(text, "Consorsbank") &&
		(consorsIsTrade(text) || consorsIsPayout(text) || consorsIsStatement(text) || consorsIsNotice(text))
}

// consorsIsUmsatz is the fingerprint of the Umsatzübersicht CSV.
func consorsIsUmsatz(text string) bool {
	text = strings.TrimLeft(text, "\uFEFF\r\n ")
	return strings.HasPrefix(text, "Allgemeine Informationen") && strings.Contains(text, "Kontoumsätze")
}

// Parse tells the documents apart: the CSV of a cash account, and the
// depot's trades, payouts, statements and notices (consors_depot.go).
func (Consors) Parse(text string) ([]StagedTransaction, error) {
	switch {
	case consorsIsUmsatz(text):
		return consorsParseUmsatz(text)
	case consorsIsTrade(text):
		tx, err := consorsParseTrade(text)
		if err != nil {
			return nil, err
		}
		return []StagedTransaction{tx}, nil
	case consorsIsPayout(text):
		tx, err := consorsParsePayout(text)
		if err != nil {
			return nil, err
		}
		return []StagedTransaction{tx}, nil
	case consorsIsStatement(text):
		return consorsParseStatement(text)
	case consorsIsNotice(text):
		return consorsParseNotice(text)
	}
	return nil, fmt.Errorf("unknown Consorsbank document")
}

// consorsParseUmsatz reads the Umsatzübersicht CSV.
func consorsParseUmsatz(text string) ([]StagedTransaction, error) {
	lines := strings.Split(strings.ReplaceAll(strings.TrimPrefix(text, "\uFEFF"), "\r\n", "\n"), "\n")

	hint := ""
	start := -1
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "Konto;Inhaber;") && i+1 < len(lines):
			if number, _, ok := strings.Cut(lines[i+1], ";"); ok && strings.TrimSpace(number) != "" {
				hint = "Tagesgeld " + strings.TrimSpace(number)
			}
		case strings.HasPrefix(strings.TrimSpace(line), "Buchung ;Valuta;") || strings.HasPrefix(line, "Buchung;Valuta;"):
			start = i + 1
		}
	}
	if start < 0 {
		return nil, fmt.Errorf("no Kontoumsätze table found")
	}

	type row struct {
		dateStr, sender, text, purpose string
		amount                         int64
	}
	r := csv.NewReader(strings.NewReader(strings.Join(lines[start:], "\n")))
	r.Comma = ';'
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	var rows []row
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(rec) < 8 || strings.TrimSpace(rec[0]) == "" {
			continue
		}
		amount, err := ingMinor(strings.TrimSpace(rec[7]))
		if err != nil {
			return nil, fmt.Errorf("amount in row dated %s: %w", rec[0], err)
		}
		rows = append(rows, row{
			dateStr: strings.TrimSpace(rec[0]),
			sender:  consorsField(rec[2]),
			text:    strings.TrimSpace(rec[5]),
			purpose: consorsField(rec[6]),
			amount:  amount,
		})
	}

	// The export lists the newest booking first; the books read oldest
	// first, and the document takes its date from the first row.
	sort.SliceStable(rows, func(i, j int) bool {
		a, aerr := ingDate(rows[i].dateStr)
		b, berr := ingDate(rows[j].dateStr)
		return aerr == nil && berr == nil && a.Before(b)
	})

	hasInterest := map[string]bool{}
	for _, r := range rows {
		if r.text == "Abschluss" {
			hasInterest[r.dateStr] = true
		}
	}
	taxByDate := map[string]int64{}
	consumed := make([]bool, len(rows))
	for i, r := range rows {
		if r.text == "Steuer" && hasInterest[r.dateStr] {
			taxByDate[r.dateStr] += -r.amount
			consumed[i] = true
		}
	}

	var out []StagedTransaction
	folded := map[string]bool{}
	for i, r := range rows {
		if consumed[i] {
			continue
		}
		t, err := ingDate(r.dateStr)
		if err != nil {
			return nil, fmt.Errorf("date in row: %w", err)
		}

		txType := "DEPOSIT_CASH"
		if r.amount < 0 {
			txType = "WITHDRAW_CASH"
		}
		switch {
		case r.text == "Abschluss":
			txType = "INTEREST"
		case r.text == "Steuer":
			txType = "TAX_REFUND"
		case strings.Contains(r.text, "Gebühr"), strings.Contains(r.text, "Entgelt"):
			txType = "ACCOUNT_FEES"
		}

		amount := r.amount
		var taxes int64
		if txType == "INTEREST" && !folded[r.dateStr] {
			taxes = taxByDate[r.dateStr]
			amount -= taxes
			folded[r.dateStr] = true
		}

		out = append(out, StagedTransaction{
			Type:        txType,
			Time:        t,
			CashDelta:   amount,
			Taxes:       taxes,
			Currency:    "EUR",
			AccountHint: hint,
			Note:        consorsNote(r.text, r.sender, r.purpose),
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no transactions found in Umsatzübersicht")
	}
	return out, nil
}

// consorsField trims a cell and drops the export's "n/a" placeholder.
func consorsField(s string) string {
	s = strings.TrimSpace(s)
	if s == "n/a" {
		return ""
	}
	return s
}

// consorsNote words a row like the ING statement does: the booking type
// and the counterparty, then the purpose after a separator, each part
// only when it says something the others do not.
func consorsNote(text, sender, purpose string) string {
	head := text
	if sender != "" {
		head = text + " " + sender
	}
	if purpose == "" || purpose == text {
		return head
	}
	return head + " · " + purpose
}
