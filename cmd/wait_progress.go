package cmd

import (
	"context"
	"fmt"
	"time"

	rail0 "github.com/commercelayer/rail0-go"
	"github.com/rail0/cli/internal/chainread"
	"github.com/rail0/cli/internal/ui"
)

// What a --wait says while it waits: the transaction and its explorer page as soon as it
// has a hash and, once the wait is longer than the chain usually takes, what the chain
// itself knows about it. A wait used to print the seconds alone, the same for an operation
// the chain had confirmed long before and for one it had never received.

// The direct check on the chain goes out after the chain's own p90 settlement, never
// sooner than chainCheckFloor, and after chainCheckUnmeasured where the gateway has no
// figure. Variables so a test need not wait.
var (
	chainCheckFloor      = 30 * time.Second
	chainCheckUnmeasured = time.Minute
)

// chainCheckTimeout bounds one check, all endpoints included: it runs between two polls.
const chainCheckTimeout = 10 * time.Second

// waitReporter follows ONE wait. It only informs: the gateway's answer alone decides when
// the wait ends, since a receipt can still be undone by a reorganisation.
type waitReporter struct {
	chain     *rail0.Blockchain
	started   time.Time
	announced string        // the hash already printed
	nextCheck time.Duration // when the next direct check is due; 0 = no more
}

// newWaitReporter reads the chain from the cached catalogue. chainID 0 (unknown) still
// reports the hash, without a link or a direct check.
func newWaitReporter(chainID int) *waitReporter {
	w := &waitReporter{started: time.Now()}
	if ui.IsQuiet() {
		return w // follow says nothing, so the catalogue is not worth a request
	}
	w.chain = chainByID(chainID)
	if w.chain != nil && len(w.chain.PublicRPCURLs) > 0 {
		w.nextCheck = chainCheckUnmeasured
		if p90 := w.chain.Settlement.P90Seconds; p90 != nil && *p90 > 0 {
			w.nextCheck = max(time.Duration(*p90)*time.Second, chainCheckFloor)
		}
	}
	return w
}

// follow takes the transaction as the last poll read it (nil = not listed yet).
func (w *waitReporter) follow(ctx context.Context, tx *rail0.Transaction) {
	if ui.IsQuiet() || tx == nil {
		return
	}
	hash := txHash(tx)
	if hash == "" {
		ui.Status("waiting for the gateway to send it to the chain")
		return
	}
	if hash != w.announced {
		w.announced = hash
		fields := map[string]any{"operation": tx.Operation, "transaction_hash": hash}
		text := fmt.Sprintf("  %s transaction %s", tx.Operation, hash)
		if link := explorerTxURL(w.chain, hash); link != "" {
			fields["explorer_url"] = link
			text += "\n  " + link
		}
		ui.Note("transaction_hash", fields, text)
		ui.Status("sent, waiting for the chain to settle it" + w.usually())
	}
	if tx.Status != "confirmed" && tx.Status != "failed" {
		w.checkChain(ctx, hash)
	}
}

func (w *waitReporter) usually() string {
	if w.chain == nil || w.chain.Settlement.P90Seconds == nil || *w.chain.Settlement.P90Seconds <= 0 {
		return ""
	}
	return fmt.Sprintf(" (usually within %s)", time.Duration(*w.chain.Settlement.P90Seconds)*time.Second)
}

// checkChain asks the chain's public RPC for the receipt when a check is due. Until there
// is one the next check waits twice as long; once there is, nothing more is asked.
func (w *waitReporter) checkChain(ctx context.Context, hash string) {
	elapsed := time.Since(w.started)
	if w.nextCheck == 0 || elapsed < w.nextCheck {
		return
	}
	w.nextCheck = 2 * elapsed

	ctx, cancel := context.WithTimeout(ctx, chainCheckTimeout)
	defer cancel()
	reader, err := chainread.New(w.chain.PublicRPCURLs, chainread.DefaultTimeout)
	if err != nil {
		w.nextCheck = 0
		return
	}
	defer reader.Close()
	receipt, err := reader.TransactionReceipt(ctx, hash)
	fields := map[string]any{"transaction_hash": hash}
	switch {
	case err != nil:
		// A check that could not be made says nothing about the operation; the wait goes on.
		return
	case receipt == nil:
		fields["on_chain"] = "not_included"
		ui.Note("chain_check", fields,
			"  longer than usual: the chain has not included the transaction in a block yet — still waiting")
	case receipt.Succeeded:
		w.nextCheck = 0
		fields["on_chain"], fields["block"] = "succeeded", receipt.Block
		ui.Note("chain_check", fields, fmt.Sprintf(
			"  longer than usual: the chain has it, successful, in block %d; the gateway has not recorded it yet — still waiting",
			receipt.Block))
		ui.Status("on the chain, waiting for the gateway to record it")
	default:
		w.nextCheck = 0
		fields["on_chain"], fields["block"] = "reverted", receipt.Block
		ui.Note("chain_check", fields, fmt.Sprintf(
			"  the chain shows it REVERTED in block %d; the gateway has not recorded it yet — still waiting",
			receipt.Block))
		ui.Status("reverted on the chain, waiting for the gateway to record it")
	}
}
