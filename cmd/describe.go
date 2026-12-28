package cmd

import (
	"context"
	"fmt"
	"time"

	rail0 "github.com/commercelayer/rail0-go"
	"github.com/rail0/cli/internal/ui"
)

// The readable view of one payment and of one transaction (ui.Record): what a person
// opens them for, instead of the forty fields the gateway returns. Built only when a
// terminal shows it. It reads the token and chain catalogues for the names and the
// explorer link: public, and at most one request each per command, like the tables.

func init() { ui.SetDescriber(describeResult) }

func describeResult(v any) *ui.Record {
	ctx := context.Background()
	switch r := v.(type) {
	case *rail0.Payment:
		if r != nil {
			return describePayment(ctx, r)
		}
	case *paymentView:
		if r != nil && r.Payment != nil {
			return describePayment(ctx, r.Payment)
		}
	case *rail0.Transaction:
		if r != nil {
			return describeTransaction(r, "", 0)
		}
	case *transactionView:
		if r != nil && r.Transaction != nil {
			return describeTransaction(r.Transaction, r.AmountHuman, r.chainID)
		}
	}
	return nil
}

func describePayment(ctx context.Context, p *rail0.Payment) *ui.Record {
	symbol := tokenSymbol(ctx, p.ChainID, string(p.Token))
	if symbol == "" {
		symbol = ui.ShortHex(string(p.Token))
	}
	amount := func(base string) string {
		if base == "" {
			return ""
		}
		return amountLabel(ctx, p, base) + " " + symbol
	}
	rec := &ui.Record{Fields: []ui.RecordField{
		{Name: "payment", Value: string(p.Rail0Id)},
		{Name: "uuid", Value: p.ID},
		{Name: "status", Value: p.Status, Status: true},
		{Name: "amount", Value: amount(string(p.Amount))},
		{Name: "capturable", Value: amount(p.CapturableAmount)},
		{Name: "refundable", Value: amount(p.RefundableAmount)},
		{Name: "disputed", Value: yesIf(p.Disputed)},
		{Name: "payer", Value: string(p.Payer)},
		{Name: "payee", Value: string(p.Payee)},
		{Name: "chain", Value: chainNameOf(p.ChainID)},
		{Name: "mode", Value: p.Mode},
		{Name: "description", Value: p.Description},
		{Name: "reference", Value: p.Reference},
		{Name: "note", Value: p.MerchantNote},
		{Name: "created", Value: utcTime(p.CreatedAt)},
		{Name: "capture until", Value: deadline(p.AuthorizationExpiry)},
		{Name: "refund until", Value: deadline(p.RefundExpiry)},
		{Name: "last error", Value: firstNonEmptyStr(p.LastErrorMessage, p.LastErrorCode)},
	}}
	if last := lastTransaction(p.Transactions); last != nil {
		rec.Fields = append(rec.Fields,
			ui.RecordField{Name: "last operation", Value: fmt.Sprintf("%s, %s", last.Operation, last.Status)},
			ui.RecordField{Name: "transaction", Value: txHash(last)},
			ui.RecordField{Name: "explorer", Value: explorerTxURL(chainByID(p.ChainID), txHash(last))})
	}
	return rec
}

func describeTransaction(tx *rail0.Transaction, amount string, chainID int) *ui.Record {
	if amount == "" && tx.Amount != "" {
		amount = string(tx.Amount) + " (base units)"
	}
	block := ""
	if tx.BlockNumber != nil {
		block = intOrEmpty(*tx.BlockNumber)
	}
	follow := ""
	if tx.PaymentID != "" && anyInFlight([]rail0.Transaction{*tx}) {
		follow = "rail0 payments wait " + tx.PaymentID
	}
	return &ui.Record{Fields: []ui.RecordField{
		{Name: "transaction", Value: tx.ID},
		{Name: "payment", Value: tx.PaymentID},
		{Name: "operation", Value: tx.Operation},
		{Name: "status", Value: tx.Status, Status: true},
		{Name: "amount", Value: amount},
		{Name: "error", Value: firstNonEmptyStr(tx.ErrorDetail, tx.ErrorTitle, tx.ErrorCode)},
		{Name: "error code", Value: tx.ErrorCode},
		{Name: "redrivable", Value: yesIf(tx.Redrivable)},
		{Name: "refund reason", Value: firstNonEmptyStr(tx.RefundReasonDescription, tx.RefundReason)},
		{Name: "refund note", Value: tx.RefundNote},
		{Name: "hash", Value: txHash(tx)},
		{Name: "explorer", Value: explorerTxURL(chainByID(chainID), txHash(tx))},
		{Name: "block", Value: block},
		{Name: "created", Value: utcTime(tx.CreatedAt)},
		{Name: "confirmed", Value: utcTime(tx.ConfirmedAt)},
		{Name: "follow it with", Value: follow},
	}}
}

// lastTransaction is the most recent transaction of a payment, whatever order the list
// came in; nil when it has none.
func lastTransaction(txs []rail0.Transaction) *rail0.Transaction {
	var last *rail0.Transaction
	for i := range txs {
		if last == nil || txs[i].CreatedAt >= last.CreatedAt {
			last = &txs[i]
		}
	}
	return last
}

func yesIf(b bool) string {
	if b {
		return "yes"
	}
	return ""
}

func chainNameOf(id int) string {
	if c := chainByID(id); c != nil {
		return formatChainLabel(c.Name, id)
	}
	return intOrEmpty(id)
}

func utcTime(s string) string {
	if s == "" {
		return ""
	}
	return ui.ShortTime(s) + " UTC"
}

// deadline is a unix expiry as a date and the time left: "2027-01-04 10:00 UTC (6 days)",
// in days from two days up, since nobody reads "719h 58m".
func deadline(unix int64) string {
	if unix <= 0 {
		return ""
	}
	left := expiresIn(unix)
	if d := time.Until(time.Unix(unix, 0)); d >= 48*time.Hour {
		left = fmt.Sprintf("%d days", int(d.Hours()/24))
	}
	return fmt.Sprintf("%s (%s)", utcTime(expiryAt(unix)), left)
}
