package importer

import (
	"fmt"
	"regexp"
	"strings"
)

// Sparkasse parses the Kontoauszug of a Sparkasse current account (seen
// for a Girokonto of the Sparkasse Freising Moosburg; the layout is the
// Finanzgruppe's): booking date, the booking text, the signed amount, and
// the other party and purpose on the indented lines below.
type Sparkasse struct{}

func (Sparkasse) Name() string { return "sparkasse" }

var (
	sparkasseStatement = regexp.MustCompile(`(?m)^\s*Kontoauszug \d+/\d{4}\s`)
	sparkasseTable     = regexp.MustCompile(`(?m)^\s*Datum\s+Erläuterung\s+Betrag EUR\s*$`)
	// "Girokonto 12345678, DE00 1234 5678 9012 3456 78": the account itself.
	sparkasseIBAN = regexp.MustCompile(`(?m)^\s*\S.*?\d+, (DE\d{2}(?: ?\d{4}){4} ?\d{2})`)
	// A booking: date, booking text, then the amount after a wide gap.
	sparkasseRow = regexp.MustCompile(`^\s{0,6}(\d{2}\.\d{2}\.\d{4})\s+(\S.*?)\s{2,}(-?[\d.]+,\d{2})\s*$`)
)

func (Sparkasse) Matches(text string) bool {
	return strings.Contains(text, "Sparkasse") &&
		sparkasseStatement.MatchString(text) &&
		sparkasseTable.MatchString(text)
}

func (Sparkasse) Parse(text string) ([]StagedTransaction, error) {
	iban := ""
	if m := sparkasseIBAN.FindStringSubmatch(text); m != nil {
		iban = strings.ReplaceAll(m[1], " ", "")
	}

	var out []StagedTransaction
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		m := sparkasseRow.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		// The other party and the purpose: the indented lines below, up
		// to a gap, the next booking or the closing balance.
		var details []string
		for i+1 < len(lines) {
			next := lines[i+1]
			if strings.TrimSpace(next) == "" || sparkasseRow.MatchString(next) ||
				strings.Contains(next, "Kontostand") || len(next)-len(strings.TrimLeft(next, " ")) < 10 {
				break
			}
			details = append(details, strings.Join(strings.Fields(next), " "))
			i++
		}

		amount, err := parseGermanAmount(m[3])
		if err != nil {
			return nil, fmt.Errorf("booking of %s: %w", m[1], err)
		}
		if amount == 0 {
			continue // a quarterly closing with nothing to settle
		}
		t, err := ingDate(m[1])
		if err != nil {
			return nil, err
		}
		label := strings.Join(strings.Fields(m[2]), " ")
		note := label
		if d := strings.Join(details, " "); d != "" {
			note += " · " + d
		}
		tx := StagedTransaction{Time: t, CashDelta: amount, Currency: "EUR", SettlementIBAN: iban, Note: note}
		lower := strings.ToLower(label)
		switch {
		case strings.HasPrefix(label, "Abrechnung") && amount > 0, strings.Contains(lower, "zins"):
			tx.Type = "INTEREST"
		case strings.HasPrefix(label, "Abrechnung"),
			strings.Contains(lower, "entgelt") && !strings.Contains(lower, "entgeltfr"),
			strings.Contains(lower, "gebühr"):
			tx.Type = "ACCOUNT_FEES"
		case amount < 0:
			tx.Type = "WITHDRAW_CASH"
		default:
			tx.Type = "DEPOSIT_CASH"
		}
		out = append(out, tx)
	}
	return out, nil
}
