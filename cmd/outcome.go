package cmd

// What to answer when a submit fails without saying whether it landed.
//
// A timeout, a cut connection or a 5xx on the request that hands a SIGNED transaction to
// the gateway does not mean nothing happened: the gateway may have taken it and only the
// answer was lost. Reporting that as a plain network failure (exit 9) invited the natural
// next step, running the command again, and for a payout or a partial capture or refund
// the second run moved the money a second time.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	rail0 "github.com/commercelayer/rail0-go"

	"github.com/rail0/cli/internal/ui"
)

// ErrOutcomeUnknown marks an operation that was signed and sent, and whose answer never
// came. Like ErrWaitGaveUp it exits ExitCodeInFlight (11): check it, never repeat it as
// if nothing had happened.
var ErrOutcomeUnknown = errors.New("outcome unknown")

// explainedError is an error with its own complete message, already worded for a person:
// humanizeError leaves it alone, where it would otherwise find the API error underneath
// and answer with that one's generic sentence. The causes stay reachable for errors.As and
// for the exit code.
type explainedError struct {
	msg    string
	causes []error
}

func (e *explainedError) Error() string   { return e.msg }
func (e *explainedError) Unwrap() []error { return e.causes }

// outcomeUnknown is an explainedError that exits ExitCodeInFlight.
func outcomeUnknown(cause error, format string, args ...any) error {
	return &explainedError{msg: fmt.Sprintf(format, args...), causes: []error{ErrOutcomeUnknown, cause}}
}

// mayHaveLanded reports whether a failed submit can still have been acted on. A 4xx is
// the gateway refusing it and a connection that never opened delivered nothing; what is
// left (a timeout, a lost or unreadable answer, a 5xx from the gateway or from a proxy in
// front of it) says nothing either way.
func mayHaveLanded(err error) bool {
	// Answered with a redirect, which a write does not follow: it was not carried out.
	if errors.Is(err, rail0.ErrRedirectRefused) {
		return false
	}
	var apiErr *rail0.APIError
	if errors.As(err, &apiErr) && apiErr.Status != 0 {
		return apiErr.Status >= 500
	}
	return !neverReachedGateway(err)
}

// ── payments ─────────────────────────────────────────────────────────────────

// generatedIdempotencyKey is the key of this run when --idempotency-key was not given.
// Separate from the flag's variable because a fresh key can never bring back an earlier
// transaction: the replay handling (replayedPastPending) stays tied to a key the caller
// chose.
var generatedIdempotencyKey string

// operationKey is the Idempotency-Key every on-chain operation is prepared with: the
// caller's --idempotency-key, else one minted for this run.
//
// Always sent, because it is only of use if the FIRST attempt carried it: the gateway
// stores it on the row it opens, and a key added to the re-run alone matches nothing and
// opens a second transaction. A new one per run keeps two deliberate partial captures of
// the same amount distinct. The same key serves both prepares of a refund.
func operationKey() (string, error) {
	if idempotencyKey != "" {
		return idempotencyKey, nil
	}
	if generatedIdempotencyKey == "" {
		key, err := newIdempotencyKey()
		if err != nil {
			return "", err
		}
		generatedIdempotencyKey = key
	}
	return generatedIdempotencyKey, nil
}

// submitOutcomeError turns a failed submit of a payment operation into what the caller
// should do. Definite refusals pass through unchanged; an ambiguous failure becomes
// ErrOutcomeUnknown, naming the command that shows what happened and the re-run that is
// safe: the same operation under the same key, which the gateway answers with the first
// transaction instead of opening another.
func submitOutcomeError(rail0Id, op string, err error) error {
	key, keyErr := operationKey()
	if keyErr != nil || !mayHaveLanded(err) {
		return err
	}
	check := fmt.Sprintf("rail0 payments get %s", rail0Id)
	rerun := rerunCommand(rail0Id, op, key)
	return &nextStepError{
		err: outcomeUnknown(err, "%s — the %s was already signed and sent, so it may still go through. Check it with '%s'. "+
			"To run it again keep the SAME key, or the money can move twice: '%s'",
			humanizeError(err), strings.ReplaceAll(op, "_", " "), check, rerun),
		steps:          []string{check, rerun},
		inFlight:       true,
		idempotencyKey: key,
	}
}

// rerunCommand is the operation as a command line, under key. The signing key is a
// placeholder: it must never be echoed.
func rerunCommand(rail0Id, op, key string) string {
	path, extra := op, ""
	switch op {
	case "capture":
		extra = " --amount " + captureAmount
	case "refund":
		extra = " --amount " + refundAmount
	case "dispute":
		extra = reasonFlag(disputeReason)
	case "close_dispute":
		path, extra = "dispute close", reasonFlag(closeDisputeReason)
	}
	return fmt.Sprintf("rail0 payments %s %s%s --idempotency-key %s -p <key>", path, rail0Id, extra, shellQuote(key))
}

