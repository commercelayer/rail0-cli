package cmd

import (
	"context"
	"slices"
	"sort"
	"time"

	rail0 "github.com/commercelayer/rail0-go"
	"github.com/rail0/cli/internal/ui"
	"github.com/spf13/cobra"
)

// paymentsHistoryCmd prints a payment's chronological history: the `created` and
// `signed` milestones plus one entry per on-chain transaction (authorize,
// capture, void, release, refund, dispute, close_dispute), oldest first, with
// only the significant fields. It's assembled client-side from a single
// Payments.Get — no dedicated gateway endpoint.
//
// Reads a single payment (participant-only — requires login as the payer or
// payee); the argument may be a UUID or a rail0_id (0x…, 64 hex) — the gateway
// resolves either in-path.
var paymentsHistoryCmd = &cobra.Command{
	Use:   "history <rail0Id>",
	Short: "Show a payment's chronological history",
	Long: `Print the timeline of everything that happened to a payment since it was
created: the created and signed milestones and every on-chain transaction
(authorize/capture/void/release/refund/dispute/close_dispute), oldest first.
Only the most significant fields are shown per entry (time, event, status,
amount, tx hash, block).

The argument is a UUID or a rail0_id (0x…, 64 hex). Requires login — the
timeline is readable only by the payment's payer or payee.`,
	Example: `  rail0 payments history 0xabc123…
  rail0 payments history 019e748b-…`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := context.Background()
		client := newReadClient()
		id := args[0]
		return ui.RunAPI(func() (any, error) {
			payment, err := client.Payments.Get(ctx, id)
			if err != nil {
				return nil, err
			}
			return table(paymentHistory(ctx, payment),
				append(slices.Clone(historyColumns), explorerColumn(payment.ChainID, "tx_hash"))), nil
		})
	},
}

// paymentHistory turns a payment into a chronological list of events, each
// carrying only its significant fields (empty ones omitted). The transactions
// already arrive oldest-first; the whole list is re-sorted by time so the
// created/signed milestones interleave correctly.
func paymentHistory(ctx context.Context, p *rail0.Payment) []any {
	// Resolved once for the whole timeline; every event's amount is in this
	// payment's token.
	human := func(base string) string { return paymentAmountHuman(ctx, p, base) }
	type event struct {
		at     string
		fields map[string]any
	}
	created := map[string]any{"at": p.CreatedAt, "event": "created", "mode": p.Mode, "amount": string(p.Amount)}
	if h := human(string(p.Amount)); h != "" {
		created["amount_human"] = h
	}
	events := []event{{p.CreatedAt, created}}
	// The payer's offline signing. Use signed_at when known; otherwise (payment
	// signed before signed_at was tracked) still record it — any status past
	// "unsigned" means it was signed — placed right after `created` with an
	// unknown time.
	if p.SignedAt != "" {
		events = append(events, event{p.SignedAt, map[string]any{"at": p.SignedAt, "event": "signed"}})
	} else if p.Status != "" && p.Status != "unsigned" {
		events = append(events, event{p.CreatedAt, map[string]any{"at": nil, "event": "signed"}})
	}
	for _, t := range p.Transactions {
		at := firstNonEmptyStr(t.ConfirmedAt, t.SubmittedAt, t.PendingAt, t.CreatedAt)
		f := map[string]any{"at": at, "event": t.Operation, "status": t.Status}
		if amt := string(t.Amount); amt != "" {
			f["amount"] = amt
			if h := human(amt); h != "" {
				f["amount_human"] = h
			}
		}
		if t.TransactionHash != nil && string(*t.TransactionHash) != "" {
			f["tx_hash"] = string(*t.TransactionHash)
		}
		if t.BlockNumber != nil {
			f["block"] = *t.BlockNumber
		}
		events = append(events, event{at, f})
	}

	sort.SliceStable(events, func(i, j int) bool { return eventTimeLess(events[i].at, events[j].at) })

	out := make([]any, len(events))
	for i, e := range events {
		out[i] = e.fields
	}
	return out
}

// eventTimeLess orders two timestamps chronologically, parsing RFC3339 (with
// optional fractional seconds); if either can't be parsed it falls back to a
// lexicographic compare, which is still chronological for ISO-8601 strings.
func eventTimeLess(a, b string) bool {
	ta, ea := time.Parse(time.RFC3339, a)
	tb, eb := time.Parse(time.RFC3339, b)
	if ea == nil && eb == nil {
		return ta.Before(tb)
	}
	return a < b
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func init() {
	paymentsCmd.AddCommand(paymentsHistoryCmd)
}
