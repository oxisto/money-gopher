package importer

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Allianz has no statement for its ParkDepot, a savings contract; what
// the customer can get is a browser print of the contract page, "Meine
// Vertragsdetails". It lists one row per movement, newest first: a
// payment in ("Einzahlung" for the first, "Zuzahlung" after that), a
// payment out ("Auszahlung"), and each quarter's interest as a block
// that names the net amount and the rate, then the gross amount and the
// taxes withheld. A provisional block ("vrsl. Zinsbetrag") announces the
// running quarter's interest before it is credited and is skipped. The
// print carries the contract number but no IBAN, so rows are tagged
// "ParkDepot <contract number>" for the review to match against the
// account's reference.
type Allianz struct{}

func (Allianz) Name() string { return "allianz" }

// Matches recognises the print by its page title, or, where the browser
// printed none (a print of the page's blob: view), by the allianz.de
// address in the footer or an Allianz contract number.
func (Allianz) Matches(text string) bool {
	if !strings.Contains(text, "ParkDepot") {
		return false
	}
	return strings.Contains(text, "Meine Vertragsdetails | Allianz") ||
		strings.Contains(text, "www.allianz.de/") ||
		allianzContractAL.MatchString(text)
}

var (
	allianzContract   = regexp.MustCompile(`Vertragsnummer:\s*(\S+)`)
	allianzContractAL = regexp.MustCompile(`Vertragsnummer:\s*AL-\d+`)
	allianzPayment    = regexp.MustCompile(`^(\d{2}\.\d{2}\.\d{4})\s+(Einzahlung|Zuzahlung|Auszahlung)\s+([+-])\s*([\d.]+,\d{2})\s*€$`)
	allianzInterest   = regexp.MustCompile(`^(vrsl\. )?Zinsbetrag \(bei einem Zinssatz von$`)
	allianzNet        = regexp.MustCompile(`^(\d{2}\.\d{2}\.\d{4})\s+\+\s*([\d.]+,\d{2})\s*€$`)
	allianzRate       = regexp.MustCompile(`^([\d,]+)\s*%\)$`)
	allianzGross      = regexp.MustCompile(`^Zinsbetrag \(Brutto\)\s+\+\s*([\d.]+,\d{2})\s*€$`)
)

func (Allianz) Parse(text string) ([]StagedTransaction, error) {
	var lines []string
	for _, raw := range strings.Split(text, "\n") {
		l := strings.TrimSpace(raw)
		if l == "" || strings.HasPrefix(l, "blob:") || strings.HasPrefix(l, "Meine Vertragsdetails") {
			continue
		}
		lines = append(lines, l)
	}

	hint := ""
	if m := allianzContract.FindStringSubmatch(text); m != nil {
		hint = "ParkDepot " + m[1]
	}

	var out []StagedTransaction
	for i := 0; i < len(lines); i++ {
		if m := allianzPayment.FindStringSubmatch(lines[i]); m != nil {
			t, err := ingDate(m[1])
			if err != nil {
				return nil, err
			}
			amount, err := ingMinor(m[4])
			if err != nil {
				return nil, fmt.Errorf("%s: %w", m[2], err)
			}
			txType := "DEPOSIT_CASH"
			if m[3] == "-" {
				amount, txType = -amount, "WITHDRAW_CASH"
			}
			out = append(out, StagedTransaction{Type: txType, Time: t, CashDelta: amount, Currency: "EUR", AccountHint: hint, Note: m[2]})
			continue
		}

		m := allianzInterest.FindStringSubmatch(lines[i])
		if m == nil || i+1 >= len(lines) {
			continue
		}
		n := allianzNet.FindStringSubmatch(lines[i+1])
		if n == nil {
			return nil, fmt.Errorf("interest block without its amount line after %q", lines[i])
		}
		if m[1] != "" {
			continue // provisional: not credited yet
		}
		t, err := ingDate(n[1])
		if err != nil {
			return nil, err
		}
		net, err := ingMinor(n[2])
		if err != nil {
			return nil, fmt.Errorf("interest: %w", err)
		}
		note := "Zinsbetrag"
		if i+2 < len(lines) {
			if r := allianzRate.FindStringSubmatch(lines[i+2]); r != nil {
				note = "Zinsbetrag bei " + r[1] + " %"
			}
		}
		// The taxes are what separates gross from net; the tax lines
		// themselves can repeat where a page break falls between them.
		var taxes int64
		for j := i + 2; j < len(lines) && j < i+10; j++ {
			if g := allianzGross.FindStringSubmatch(lines[j]); g != nil {
				gross, err := ingMinor(g[1])
				if err != nil {
					return nil, fmt.Errorf("gross interest: %w", err)
				}
				taxes = gross - net
				break
			}
		}
		out = append(out, StagedTransaction{Type: "INTEREST", Time: t, CashDelta: net, Taxes: taxes, Currency: "EUR", AccountHint: hint, Note: note})
		i++
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no movements found in the contract print")
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out, nil
}