// reasonFlag repeats --reason: it is one of the terms a keyed re-run must match.
func reasonFlag(reason string) string {
	if reason == "" {
		return ""
	}
	return " --reason " + shellQuote(reason)
}

// shellQuote single-quotes s unless it is made of characters no shell interprets.
func shellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_.:/@") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// createOutcomeError names the key of a `payments create` whose answer was lost, so that a
// re-run finds the payment instead of opening another. A definite refusal passes through:
// nothing was created. The exit code stays the cause's, since a create moves no money.
func createOutcomeError(key string, err error) error {
	if !mayHaveLanded(err) {
		return err
	}
	return &nextStepError{
		err: &explainedError{causes: []error{err}, msg: fmt.Sprintf(
			"%s — the payment may have been created. Run the same command again adding '--idempotency-key %s': "+
				"it continues with that payment instead of creating another", humanizeError(err), shellQuote(key))},
		idempotencyKey: key,
	}
}

// signOutcomeError is a `payments create` whose payment exists and whose signature may not
// have been stored. Repeating the create would sign a SECOND payment, which the merchant
// could collect beside the first, so the error names the payment and the command that
// finishes it (safe when the signature did land: it then says there is none to deposit).
func signOutcomeError(p *rail0.Payment, key string, err error) error {
	id := string(p.Rail0Id)
	if id == "" {
		id = p.ID
	}
	state := "was created but not signed"
	if mayHaveLanded(err) {
		state = "was created, and may or may not be signed"
	}
	sign := fmt.Sprintf("rail0 payments sign %s -p <key>", id)
	return &nextStepError{
		err: &explainedError{causes: []error{err}, msg: fmt.Sprintf(
			"%s — payment %s %s. Finish it with '%s'; do not create it again, or the merchant can collect both "+
				"(idempotency key: %s)", humanizeError(err), id, state, sign, key)},
		steps:          []string{sign},
		idempotencyKey: key,
	}
}

// ── payouts ──────────────────────────────────────────────────────────────────

// The read that follows a failed payout submit: attempts, and the pause between them.
// Variables so a test does not wait.
var (
	payoutRecheckAttempts = 3
	payoutRecheckDelay    = 2 * time.Second
)

// settlePayoutSubmit finds out what became of a payout whose submit failed. Payouts take
// no idempotency key, and the gateway refuses a second prepare only while the signed one
// is still pending, so the payout itself is read back before anything is said:
//
//   - submitted or confirmed: it went out and only the answer was lost. It is returned as
//     the success it is, and --wait follows it as usual.
//   - pending and unsigned: the submit never landed. The original error stands, and
//     running the command again is safe (the prepare replaces this payout).
//   - failed: its own reason.
//   - pending and signed, or unreadable: ErrOutcomeUnknown.
//
// Anything but an ambiguous failure of the SUBMIT (a refusal, an error before signing)
// is returned as it was, with no request made.
func settlePayoutSubmit(ctx context.Context, client *rail0.Client, err error) (*rail0.Payout, error) {
	var se *rail0.PayoutSubmitError
	if !errors.As(err, &se) {
		return nil, payoutSignError(err)
	}
	if !mayHaveLanded(se.Err) {
		return nil, se.Err
	}
	check := fmt.Sprintf("rail0 payouts get %s", se.PayoutID)
	steps := []string{check}
	state := "could not be read back, so it may have been sent"

	if p := rereadPayout(ctx, client, se.PayoutID); p != nil {
		switch {
		case p.Status == rail0.PayoutStatusSubmitted, p.Status == rail0.PayoutStatusConfirmed:
			ui.Progressf("the gateway's answer was lost, but payout %s went out (%s)", p.ID, p.Status)
			return p, nil
		case p.Status == rail0.PayoutStatusFailed:
			return nil, payoutFailedError(p)
		case p.Status == rail0.PayoutStatusPending && !p.Signed:
			return nil, se.Err
		case p.Status == rail0.PayoutStatusPending:
			resend := fmt.Sprintf("rail0 payouts resend %s", se.PayoutID)
			state = fmt.Sprintf("is signed and held by the gateway, so it can still go out; "+
				"'%s' sends the same transfer again, safely", resend)
			steps = append(steps, resend)
		}
	}
	return nil, &nextStepError{
		err: outcomeUnknown(se.Err, "%s — payout %s %s. Check it with '%s' and do not send a new one: that could pay twice",
			humanizeError(se.Err), se.PayoutID, state, check),
		steps:    steps,
		inFlight: true,
	}
}

// rereadPayout reads the payout back, trying again through a passing failure: whatever
// lost the submit's answer may well lose this one too. nil when it could not be read. On
// the command's own client, since the session may be one that was never stored.
func rereadPayout(ctx context.Context, client *rail0.Client, id string) *rail0.Payout {
	for attempt := 1; ; attempt++ {
		p, err := client.Payouts.Get(ctx, id)
		if err == nil {
			return p
		}
		if attempt >= payoutRecheckAttempts || !transientPollError(err) {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(payoutRecheckDelay):
		}
	}
}
