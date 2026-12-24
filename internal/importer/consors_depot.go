package importer

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/oxisto/money-gopher/internal/persistence"
)

// Consorsbank's depot documents: an Orderabrechnung per trade, a
// Dividenden-, Zins- or Ertragsgutschrift per payout, and a monthly
// Kontoauszug of the Verrechnungskonto the depot settles against. Trades
// name the Verrechnungskonto by its account number only; the IBAN is
// derived from it, since Consorsbank has one Bankleitzahl, and the number
// is offered as a hint for the review as well.
const consorsBLZ = "76030080"

var (
	// The order line: "KAUF  AM 15.03.2024 UM 09:31:59  SPARPLAN  NR. …"; a
	// subscription is a "KAUF ZEICHNUNG", a takeover's cash settlement a
	// "VERKAUF KAPITALMAßN." without a time of day.
	consorsOrder = regexp.MustCompile(`(?m)^\s*(KAUF|VERKAUF)(?:\s+[A-ZÄÖÜß.]+)?\s+AM\s+(\d{2}\.\d{2}\.\d{4})(?:\s+UM\s+[\d:]+)?\s+(.+?)\s+NR\.`)
	// The security line under "Bezeichnung  WKN  ISIN": name, WKN, ISIN.
	consorsSecurity = regexp.MustCompile(`(?m)^\s*(\S.*?)\s{2,}(\S+)\s{2,}([A-Z]{2}[A-Z0-9]{9}\d)\s*$`)
	consorsUnits    = regexp.MustCompile(`(?m)^\s*ST\s+(\d[\d.]*,\d+)\s*$`)
	// A bond's units are a face value in its currency: "USD  10.000,00000  Letzte Fälligkeit  10.06.2025".
	consorsNominal = regexp.MustCompile(`(?m)^\s*([A-Z]{3})\s+(\d[\d.]*,\d+)\s+Letzte Fälligkeit`)
	// The price per unit in a currency, or in percent of the face value for a bond.
	consorsPrice = regexp.MustCompile(`Preis pro Anteil\s+(\d[\d.]*,\d+)\s+(%|[A-Z]{3})`)
	// "Devisenkurs  1,121300 EUR / USD": one euro in the foreign currency.
	consorsFx          = regexp.MustCompile(`Devisenkurs\s+(\d[\d.]*,\d+)\s+EUR / ([A-Z]{3})`)
	consorsKurswertEUR = regexp.MustCompile(`(?m)^\s*Kurswert in EUR\s+(\d[\d.]*,\d{2})\s+EUR\s*$`)
	consorsSubtotal    = regexp.MustCompile(`(?m)^\s*Zwischensumme\s+(\d[\d.]*,\d{2})\s+EUR\s*$`)
	consorsFee         = regexp.MustCompile(`(?m)^\s*(?:abzgl\.\s+)?(?:Provision|Handelsplatzkosten|Grundgebühr|Börsenplatzgebühr|Transaktionsentgelt|Eig\. Spesen|Fremde Spesen|Courtage|Maklercourtage)\s+(\d[\d.]*,\d{2})\s+EUR\s*$`)
	// A tax line: "abzgl. Kapitalertragsteuer  24,51 % von  10,00 EUR  2,45 EUR";
	// a sale spells it "Kapitalertragssteuer" and drops the "von".
	consorsTax    = regexp.MustCompile(`(?m)^\s*(?:abzgl\.\s+)?(?:Kapitalertrags?steuer|Solidaritätszuschlag|Kirchensteuer)\s+.*?(\d[\d.]*,\d{2})\s+EUR\s*$`)
	consorsSettle = regexp.MustCompile(`(?m)^\s*(zulasten|zugunsten)\s+Konto-Nr\.\s+(\d+)\s+(\d[\d.]*,\d{2})\s+EUR\s*$`)

	consorsHolding = regexp.MustCompile(`(?m)^\s*(\d[\d.]*(?:,\d+)?)\s+Stück\s*$`)
	consorsValuta  = regexp.MustCompile(`Valuta\s+(\d{2}\.\d{2}\.\d{4})`)
	// "Netto zugunsten  IBAN DE00 1234 5678 9012 3456 78  7,23 EUR"; a Storno
	// takes the payout back, "Netto zulasten".
	consorsNet = regexp.MustCompile(`(?m)^\s*Netto (zugunsten|zulasten)\s+IBAN\s+([A-Z]{2}[\d ]+?)\s{2,}(\d[\d.]*,\d{2})\s+EUR\s*$`)

	// A statement row: text, booking date, posting number, value date,
	// amount with its sign after it.
	consorsStatementRow  = regexp.MustCompile(`^\s*(\S.*?)\s{2,}(\d{2}\.\d{2}\.)\s+\d{4}\s+(\d{2}\.\d{2}\.)\s+(\d[\d.]*,\d{2})([+-])\s*$`)
	consorsStatementDate = regexp.MustCompile(`(?m)^\s*Datum\s+(\d{2}\.\d{2}\.\d{2})\s+Bankleitzahl`)
	consorsStatementIBAN = regexp.MustCompile(`(?m)^\s*IBAN\s+([A-Z]{2}\d{20})\s*$`)
	// The closing items of a quarter: "SUMME DER ABSCHLUSSPOSTEN  3,66 S",
	// S for a debit (overdraft interest), H for a credit.
	consorsClosingSum  = regexp.MustCompile(`SUMME DER ABSCHLUSSPOSTEN\s+(\d[\d.]*,\d{2})\s*([SH])`)
	consorsClosingDate = regexp.MustCompile(`RECHNUNGSABSCHLUSSSALDO\s+PER\s+(\d{2}\.\d{2}\.\d{4})`)
	// An item of the closing: "15,50000 % UEBERZIEHUNGSZINSEN  02.07.24-17.09.24  3,66 S".
	consorsClosingItem = regexp.MustCompile(`(?m)^\s*(?:[\d,]+\s*%\s+)?([A-ZÄÖÜ]+(?:\s[A-ZÄÖÜ]+)*)\s+\d{2}\.\d{2}\.\d{2}-\d{2}\.\d{2}\.\d{2}\s+\d[\d.]*,\d{2}\s*[SH]\s*$`)
	// The bank's reference lines under a row: a UUID, a BIC with the
	// counterparty's IBAN, a posting reference.
	consorsNoise = regexp.MustCompile(`^(?:[0-9A-F]{8}-[0-9A-F]{4}-|<[A-Z0-9]+>\s|\d{10}/\d+)`)
)

