package importer

import (
	"encoding/xml"
	"fmt"
	"strings"
	"time"
)

// CAMT reads the ISO 20022 cash management messages banks hand out for an
// account's bookings: camt.052 (account report), camt.053 (statement) and
// camt.054 (notification), in any version. German online banking offers
// them as "CAMT V2"/"CAMT V8", one file per report.
//
// Each booked entry becomes one transaction on the reported account. Its
// type comes from the bank transaction code where that is unambiguous, and
// from the bank's own wording otherwise; the sign from the credit/debit
// indicator.
type CAMT struct{}

func (CAMT) Name() string { return "camt" }

func (CAMT) Matches(text string) bool {
	return strings.Contains(text, "urn:iso:std:iso:20022:tech:xsd:camt.05") &&
		(strings.Contains(text, "<BkToCstmrAcctRpt") ||
			strings.Contains(text, "<BkToCstmrStmt") ||
			strings.Contains(text, "<BkToCstmrDbtCdtNtfctn"))
}

// The element names are matched without their namespace, so that every
// version of the three messages decodes into the same structs.
type camtDocument struct {
	Reports []camtReport `xml:"BkToCstmrAcctRpt>Rpt"`
	Stmts   []camtReport `xml:"BkToCstmrStmt>Stmt"`
	Notifs  []camtReport `xml:"BkToCstmrDbtCdtNtfctn>Ntfctn"`
}

type camtReport struct {
	IBAN    string      `xml:"Acct>Id>IBAN"`
	Entries []camtEntry `xml:"Ntry"`
}

type camtAmount struct {
	Value    string `xml:",chardata"`
	Currency string `xml:"Ccy,attr"`
}

type camtDate struct {
	Date     string `xml:"Dt"`
	DateTime string `xml:"DtTm"`
}

type camtTxCode struct {
	Domain    string `xml:"Domn>Cd"`
	Family    string `xml:"Domn>Fmly>Cd"`
	SubFamily string `xml:"Domn>Fmly>SubFmlyCd"`
}

type camtEntry struct {
	Amount   camtAmount `xml:"Amt"`
	CdtDbt   string     `xml:"CdtDbtInd"`
	Reversal bool       `xml:"RvslInd"`
	// Sts is a plain code up to camt version 2 and wrapped in Cd from
	// version 8 on.
	Status struct {
		Text string `xml:",chardata"`
		Code string `xml:"Cd"`
	} `xml:"Sts"`
	Booking camtDate   `xml:"BookgDt"`
	Value   camtDate   `xml:"ValDt"`
	TxCode  camtTxCode `xml:"BkTxCd"`
	Info    string     `xml:"AddtlNtryInf"`
	Details []struct {
		Amount camtAmount `xml:"Amt"`
		TxCode camtTxCode `xml:"BkTxCd"`
		// From version 8 on the name sits in Pty; before, directly.
		Debtor     string   `xml:"RltdPties>Dbtr>Pty>Nm"`
		Creditor   string   `xml:"RltdPties>Cdtr>Pty>Nm"`
		DebtorV2   string   `xml:"RltdPties>Dbtr>Nm"`
		CreditorV2 string   `xml:"RltdPties>Cdtr>Nm"`
		Purpose    []string `xml:"RmtInf>Ustrd"`
		Info       string   `xml:"AddtlTxInf"`
	} `xml:"NtryDtls>TxDtls"`
}

func (CAMT) Parse(text string) ([]StagedTransaction, error) {
	var doc camtDocument
	if err := xml.Unmarshal([]byte(strings.TrimLeft(text, "\uFEFF")), &doc); err != nil {
		return nil, fmt.Errorf("invalid camt file: %w", err)
	}

	var out []StagedTransaction
	for _, r := range append(append(doc.Reports, doc.Stmts...), doc.Notifs...) {
		iban := strings.ReplaceAll(strings.TrimSpace(r.IBAN), " ", "")
		for _, e := range r.Entries {
			status := firstNonEmpty(e.Status.Code, e.Status.Text)
			if status != "" && status != "BOOK" {
				continue // pending or informational, not on the account yet
			}
			tx, err := camtTransaction(e)
			if err != nil {
				return nil, err
			}
			tx.SettlementIBAN = iban
			out = append(out, tx)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no booked entries in the camt file")
	}
	return out, nil
}

func camtTransaction(e camtEntry) (StagedTransaction, error) {
	date := e.Booking.Date
	if date == "" && len(e.Booking.DateTime) >= 10 {
		date = e.Booking.DateTime[:10]
	}
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return StagedTransaction{}, fmt.Errorf("entry with booking date %q: %w", date, err)
	}
	amount, err := parseDecimal(e.Amount.Value)
	if err != nil {
		return StagedTransaction{}, err
	}
	if e.CdtDbt == "DBIT" {
		amount = -amount
	}
	currency := e.Amount.Currency
	if currency == "" {
		currency = "EUR"
	}

	code := e.TxCode
	var name string
	var purpose []string
	var txInfo string
	if len(e.Details) == 1 {
		d := e.Details[0]
		if code.Domain == "" {
			code = d.TxCode
		}
		// The other side: who paid for a credit, who was paid for a debit.
		if e.CdtDbt == "CRDT" {
			name = firstNonEmpty(d.Debtor, d.DebtorV2)
		} else {
			name = firstNonEmpty(d.Creditor, d.CreditorV2)
		}
		purpose = d.Purpose
		txInfo = d.Info
	} else if code.Domain == "" && len(e.Details) > 0 {
		code = e.Details[0].TxCode
	}

	info := strings.TrimSpace(e.Info)
	note := strings.TrimSpace(camtLabel(info) + " " + strings.TrimSpace(name))
	if p := strings.TrimSpace(strings.Join(purpose, " ")); p != "" {
		note = strings.TrimSpace(note + " · " + p)
		note = strings.TrimPrefix(note, "· ")
	}

	tx := StagedTransaction{Time: t, CashDelta: amount, Currency: currency, Note: note}
	words := strings.ToLower(info + " " + txInfo)
	switch {
	case code.SubFamily == "INTR" || strings.Contains(words, "zins"):
		tx.Type = "INTEREST"
	case code.SubFamily == "CHRG" || code.SubFamily == "FEES" || code.SubFamily == "COMM" ||
		strings.Contains(words, "entgelt") || strings.Contains(words, "gebühr"):
		tx.Type = "ACCOUNT_FEES"
	case code.Family == "TAXE" || code.SubFamily == "TAXE" || strings.Contains(words, "steuer"):
		tx.Type = "TAX_REFUND"
	case amount < 0:
		tx.Type = "WITHDRAW_CASH"
	default:
		tx.Type = "DEPOSIT_CASH"
	}
	return tx, nil
}

// camtLabel turns the bank's capitalised booking text ("DARLEHENSZINSEN",
// "ECHTZEIT-GUTSCHRIFT") into the casing the other statements use.
func camtLabel(s string) string {
	if s == "" || strings.ToUpper(s) != s {
		return s
	}
	lower := []rune(strings.ToLower(s))
	upper := true
	for i, r := range lower {
		if upper {
			lower[i] = []rune(strings.ToUpper(string(r)))[0]
		}
		upper = r == ' ' || r == '-' || r == '/'
	}
	return string(lower)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