// consorsIsTrade, consorsIsPayout and consorsIsStatement are the
// fingerprints of the depot documents; consorsIsNotice those that move
// no money.
func consorsIsTrade(text string) bool  { return strings.Contains(text, "ORDERABRECHNUNG") }
func consorsIsPayout(text string) bool { return consorsPayoutKind(text) != "" }
func consorsIsStatement(text string) bool {
	return strings.Contains(text, "Verrechnungskonto") && strings.Contains(text, "Text/Verwendungszweck")
}
func consorsIsNotice(text string) bool {
	return strings.Contains(text, "ABSCHLUSS FÜR KONTO") || strings.Contains(text, "Aktuelle Zinssätze")
}

// consorsPayoutKind is the heading of a payout document, or empty.
func consorsPayoutKind(text string) string {
	for _, kind := range []string{"Dividendengutschrift", "Zinsgutschrift", "Ertragsgutschrift"} {
		if strings.Contains(text, kind) {
			return kind
		}
	}
	return ""
}

// consorsIBAN derives the IBAN of a Consorsbank account from its number:
// the check digits are 98 minus the remainder of the BBAN followed by
// the country code and "00", taken as a number, modulo 97.
func consorsIBAN(account string) string {
	account = fmt.Sprintf("%010s", account)
	digits := consorsBLZ + account + "131400" // D = 13, E = 14
	rem := 0
	for _, d := range digits {
		rem = (rem*10 + int(d-'0')) % 97
	}
	return fmt.Sprintf("DE%02d%s%s", 98-rem, consorsBLZ, account)
}

// consorsSecurityName is the security as the document names it, with
// the layout's column gaps closed.
func consorsSecurityName(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// consorsParseTrade reads an Orderabrechnung: a purchase, often a
// Sparplan instalment of a fraction of a share, or a sale. A bond is
// bought by face value at a price in percent, like on ING: the units
// become face value / 100 and the price the percentage, so that units
// times price is the Kurswert. A foreign security is priced in its own
// currency with the bank's rate; the euro figures printed are trusted
// over recomputing them, and a bond's accrued interest is the difference
// between the Zwischensumme and the Kurswert in euros, in Fees.
func consorsParseTrade(text string) (StagedTransaction, error) {
	m := consorsOrder.FindStringSubmatch(text)
	if m == nil {
		return StagedTransaction{}, fmt.Errorf("could not find the order line")
	}
	txType := "BUY"
	if m[1] == "VERKAUF" {
		txType = "SELL"
	}
	t, err := ingDate(m[2])
	if err != nil {
		return StagedTransaction{}, err
	}

	sec := consorsSecurity.FindStringSubmatch(text)
	if sec == nil {
		return StagedTransaction{}, fmt.Errorf("could not find the security line")
	}

	var (
		units       float64
		isBond      bool
		priceCurr   = "EUR"
		nominalCurr string
		fxRate      persistence.Decimal
	)
	if u := consorsUnits.FindStringSubmatch(text); u != nil {
		if units, err = ingFloat(u[1]); err != nil {
			return StagedTransaction{}, fmt.Errorf("units: %w", err)
		}
	} else if n := consorsNominal.FindStringSubmatch(text); n != nil {
		if units, err = ingFloat(n[2]); err != nil {
			return StagedTransaction{}, fmt.Errorf("units: %w", err)
		}
		units /= 100
		isBond = true
		nominalCurr = n[1]
	} else {
		return StagedTransaction{}, fmt.Errorf("could not find the units")
	}

	p := consorsPrice.FindStringSubmatch(text)
	if p == nil {
		return StagedTransaction{}, fmt.Errorf("could not find Preis pro Anteil")
	}
	price, err := ingDecimal(p[1])
	if err != nil {
		return StagedTransaction{}, fmt.Errorf("price: %w", err)
	}
	switch {
	case p[2] == "%" && isBond:
		priceCurr = nominalCurr
	case p[2] == "%":
		return StagedTransaction{}, fmt.Errorf("a price in percent without a face value")
	default:
		priceCurr = p[2]
	}
	if priceCurr != "EUR" {
		fx := consorsFx.FindStringSubmatch(text)
		if fx == nil || fx[2] != priceCurr {
			return StagedTransaction{}, fmt.Errorf("could not find the Devisenkurs for %s", priceCurr)
		}
		if fxRate, err = ingDecimal(fx[1]); err != nil {
			return StagedTransaction{}, fmt.Errorf("fx rate: %w", err)
		}
	}

	var fees int64
	for _, f := range consorsFee.FindAllStringSubmatch(text, -1) {
		v, err := ingMinor(f[1])
		if err != nil {
			return StagedTransaction{}, fmt.Errorf("fees: %w", err)
		}
		fees += v
	}
	// Accrued interest, converted by the bank: what the Zwischensumme
	// holds beyond the Kurswert in euros. Paid on a purchase, received
	// on a sale.
	if k, z := consorsKurswertEUR.FindStringSubmatch(text), consorsSubtotal.FindStringSubmatch(text); k != nil && z != nil {
		kurswert, kerr := ingMinor(k[1])
		subtotal, zerr := ingMinor(z[1])
		if kerr != nil || zerr != nil {
			return StagedTransaction{}, fmt.Errorf("accrued interest: %w", errors.Join(kerr, zerr))
		}
		if accrued := subtotal - kurswert; txType == "SELL" {
			fees -= accrued
		} else {
			fees += accrued
		}
	}
	taxes, err := consorsTaxSum(text)
	if err != nil {
		return StagedTransaction{}, err
	}

	s := consorsSettle.FindStringSubmatch(text)
	if s == nil {
		return StagedTransaction{}, fmt.Errorf("could not find the settlement line")
	}
	total, err := ingMinor(s[3])
	if err != nil {
		return StagedTransaction{}, fmt.Errorf("settlement: %w", err)
	}
	if s[1] == "zulasten" {
		total = -total
	}

	tx := StagedTransaction{
		Type:           txType,
		Time:           t,
		Units:          units,
		Price:          price,
		Fees:           fees,
		Taxes:          taxes,
		CashDelta:      total,
		Currency:       "EUR",
		SecurityHint:   consorsSecurityName(sec[1]),
		ISIN:           sec[3],
		SecurityKind:   ingSecurityKind(sec[1], isBond),
		SettlementIBAN: consorsIBAN(s[2]),
		AccountHint:    "Verrechnungskonto " + s[2],
	}
	if priceCurr != "EUR" {
		tx.PriceCurrency = priceCurr
		tx.FxRate = fxRate
	}
	return tx, nil
}

// consorsParsePayout reads a Dividenden-, Zins- or Ertragsgutschrift. A
// foreign payout is converted by the bank; the net in euros is what
// arrives. The taxes are the German ones, as the ING parser counts them;
// the foreign withholding is left out on both for now. A Storno, issued
// when the payout is reclassified for tax and followed by a
// Neuabrechnung, takes the net back and refunds the taxes.
func consorsParsePayout(text string) (StagedTransaction, error) {
	sec := consorsSecurity.FindStringSubmatch(text)
	if sec == nil {
		return StagedTransaction{}, fmt.Errorf("could not find the security line")
	}

	// A bond states the holding as a face value in a currency, not in
	// Stück: the units stay 0.
	var units float64
	if h := consorsHolding.FindStringSubmatch(text); h != nil {
		var err error
		if units, err = ingFloat(h[1]); err != nil {
			return StagedTransaction{}, fmt.Errorf("units: %w", err)
		}
	}

	v := consorsValuta.FindStringSubmatch(text)
	if v == nil {
		return StagedTransaction{}, fmt.Errorf("could not find Valuta")
	}
	t, err := ingDate(v[1])
	if err != nil {
		return StagedTransaction{}, err
	}

	n := consorsNet.FindStringSubmatch(text)
	if n == nil {
		return StagedTransaction{}, fmt.Errorf("could not find Netto zugunsten")
	}
	net, err := ingMinor(n[3])
	if err != nil {
		return StagedTransaction{}, fmt.Errorf("net: %w", err)
	}

	taxes, err := consorsTaxSum(text)
	if err != nil {
		return StagedTransaction{}, err
	}
	note := ""
	if n[1] == "zulasten" {
		net, taxes = -net, -taxes
		note = "Storno"
	}

	return StagedTransaction{
		Type:           "DIVIDEND",
		Time:           t,
		Units:          units,
		CashDelta:      net,
		Taxes:          taxes,
		Currency:       "EUR",
		SecurityHint:   consorsSecurityName(sec[1]),
		ISIN:           sec[3],
		SecurityKind:   ingSecurityKind(sec[1], consorsPayoutKind(text) == "Zinsgutschrift"),
		SettlementIBAN: strings.ReplaceAll(n[2], " ", ""),
		Note:           note,
	}, nil
}

// consorsTaxSum adds up the German taxes deducted on the document.
func consorsTaxSum(text string) (int64, error) {
	var total int64
	for _, m := range consorsTax.FindAllStringSubmatch(text, -1) {
		v, err := ingMinor(m[1])
		if err != nil {
			return 0, fmt.Errorf("taxes: %w", err)
		}
		total += v
	}
	return total, nil
}

// consorsParseStatement reads a monthly Kontoauszug of the
// Verrechnungskonto. Settlements of trades ("EFFEKTEN") and payouts
// ("ZINS/DIVID.") are left out, their own documents carry them with the
// detail the statement lacks; transfers and the bank's retroactive tax
// adjustments ("Nachtr. Verlustverrechnung") are the rows that count.
// Rows carry no year: it is the statement's, or the one before for a
// December row on a January statement.
func consorsParseStatement(text string) ([]StagedTransaction, error) {
	d := consorsStatementDate.FindStringSubmatch(text)
	if d == nil {
		return nil, fmt.Errorf("could not find the statement date")
	}
	statement, err := time.Parse("02.01.06", d[1])
	if err != nil {
		return nil, fmt.Errorf("statement date: %w", err)
	}
	iban := ""
	if m := consorsStatementIBAN.FindStringSubmatch(text); m != nil {
		iban = m[1]
	}

	lines := strings.Split(text, "\n")
	var out []StagedTransaction
	for i, line := range lines {
		m := consorsStatementRow.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		head := strings.TrimSpace(m[1])
		if strings.HasPrefix(head, "ZINS/DIVID.") || strings.HasPrefix(head, "EFFEKTEN") {
			continue
		}

		t, err := consorsRowDate(m[2], statement)
		if err != nil {
			return nil, err
		}
		amount, err := ingMinor(m[4])
		if err != nil {
			return nil, fmt.Errorf("amount in row dated %s: %w", m[2], err)
		}
		if m[5] == "-" {
			amount = -amount
		}

		var details []string
		for j := i + 1; j < len(lines); j++ {
			s := strings.TrimSpace(lines[j])
			if s == "" || strings.HasPrefix(s, "***") || consorsStatementRow.MatchString(lines[j]) {
				break
			}
			if consorsNoise.MatchString(s) {
				continue
			}
			details = append(details, strings.Join(strings.Fields(s), " "))
		}

		txType := "DEPOSIT_CASH"
		if amount < 0 {
			txType = "WITHDRAW_CASH"
		}
		switch {
		case strings.HasPrefix(head, "KAPST"), strings.HasPrefix(head, "SOLZ"), strings.HasPrefix(head, "KIST"):
			txType = "TAX_REFUND"
		case strings.Contains(head, "ZINS"):
			txType = "INTEREST"
		case strings.Contains(head, "GEBUEHR"), strings.Contains(head, "ENTGELT"):
			txType = "ACCOUNT_FEES"
		}

		sender, purpose := "", ""
		if len(details) > 0 {
			sender = details[0]
			purpose = strings.Join(details[1:], " ")
		}
		out = append(out, StagedTransaction{
			Type:           txType,
			Time:           t,
			CashDelta:      amount,
			Currency:       "EUR",
			SettlementIBAN: iban,
			Note:           consorsNote(head, sender, purpose),
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("only settlements on this Kontoauszug: %w", ErrSkipped)
	}
	return out, nil
}

// consorsRowDate completes a "DD.MM." row date with the statement's
// year, or the year before when the month lies after the statement's.
func consorsRowDate(s string, statement time.Time) (time.Time, error) {
	parts := strings.Split(strings.TrimSuffix(s, "."), ".")
	if len(parts) != 2 {
		return time.Time{}, fmt.Errorf("invalid row date %q", s)
	}
	day, err := strconv.Atoi(parts[0])
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid row date %q", s)
	}
	month, err := strconv.Atoi(parts[1])
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid row date %q", s)
	}
	year := statement.Year()
	if time.Month(month) > statement.Month() {
		year--
	}
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC), nil
}

// consorsParseNotice handles the quarterly Kontoabschluss and
// Zinsinformation. A closing whose items sum to zero moves no money and
// is skipped, like the rate notice; one with items is the quarter's
// interest: credited (H) it is INTEREST, charged (S) for an overdraft it
// is a cost of the account, ACCOUNT_FEES, since the books take interest
// on a cash account only as income.
func consorsParseNotice(text string) ([]StagedTransaction, error) {
	m := consorsClosingSum.FindStringSubmatch(text)
	if m == nil {
		return nil, fmt.Errorf("zinsinformation: %w", ErrSkipped)
	}
	sum, err := ingMinor(m[1])
	if err != nil {
		return nil, fmt.Errorf("closing sum: %w", err)
	}
	if sum == 0 {
		return nil, fmt.Errorf("kontoabschluss without closing items: %w", ErrSkipped)
	}
	txType := "INTEREST"
	if m[2] == "S" {
		sum = -sum
		txType = "ACCOUNT_FEES"
	}

	d := consorsClosingDate.FindStringSubmatch(text)
	if d == nil {
		return nil, fmt.Errorf("could not find the closing date")
	}
	t, err := ingDate(d[1])
	if err != nil {
		return nil, err
	}
	iban := ""
	if im := consorsStatementIBAN.FindStringSubmatch(text); im != nil {
		iban = im[1]
	}

	var items []string
	for _, item := range consorsClosingItem.FindAllStringSubmatch(text, -1) {
		items = append(items, strings.ToLower(item[1]))
	}
	note := "Kontoabschluss"
	if len(items) > 0 {
		note += " · " + strings.Join(items, ", ")
	}
	return []StagedTransaction{{
		Type:           txType,
		Time:           t,
		CashDelta:      sum,
		Currency:       "EUR",
		SettlementIBAN: iban,
		Note:           note,
	}}, nil
}
