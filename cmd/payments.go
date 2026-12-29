package cmd

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	rail0 "github.com/commercelayer/rail0-go"
	"github.com/ethereum/go-ethereum/common"
	"github.com/rail0/cli/internal/ui"
	"github.com/spf13/cobra"
)

var paymentsCmd = &cobra.Command{
	Use:   "payments",
	Short: "Payment lifecycle operations",
	Long: `Manage the full RAIL0 payment lifecycle.

Every on-chain operation is atomic: pass --private-key (-p) and the CLI prepares
the unsigned transaction, signs it locally, and broadcasts it in a single step.

  rail0 payments authorize <rail0Id> -p @merchant-key --wait

Add -w/--wait to any of them to block until the chain confirms the operation,
rather than returning as soon as it is broadcast. A key is given as a raw 0x
hex key, as @name for one saved with 'rail0 keys add', or omitted to be
prompted for (hidden).

Authorize-and-capture flow — the buyer signs off-chain, the merchant submits:
  1. payments create -F @buyer -T @merchant -p @buyer-key   — buyer creates + signs
  2. payments authorize <rail0Id> -p @merchant-key -w       — merchant escrows
  3. payments capture   <rail0Id> -a <n> -p @merchant-key -w  — merchant takes it

Charge (one-shot) flow — no escrow, funds move straight through:
  1. payments create -C -F @buyer -T @merchant -p @buyer-key
  2. payments charge <rail0Id> -p @merchant-key -w`,
}

// ── payments get ─────────────────────────────────────────────────────────────

var paymentsGetCmd = &cobra.Command{
	Use:   "get <rail0Id>",
	Short: "Fetch the current state of a payment",
	Long: `Fetch a payment's current status from the RAIL0 gateway together with its
last confirmed on-chain balances (capturableAmount, refundableAmount).

Those two are MIRRORS, not live reads: the gateway writes them from the balance
the indexer reports on each confirmation, and never recomputes them. So while a
capture or refund is broadcast but not yet confirmed, they still show the
pre-operation values — and the gateway's own residual guards read the same
mirror, so a second operation against a stale balance is accepted here and
refused on-chain. Use 'rail0 payments wait' to get a settled value before
deciding an amount.

Requires login — a payment is readable only by its payer or payee. Run
'rail0 auth login -p 0xKey…' first (any wallet can log in, no account needed).

Status values:
  unsigned            — created, payer signature not yet submitted
  signed              — payer signature stored, awaiting payee action
  authorized          — funds held in escrow, capture available
  charged             — one-shot charge executed, refund available
  captured            — funds fully captured by payee
  partially_captured  — partial capture executed; remaining escrow still capturable
  expired             — authorization window closed with nothing captured; the escrow
                        is still on-chain, recoverable with 'release' (or 'void')
  voided              — authorization cancelled (only before any capture), funds returned to payer
  released            — full authorization released back to payer (total release, nothing captured)
  refunded            — fully settled (both balances zero), by refund or by a final release
  partially_refunded  — legacy; no longer produced (a partial refund leaves the status unchanged)

A failed on-chain attempt does not change the status: it shows on the
transaction ('payments transactions') and in last_error_code / last_error_message.`,
	Example: `  rail0 payments get 0xabc123…`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return ui.RunAPI(func() (any, error) {
			ctx := context.Background()
			client := newReadClient()
			id := args[0]
			p, err := client.Payments.Get(ctx, id)
			if err != nil {
				return nil, err
			}
			// Human companions alongside the raw fields — see cmd/humanize.go.
			return humanize(ctx, p), nil
		})
	},
}

// ── payments update ──────────────────────────────────────────────────────────

var paymentsUpdateDescription string
var paymentsUpdateClear bool
var paymentsUpdateNote string
var paymentsUpdateReference string
var paymentsUpdateReferenceOrigin string

var paymentsUpdateCmd = &cobra.Command{
	Use:   "update <rail0Id>",
	Short: "Change a payment's description, internal note or reference",
	Long: `Change the off-chain fields of a payment, in any status, closed ones included.
They live only on the gateway — in nothing signed or hashed on-chain — so this
moves no money, needs no signing key and sends no webhook.

  --description / --clear   either party; at most 255 characters. --clear
                            removes it (not both).
  --note                    the PAYEE's internal note, at most 2000 characters;
                            never shown to the payer.
  --reference               the payment's identifier in your own system (e.g.
                            an order number there), at most 128 characters.
  --reference-origin        which system that is: a lowercase slug, e.g.
                            commercelayer.

The last three are the payee's: the payer gets 403 not_the_payee. Pass one
as "" to clear it; clearing the reference clears its origin too. Only the
flags given are sent, and at least one is required.

Requires login — run 'rail0 auth login -p 0xKey…' first.`,
	Example: `  rail0 payments update 0xabc123… -d "spring collection"
  rail0 payments update 0xabc123… --clear
  rail0 payments update 0xabc123… --note "refund agreed by email"
  rail0 payments update 0xabc123… --reference ORD-1042 --reference-origin commercelayer`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		req, err := paymentsUpdateRequest(cmd)
		if err != nil {
			return err
		}
		return ui.RunAPI(func() (any, error) {
			ctx := context.Background()
			p, err := newClient().Payments.Update(ctx, args[0], req)
			if err != nil {
				return nil, err
			}
			return humanize(ctx, p), nil
		})
	},
}

// paymentsUpdateRequest builds the PATCH body from the flags given: a flag not passed
// is not sent (the SDK omits nil fields), so an omitted --description never clears
// the description — clearing it is --clear, and the other three clear with "".
func paymentsUpdateRequest(cmd *cobra.Command) (rail0.UpdatePaymentRequest, error) {
	var req rail0.UpdatePaymentRequest
	setDesc := cmd.Flags().Changed("description")
	if setDesc && paymentsUpdateClear {
		return req, usagef("pass --description or --clear, not both")
	}
	if setDesc {
		req.Description = &paymentsUpdateDescription
	}
	if paymentsUpdateClear {
		empty := ""
		req.Description = &empty
	}
	for _, f := range []struct {
		name string
		val  *string
		dst  **string
	}{
		{"note", &paymentsUpdateNote, &req.MerchantNote},
		{"reference", &paymentsUpdateReference, &req.Reference},
		{"reference-origin", &paymentsUpdateReferenceOrigin, &req.ReferenceOrigin},
	} {
		if cmd.Flags().Changed(f.name) {
			*f.dst = f.val
		}
	}
	if req.Description == nil && req.MerchantNote == nil && req.Reference == nil && req.ReferenceOrigin == nil {
		return req, usagef("nothing to update: pass --description, --clear, --note, --reference and/or --reference-origin")
	}
	return req, nil
}

// ── payments list ────────────────────────────────────────────────────────────

var (
	paymentsListSort        string
	paymentsListChainID     int
	paymentsListDisputed    bool
	paymentsListStatuses    []string
	paymentsListMode        string
	paymentsListPayer       string
	paymentsListPayee       string
	paymentsListToken       string
	paymentsListMinAmount   string
	paymentsListMaxAmount   string
	paymentsListCreatedFrom string
	paymentsListCreatedTo   string
	paymentsListOperation   string
	paymentsListRail0ID     string
	paymentsListReference   string
	paymentsListRefOrigin   string
	paymentsListPage        int
	paymentsListPerPage     int
	paymentsListAll         bool
	paymentsListCSV         bool
	// The operator's scope (admin only) and the three filters that exist only there.
	paymentsListScope          string
	paymentsListAccount        string
	paymentsListHasError       bool
	paymentsListExpiringWithin time.Duration
)

var paymentsListCmd = &cobra.Command{
	Use:   "list",
	Short: "List payments for the authenticated wallet (requires login)",
	Long: `Returns all payments where your wallet is payer or payee.
Requires authentication — run 'rail0 auth login -p 0xKey…' first.

Filter with --status, --mode, --payer, --payee, --token, --chain, --disputed,
--operation, --rail0-id, --reference / --reference-origin, --min-amount / --max-amount, and --created-from /
--created-to (ISO-8601). --operation keeps payments carrying at least one
transaction of that operation — '--operation dispute' finds every payment ever
disputed, which --disputed (an OPEN dispute) does not.

--status takes several values, repeated or comma-separated, and matches ANY of
them: '--status authorized,partially_captured' is every payment with escrow still
capturable. Each value is checked against the payment-status vocabulary before
any request.

--min-amount / --max-amount are DECIMALS in token units ('1.00'), like every other
amount flag. Converting them to the base units the gateway filters on needs the
token's decimals, so both --chain and --token are required with them — and an
amount range only means something within one token anyway.

'--scope all' is the operator's list: every payment on the gateway, with the same
filters, and it needs an admin session (403 otherwise — never silently narrowed to
your own). Three filters exist only there and are refused without it: --account
(payments whose payee is one of that account's wallets), --has-error (payments
carrying a last_error_code, or --has-error=false for the clean ones) and
--expiring-within (authorized payments whose hold lapses within that duration,
'24h' or '90m', up to 90 days).

--csv writes the result as CSV instead of JSON (one page, or every page with --all):
the admin's export columns plus the two deadlines, amounts both in base units and as
decimals.`,
	Example: `  rail0 payments list
  rail0 payments list --sort -created_at
  rail0 payments list --status authorized --mode charge
  rail0 payments list --status authorized,partially_captured
  rail0 payments list --status authorized,partially_captured --sort authorization_expiry   # still to capture, the soonest to lapse first
  rail0 payments list --chain arc --disputed
  rail0 payments list --all --csv > payments.csv          # every matching payment, as CSV
  rail0 payments list --chain arc --token 0x3600… --min-amount 1.00 --created-from 2026-01-01T00:00:00Z
  rail0 payments list --scope all --has-error                # admin: every payment with an error, any account
  rail0 payments list --scope all --expiring-within 24h      # admin: holds lapsing within a day
  rail0 payments list --scope all --account 019e748b-…       # admin: one merchant's incoming payments`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := context.Background()
		statuses, err := statusFilterValues("--status", paymentsListStatuses, paymentStatuses)
		if err != nil {
			return err
		}
		// @name resolves like on every address flag, and anything that is not an address is
		// refused: the gateway compares these as plain text, so an unresolved alias or a
		// token symbol matched nothing and read as "no payments".
		for _, f := range []struct {
			name string
			dst  *string
		}{{"payer", &paymentsListPayer}, {"payee", &paymentsListPayee}, {"token", &paymentsListToken}} {
			if *f.dst, err = addressFilter(f.name, *f.dst); err != nil {
				return err
			}
		}
		// The gateway filters in base units; these flags now take decimals like every
		// other --amount in the CLI, so they are converted here.
		minAmount, maxAmount, err := amountFilters(ctx, paymentsListMinAmount, paymentsListMaxAmount,
			paymentsListChainID, paymentsListToken)
		if err != nil {
			return err
		}
		scope, err := paymentsListScopeParams(cmd)
		if err != nil {
			return err
		}
		p := rail0.ListPaymentsParams{
			Scope:           scope.Scope,
			AccountID:       scope.AccountID,
			HasError:        scope.HasError,
			ExpiringWithin:  scope.ExpiringWithin,
			Sort:            paymentsListSort,
			Statuses:        statuses,
			Mode:            paymentsListMode,
			Payer:           paymentsListPayer,
			Payee:           paymentsListPayee,
			Token:           paymentsListToken,
			ChainID:         paymentsListChainID,
			MinAmount:       minAmount,
			MaxAmount:       maxAmount,
			CreatedFrom:     paymentsListCreatedFrom,
			CreatedTo:       paymentsListCreatedTo,
			Operation:       paymentsListOperation,
			Rail0ID:         paymentsListRail0ID,
			Reference:       paymentsListReference,
			ReferenceOrigin: paymentsListRefOrigin,
			Page:            paymentsListPage,
			PerPage:         paymentsListPerPage,
		}
		// Only send disputed when the flag was explicitly set (tri-state).
		if cmd.Flags().Changed("disputed") {
			p.Disputed = &paymentsListDisputed
		}
		if paymentsListCSV {
			return listPaymentsCSV(ctx, p)
		}
		return ui.RunAPI(func() (any, error) {
			client := newReadClient()
			if paymentsListAll {
				return fetchAllPayments(ctx, client, p)
			}
			resp, err := client.Payments.List(ctx, p)
			if err != nil {
				return nil, err
			}
			// Humanized like --all and `payments get`: one page used to come back raw
			// (base units, no *_human fields), so the same command changed shape with a
			// flag that should only change how many rows it fetches.
			return paged(table(humanizeAll(ctx, resp.Data), paymentColumns), resp.Meta), nil
		})
	},
}

// paymentsListScopeParams validates --scope and the three operator-only filters
// before any request. The gateway ignores --account / --has-error /
// --expiring-within under the default scope rather than refusing them, so a user
// who forgot --scope all would get their OWN list back, unfiltered, and read it as
// the answer — that silent no-op is what the local check prevents. The duration
// is sent as whole seconds, which is the gateway's unit (1..90 days).
func paymentsListScopeParams(cmd *cobra.Command) (rail0.ListPaymentsParams, error) {
	var p rail0.ListPaymentsParams
	switch paymentsListScope {
	case "", "mine":
	case "all":
		p.Scope = "all"
	default:
		return p, usagef("--scope must be mine or all, got %q", paymentsListScope)
	}
	var operatorOnly []string
	if cmd.Flags().Changed("account") {
		operatorOnly = append(operatorOnly, "--account")
	}
	if cmd.Flags().Changed("has-error") {
		operatorOnly = append(operatorOnly, "--has-error")
	}
	if cmd.Flags().Changed("expiring-within") {
		operatorOnly = append(operatorOnly, "--expiring-within")
	}
	if len(operatorOnly) > 0 && p.Scope != "all" {
		return p, usagef("%s only applies with --scope all (the gateway ignores it on your own list)", strings.Join(operatorOnly, ", "))
	}
	if cmd.Flags().Changed("account") {
		p.AccountID = strings.TrimSpace(paymentsListAccount)
		if p.AccountID == "" {
			return p, usagef("--account cannot be empty")
		}
	}
	if cmd.Flags().Changed("has-error") {
		v := paymentsListHasError
		p.HasError = &v
	}
	if cmd.Flags().Changed("expiring-within") {
		secs := int(paymentsListExpiringWithin / time.Second)
		if secs < 1 || secs > 90*86_400 {
			return p, usagef("--expiring-within must be between 1s and 90 days, got %s", paymentsListExpiringWithin)
		}
		p.ExpiringWithin = secs
	}
	return p, nil
}

// listPaymentsCSV is `payments list --csv`: the same query, written as CSV on stdout
// instead of JSON — one page, or every page with --all. It refuses the output modes it
// would contradict before any request: --agent promises one JSON envelope, --quiet bare
// ids, --pretty a table.
func listPaymentsCSV(ctx context.Context, p rail0.ListPaymentsParams) error {
	if agentMode() || quietOut || prettyOut {
		return usagef("--csv writes CSV; it cannot be combined with --agent, --quiet or --pretty")
	}
	client := newReadClient()
	var payments []rail0.Payment
	if paymentsListAll {
		all, err := fetchAllPaymentsRaw(ctx, client, p)
		if err != nil {
			return err
		}
		payments = all
	} else {
		resp, err := client.Payments.List(ctx, p)
		if err != nil {
			return err
		}
		payments = resp.Data
	}
	return writePaymentsCSV(ctx, os.Stdout, payments)
}

// fetchAllPayments pages through the entire result set (used by `list --all`),
// concatenating each page until every row is collected, humanized.
func fetchAllPayments(ctx context.Context, client *rail0.Client, p rail0.ListPaymentsParams) (any, error) {
	all, err := fetchAllPaymentsRaw(ctx, client, p)
	if err != nil {
		return nil, err
	}
	return wholeList(table(humanizeAll(ctx, all), paymentColumns), len(all)), nil
}

// fetchAllPaymentsRaw is fetchAllPayments without the humanizing, for the CSV. PerPage
// defaults to 100 so it isn't limited to the API's small default page size.
func fetchAllPaymentsRaw(ctx context.Context, client *rail0.Client, p rail0.ListPaymentsParams) ([]rail0.Payment, error) {
	if p.PerPage == 0 {
		p.PerPage = 100
	}
	var all []rail0.Payment
	for page := 1; ; page++ {
		p.Page = page
		resp, err := client.Payments.List(ctx, p)
		if err != nil {
			return nil, err
		}
		all = append(all, resp.Data...)
		// Stop on the absence of a `next` link rather than on a running total. The
		// total is a COUNT taken per request, so a row created between two pages
		// moved it and the loop either stopped early or asked for a page that was
		// no longer there; `next` is the gateway's own answer to "is there more",
		// computed from the same query that produced this page. Falls back to the
		// old test against a gateway that sends no Link header. (rail0-gateway#332)
		if len(resp.Data) == 0 {
			break
		}
		if resp.Meta.Links.Next == "" && (resp.Meta.Links.First != "" || len(all) >= resp.Meta.Total) {
			break
		}
	}
	return all, nil
}

// ── payments transactions ─────────────────────────────────────────────────────

var (
	paymentsTransactionsSort      string
	paymentsTransactionsOperation string
	paymentsTransactionsStatuses  []string
	paymentsTransactionsPage      int
	paymentsTransactionsPerPage   int
)

var paymentsTransactionsCmd = &cobra.Command{
	Use:   "transactions <rail0Id>",
	Short: "List on-chain transactions for a payment",
	Args:  cobra.ExactArgs(1),
	Long: `List the on-chain transactions a payment has produced, one row per attempt,
newest first by default.

This is the view -w/--wait watches: it polls THIS table for the attempt it
created and returns when that row reads confirmed or failed. So it is also
where to look when a --wait timed out, or when an operation was submitted
without one — the row's status says whether the chain has spoken yet, and a
failed row carries the decoded revert reason.

A payment can hold several rows for the same operation (a retried broadcast, or
successive partial captures), which is why the balances a payment reports are
the last CONFIRMED ones and not the last submitted.

--status takes several values, repeated or comma-separated, and matches ANY of
them: '--status submitting,submitted' is what is on its way to the chain.`,
	Example: `  rail0 payments transactions 0xabc123…
  rail0 payments transactions 0xabc123… --sort -confirmed_at
  rail0 payments transactions 0xabc123… --operation capture --status failed
  rail0 payments transactions 0xabc123… --status submitting,submitted`,
	RunE: func(cmd *cobra.Command, args []string) error {
		statuses, err := statusFilterValues("--status", paymentsTransactionsStatuses, transactionStatuses)
		if err != nil {
			return err
		}
		return ui.RunAPI(func() (any, error) {
			ctx := context.Background()
			client := newReadClient()
			id := args[0]
			p := rail0.ListTransactionsParams{
				Sort: paymentsTransactionsSort, Operation: paymentsTransactionsOperation, Statuses: statuses,
				Page: paymentsTransactionsPage, PerPage: paymentsTransactionsPerPage,
			}
			resp, err := client.Payments.Transactions(ctx, id, p)
			if err != nil {
				return nil, err
			}
			// amount_human beside each raw amount, like every payment view.
			rows := humanizeTransactions(ctx, client, id, resp.Data)
			columns := transactionColumns
			if len(rows) > 0 && rows[0].chainID != 0 {
				columns = append(slices.Clone(transactionColumns), explorerColumn(rows[0].chainID, "transaction_hash"))
			}
			return paged(table(rows, columns), resp.Meta), nil
		})
	},
}

// ── payments create ───────────────────────────────────────────────────────────

var signPrivateKey string
var signCreateFlags createPaymentFlags
var signCreateIdempotencyKey string

var paymentsCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a payment and sign it with the payer's key",
	Long: `Create a RAIL0 payment and sign the EIP-3009 payload with the payer's key in
one step (--private-key / -p). The API stores the signature; the payee can then
authorize. If --private-key is omitted, the CLI prompts for it (hidden) on a
terminal — so the key stays out of the shell history and process arguments.

--from (payer) and --to (payee) must be different addresses: a payment can't be
sent from an address to itself.

--payment-file (-f) takes the whole request body as JSON instead of the flags:
chain_id, mode ("authorize" or "charge"), amount, token (the contract ADDRESS),
payer and payee are required, description optional. The file is the complete
request, so -F, -T, -t, -a, -c, -C and -d are ignored with it, and so are the stored
chain/token defaults: set "mode": "charge" in the file rather than passing -C.`,
	Example: `  rail0 payments create \
    -F @buyer -T @merchant -t USDC -a 10.50 -c arc \
    -p @buyer-key`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := context.Background()

		// Create + sign: payer signs the EIP-712 payload locally with the key
		// (--private-key, or RAIL0_PRIVATE_KEY).
		signingKey, err := signingKeyOrPrompt(signPrivateKey)
		if err != nil {
			return err
		}
		req, err := signCreateFlags.build()
		if err != nil {
			return err
		}
		signCreateFlags.noteConfiguredDefaults()
		// Preventive check: the payer signs with their own key. Compare the signing
		// key's address to the resolved payer up front, so signing with the wrong
		// key (e.g. the payee's) fails immediately with a clear message instead of a
		// gateway signer_mismatch after the create round-trip.
		signer, err := addressFromKey(signingKey)
		if err != nil {
			return err
		}
		if !strings.EqualFold(signer, string(req.Payer)) {
			return usagef("signing key address %s does not match the payer %s (--from) — you're signing with the wrong key", signer, req.Payer)
		}
		// The gateway gates every /payments write behind a SIWE session, and
		// create requires the payer to BE the authenticated address. Sign in with
		// the payer's key (the same one we sign the payload with) so the session's
		// address == payer; a no-op when already logged in as the payer.
		// Build the client FIRST, then sign in on it: Auth.Login stashes the JWT on
		// the client it runs against, so the order matters. (#59)
		client := newClient()
		if err := ensureSession(ctx, client, signingKey, string(req.Payer)); err != nil {
			return err
		}
		// Replay safety (#91). rail0_id is server-minted and random, so nothing
		// else deduplicates a create: without a key, re-running this command after
		// a lost response (timeout, 429) mints a SECOND payment the merchant can
		// also authorize. One key per invocation — a caller that wants to retry
		// the exact same create across processes passes --idempotency-key.
		idemKey := signCreateIdempotencyKey
		if idemKey == "" {
			if idemKey, err = newIdempotencyKey(); err != nil {
				return err
			}
		}
		return ui.RunAPIWithMessage("Creating payment…", func() (any, error) {
			// Resolved BEFORE the create, so an amount that cannot be checked is
			// refused without leaving an unsigned payment behind.
			wantUnits, err := expectedBaseUnits(ctx, req.ChainID, string(req.Token), req.Amount)
			if err != nil {
				return nil, err
			}
			created, err := client.Payments.Create(ctx, req, idemKey)
			if err != nil {
				return nil, createOutcomeError(idemKey, err)
			}
			// Check the payment AND its authorization against what was ASKED FOR
			// before signing. Everything on the right-hand side here came from the
			// user (the flags they typed) or from the key itself, not from the
			// response being checked — see checkCreatedPayment and
			// signSigningPayload. `to` is the one exception, a consistency check
			// against the created record, as `payments sign` does.
			if err := checkCreatedPayment(created, req, wantUnits); err != nil {
				return nil, err
			}
			// Before the signature: when that step fails, 'payments sign @last' finishes it.
			rememberPayment(string(created.Rail0Id))
			// A re-run with the same --idempotency-key after a create that DID go
			// through: the gateway replays the original payment (200), which is
			// already signed, so it carries no signing_payload — there is nothing left
			// to sign, and reporting that as a missing payload made a successful
			// retry exit non-zero. Say what happened and return the payment, like
			// resumeReplayed does for the on-chain operations. A replay still
			// `unsigned` with no payload is different: the payment needs a signature
			// and the gateway could not build what it must be signed over.
			if created.SigningPayload == nil {
				if created.Status != "" && created.Status != "unsigned" {
					ui.Progressf("idempotency key already used: payment %s is %s — nothing re-signed",
						created.Rail0Id, created.Status)
					return humanize(ctx, created), nil
				}
				return nil, fmt.Errorf(
					"payment %s is unsigned but the gateway did not include its signing_payload — retry with 'rail0 payments sign %[1]s'",
					created.Rail0Id)
			}
			// The authorization's message.to is checked against the created record's
			// rail0_contract, so a payment without one cannot be signed: the SDK's
			// check fails closed on it. Refuse here first, naming the field.
			if !common.IsHexAddress(string(created.Rail0Contract)) {
				return nil, fmt.Errorf("refusing to sign: the gateway created payment %s without a valid rail0_contract (%q), "+
					"so the authorization's recipient cannot be checked", created.Rail0Id, created.Rail0Contract)
			}
			// Verify, then sign the gateway's payload verbatim — see cmd/signing.go for
			// why the CLI must not rebuild the digest (#93). The expectation is the
			// REQUEST, never the response being checked, except `to` (above).
			sig, err := signSigningPayload(created.SigningPayload, signingKey, rail0.PayloadExpectation{
				Signer:  rail0.Address(signer),
				ChainID: req.ChainID,
				Token:   req.Token,
				To:      created.Rail0Contract,
				Value:   rail0.Uint256String(wantUnits),
			})
			if err != nil {
				return nil, err
			}
			signed, err := client.Payments.Sign(ctx, created.ID,
				rail0.PayerSignatureRequest{Signature: sig})
			if err != nil {
				return nil, signOutcomeError(created, idemKey, err)
			}
			return signed, nil
		})
	},
}

// ── payments sign ─────────────────────────────────────────────────────────────

var paymentsSignCmd = &cobra.Command{
	Use:   "sign <rail0Id>",
	Short: "Deposit the payer signature on an already-created payment",
	Long: `Sign an existing unsigned payment with the payer's key.

'payments create' creates AND signs in one step. This command is the recovery
path for when that second half didn't happen: the payment exists at status
'unsigned' but carries no signature, because the local signing or the submit
failed (a lost connection, a rate limit, the wrong key). Without it the payment
would be stranded — the only way forward would be creating a duplicate.

The payer signs locally: the key never leaves this machine, only the signature
is sent. Requires the payer's own key, since the gateway checks that the
recovered signer is the payment's payer.`,
	Example: `  rail0 payments sign 0xabc123… -p @buyer-key`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := context.Background()

		signingKey, err := signingKeyOrPrompt(signPrivateKey)
		if err != nil {
			return err
		}
		signer, err := addressFromKey(signingKey)
		if err != nil {
			return err
		}

		client := newClient()
		// The whole of /payments is SIWE-gated, and a single payment is readable
		// only by its participants — so authenticate before the GET, as the payer
		// whose key we are about to sign with.
		if err := ensureSession(ctx, client, signingKey, signer); err != nil {
			return err
		}

		return ui.RunAPIWithMessage("Signing payment…", func() (any, error) {
			payment, err := client.Payments.Get(ctx, rail0.Bytes32(args[0]))
			if err != nil {
				return nil, err
			}
			// Fail on the wrong key BEFORE signing: the gateway would answer
			// signer_mismatch, but the local message names both addresses.
			if !strings.EqualFold(signer, string(payment.Payer)) {
				return nil, fmt.Errorf(
					"signing key address %s is not the payer of this payment (%s) — you're signing with the wrong key",
					signer, payment.Payer)
			}
			// The gateway only embeds signing_payload while the payment is unsigned,
			// so an already-signed one is reported as such instead of as a missing
			// payload. An UNSIGNED payment without one is not "already signed": the
			// gateway could not build the payload right now (it reads the chain to do
			// so — a transient RPC failure), so say that and that a retry is the fix,
			// as `payments create` does.
			if payment.SigningPayload == nil {
				if payment.Status == "unsigned" {
					return nil, fmt.Errorf(
						"payment %s is unsigned but the gateway could not build its signing_payload right now "+
							"(usually a transient chain RPC failure) — retry 'rail0 payments sign %[1]s' in a moment",
						args[0])
				}
				return nil, fmt.Errorf(
					"payment %s is %s, not unsigned — there is no signature to deposit",
					args[0], payment.Status)
			}
			// The payment's own stored amount is the expectation here (amount ""): the
			// caller named a payment rather than an amount, so this is what they are
			// agreeing to.
			sc := &signingContext{payment: payment, signer: signer}
			want, err := sc.payloadExpectation("")
			if err != nil {
				return nil, err
			}
			sig, err := signSigningPayload(payment.SigningPayload, signingKey, want)
			if err != nil {
				return nil, err
			}
			return client.Payments.Sign(ctx, payment.ID,
				rail0.PayerSignatureRequest{Signature: sig})
		})
	},
}

// newIdempotencyKey mints a random key for a single create invocation. Random
// rather than derived from the request: two DELIBERATE creates with identical
// terms (a customer buying the same thing twice) must both go through, so the
// key identifies the attempt, not the payload.
func newIdempotencyKey() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("could not generate an idempotency key: %w", err)
	}
	return "cli-" + hex.EncodeToString(buf), nil
}

// ── action command helpers ────────────────────────────────────────────────────

// addSigningFlags attaches the signing-key flags to cmd: --private-key / -p and
// the hidden alias --pk. Every on-chain operation is atomic: the CLI prepares
// the unsigned transaction, signs it locally with this key, and broadcasts it in
// a single call.
func addSigningFlags(cmd *cobra.Command, privateKey *string) {
	cmd.Flags().StringVarP(privateKey, "private-key", "p", "",
		"Caller's secp256k1 private key (0x-prefixed hex); signs and broadcasts in one step")
	cmd.Flags().StringVar(privateKey, "pk", "", "Alias for --private-key")
	_ = cmd.Flags().MarkHidden("pk")
	cmd.Flags().StringVar(&idempotencyKey, "idempotency-key", "",
		"Make a re-run safe: the same key returns the first transaction instead of opening a second (default: a fresh one per run, shown when the outcome is unknown)")
}

// idempotencyKey is --idempotency-key, shared by every on-chain operation because
// addSigningFlags registers it for all of them.
//
// WHY A CLI WANTS THIS. The hazard is not this process retrying — it does not. It is a
// SCRIPT re-running the command: a wait that timed out on a slow chain exits non-zero,
// and the natural response to a non-zero capture is to capture again. Without a key the
// gateway cannot tell that re-run from a deliberate second partial capture, because by
// then the first transaction has left `pending` — so it opens a second one and the money
// moves twice. With a key it returns the first transaction and nothing moves.
var idempotencyKey string

// prepareOp prepares an operation under this run's idempotency key: the caller's, or one
// minted for the run (operationKey says why a key always goes out). One helper rather
// than a key at each call site: nine of them, and the one that got it wrong would be the
// one nobody tested.
func prepareOp(ctx context.Context, client *rail0.Client, id rail0.Bytes32, op string, req ...rail0.PrepareRequest) (*rail0.Transaction, error) {
	key, err := operationKey()
	if err != nil {
		return nil, err
	}
	return client.Payments.PrepareWithKey(ctx, id, op, key, req...)
}

// resolveSigningKey determines the private key to sign with.
// Precedence: --private-key / --pk (explicit) > RAIL0_PRIVATE_KEY env var.
// When the explicit value starts with "@", it names a key stored in the OS
// keychain ('rail0 keys add') and is resolved to the underlying hex via loadKey.
// Returns a clear error when none is available.
func resolveSigningKey(explicitKey string) (string, error) {
	if explicitKey != "" {
		// "@name" resolves to a key saved in the OS keychain ('rail0 keys add').
		if strings.HasPrefix(explicitKey, "@") {
			return loadKey(strings.TrimPrefix(explicitKey, "@"))
		}
		return explicitKey, nil
	}
	if env := os.Getenv("RAIL0_PRIVATE_KEY"); env != "" {
		return env, nil
	}
	return "", missingKeyError()
}

// signingKeyOrPrompt resolves the signing key like resolveSigningKey, but when
// none was supplied (no --private-key/--pk, no RAIL0_PRIVATE_KEY) it asks for one
// WITHOUT echoing — the same masked prompt as `keys add`, or a single line read
// from a piped stdin — instead of erroring. This keeps the key out of the shell
// history and the process arguments while letting the signing commands run
// interactively. The RunE handlers use this; resolveSigningKey stays pure (and
// unit-testable) as the non-interactive core.
//
// It prompts ONLY when no key was supplied at all. A key that WAS supplied but does
// not resolve — `-p @mercahnt`, a keychain that cannot be read — is an error to
// report, not a cue to ask: falling through to the prompt hid the real cause and, with
// a piped stdin, took whatever line came next as the private key.
func signingKeyOrPrompt(explicitKey string) (string, error) {
	if explicitKey != "" || os.Getenv("RAIL0_PRIVATE_KEY") != "" {
		return resolveSigningKey(explicitKey)
	}
	// Agent mode never reads the key from stdin. It is not a terminal there, so the
	// read below would take it for a pipe and wait: an agent's harness usually leaves
	// stdin open and silent, and the command hung until something closed it. A missing
	// value is a usage error naming the flag, like every other one in agent mode.
	if agentMode() {
		return "", missingKeyError()
	}
	key, err := promptSecret("Private key (0x-prefixed hex, or @name for a saved key; hidden)")
	if err != nil {
		return "", err
	}
	if key = strings.TrimSpace(key); key == "" {
		return "", missingKeyError()
	}
	// Accept the same "@name" keychain reference as the --private-key flag, so the
	// interactive prompt and the flag behave identically — a saved key can be used
	// without pasting the raw secret.
	if strings.HasPrefix(key, "@") {
		return loadKey(strings.TrimPrefix(key, "@"))
	}
	return key, nil
}

// ensureSignerFor fetches the payment and checks the signing key's address is one
// the RAIL0 contract accepts as msg.sender for op — so signing with the wrong key
// fails locally with a clear message, before the prepare/submit round-trip and
// before the gateway rejects it (mirrors the gateway's ensure_signed_by! guard).
//
// It returns the payment and the signer address it already had to obtain, bundled as
// a signingContext, so the pre-sign checks in verify run on data ALREADY in
// hand — no second payment fetch and no second key derivation. (#63)
func ensureSignerFor(ctx context.Context, client *rail0.Client, rail0ID, signingKey, op string) (*signingContext, error) {
	signer, err := addressFromKey(signingKey)
	if err != nil {
		return nil, err
	}
	// The gateway gates the whole /payments surface behind a SIWE session and
	// these reads are participant-only. The command holds the signer's key, so
	// sign in as that address up front (no separate `auth login` needed) — a
	// no-op when already logged in as it. Mirrors what `create` does. (#48)
	if err := ensureSession(ctx, client, signingKey, signer); err != nil {
		return nil, err
	}
	p, err := client.Payments.Get(ctx, rail0ID)
	if err != nil {
		return nil, err
	}
	allowed, err := allowedSigners(op, p)
	if err != nil {
		return nil, err
	}
	for _, a := range allowed {
		if strings.EqualFold(signer, a) {
			return &signingContext{payment: p, signer: signer, op: op}, nil
		}
	}
	return nil, usagef("signing key address %s can't %s this payment — expected %s (wrong key?)",
		signer, op, strings.Join(allowed, " or "))
}

// canonicalOp folds the two vocabularies the CLI uses for an operation onto one key.
// The picker filter and the signer check take a human LABEL ("close dispute", which
// also has to read correctly inside an error sentence), while submitThenWait takes
// the gateway's wire name ("close_dispute"). The two coincide for every operation
// EXCEPT close_dispute — which is exactly why the drift between them was invisible.
func canonicalOp(op string) string {
	return strings.ReplaceAll(strings.TrimSpace(strings.ToLower(op)), " ", "_")
}

// allowedSigners lists the addresses the contract accepts as msg.sender for op:
// dispute/close_dispute are payer-only, release is payer-or-payee, every other
// operation is payee-only.
//
// An unrecognised operation is an ERROR rather than a silent payee-only default.
// The default was the hazard: for the two payer-only operations it produces the
// opposite of the right answer, rejecting the payer — the ONLY party permitted to
// sign them — with a "wrong key?" message pointing nowhere near the real cause. A
// caller passing the wire form "close_dispute" to a function keyed on the label
// "close dispute" was one plausible way in, and canonicalOp now closes that door
// too. (#72)
func allowedSigners(op string, p *rail0.Payment) ([]string, error) {
	switch canonicalOp(op) {
	case "dispute", "close_dispute":
		return []string{string(p.Payer)}, nil
	case "release":
		return []string{string(p.Payer), string(p.Payee)}, nil
	case "authorize", "charge", "capture", "void", "refund":
		return []string{string(p.Payee)}, nil
	default:
		return nil, fmt.Errorf("internal error: no signer rule for operation %q", op)
	}
}

// ── payments authorize ────────────────────────────────────────────────────────

var authorizePrivateKey string

var paymentsAuthorizeCmd = &cobra.Command{
	Use:   "authorize <rail0Id>",
	Short: "Authorize a payment (prepare, sign, and broadcast)",
	Long: `Prepare the transaction that calls authorize() on the RAIL0 contract,
pulling funds from the payer into escrow.

The payer must have created and signed the payment first via
'payments create -p' (create + sign in one atomic step).
The API returns 202 immediately: broadcasting is not settling. The payment
stays at "signed" until rail0-indexer sees the on-chain event and the API
transitions it to "authorized".

Add -w/--wait to block until that happens (or the operation fails) and exit
non-zero if it didn't land — that is almost always what you want, and it saves
polling 'payments get <rail0Id>' by hand. Without it the command returns as
soon as the transaction is broadcast.

Pass --private-key (-p): the CLI signs locally and broadcasts in one step.`,
	Example: `  # 1. Payer creates and signs the payment in one step
  rail0 payments create --from @buyer --to @merchant \
    --token USDC --amount 1.00 --chain arc -p @payer

  # 2. Payee authorizes, and waits for the chain to confirm it
  rail0 payments authorize <rail0Id> -p @merchant-key --wait`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		signingKey, err := signingKeyOrPrompt(authorizePrivateKey)
		if err != nil {
			return err
		}
		client := newClient()
		ctx := context.Background()
		idInput, err := pickPaymentID(ctx, client, args, "authorize", signingKey)
		if err != nil {
			return err
		}
		rail0Id := idInput
		return ui.RunAPIWithMessage(actionLabel("Authorizing…"), func() (any, error) {
			sc, err := ensureSignerFor(ctx, client, rail0Id, signingKey, "authorize")
			if err != nil {
				return nil, err
			}
			prep, err := prepareOp(ctx, client, rail0Id, rail0.OpAuthorize)
			if err != nil {
				return nil, err
			}
			if replayedPastPending(prep) {
				return resumeReplayed(ctx, client, rail0Id, sc.payment.ChainID, "authorize", prep)
			}
			if err := sc.verify(prep.UnsignedTransaction); err != nil {
				return nil, err
			}
			signedTx, err := signTx(prep.UnsignedTransaction, signingKey)
			if err != nil {
				return nil, fmt.Errorf("sign: %w", err)
			}
			return submitThenWait(ctx, client, rail0Id, sc.payment.ChainID, "authorize", func() (any, error) {
				return client.Payments.Authorize(ctx, rail0Id,
					rail0.SubmitTransactionRequest{SignedTransaction: signedTx})
			})
		})
	},
}

// ── payments charge ───────────────────────────────────────────────────────────

var chargePrivateKey string

var paymentsChargeCmd = &cobra.Command{
	Use:   "charge <rail0Id>",
	Short: "Charge a payment — authorize + capture in one call (no escrow)",
	Long: `Prepare the transaction that calls charge() on the RAIL0 contract.
Combines authorize + capture into a single on-chain call; funds move
directly from payer to payee without an escrow window.

The payment must have been created with -C/--charge and signed by the
payer via 'payments create -p' (create + sign in one atomic step).
The API returns 202 immediately: broadcasting is not settling. The payment
stays at "signed" until rail0-indexer sees the on-chain event and the API
transitions it to "charged".

Add -w/--wait to block until that happens (or the operation fails) and exit
non-zero if it didn't land, instead of polling 'payments get <rail0Id>'.

Pass --private-key (-p): the CLI signs locally and broadcasts in one step.`,
	Example: `  rail0 payments charge 0xrail0Id… -p @merchant-key --wait`,
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		signingKey, err := signingKeyOrPrompt(chargePrivateKey)
		if err != nil {
			return err
		}
		client := newClient()
		ctx := context.Background()
		idInput, err := pickPaymentID(ctx, client, args, "charge", signingKey)
		if err != nil {
			return err
		}
		rail0Id := idInput
		// Charge is an immediate payer→payee transfer — the most irreversible
		// operation the CLI can broadcast. (#104)
		if err := confirmDestructive(fmt.Sprintf("Charge payment %s? This immediately transfers the full amount from the payer to the payee.", shortID(rail0Id))); err != nil {
			return err
		}
		return ui.RunAPIWithMessage(actionLabel("Charging…"), func() (any, error) {
			sc, err := ensureSignerFor(ctx, client, rail0Id, signingKey, "charge")
			if err != nil {
				return nil, err
			}
			prep, err := prepareOp(ctx, client, rail0Id, rail0.OpCharge)
			if err != nil {
				return nil, err
			}
			if replayedPastPending(prep) {
				return resumeReplayed(ctx, client, rail0Id, sc.payment.ChainID, "charge", prep)
			}
			if err := sc.verify(prep.UnsignedTransaction); err != nil {
				return nil, err
			}
			signedTx, err := signTx(prep.UnsignedTransaction, signingKey)
			if err != nil {
				return nil, fmt.Errorf("sign: %w", err)
			}
			return submitThenWait(ctx, client, rail0Id, sc.payment.ChainID, "charge", func() (any, error) {
				return client.Payments.Charge(ctx, rail0Id,
					rail0.SubmitTransactionRequest{SignedTransaction: signedTx})
			})
		})
	},
}

// ── payments capture ──────────────────────────────────────────────────────────

var captureAmount string
var capturePrivateKey string

var paymentsCaptureCmd = &cobra.Command{
	Use:   "capture <rail0Id>",
	Short: "Capture a payment (prepare, sign, and broadcast)",
	Long: `Prepare the transaction that calls capture() on the RAIL0 contract.

The payment must be in 'authorized' or 'partially_captured' status.
Partial captures are supported: pass --amount less than capturableAmount
to capture a portion; the remaining balance stays available until
authorizationExpiry.

The API returns 202 immediately: broadcasting is not settling. The payment
stays at "authorized" until rail0-indexer sees the on-chain event and the API
transitions it to "captured" or "partially_captured".

Add -w/--wait to block until that happens (or the operation fails) and exit
non-zero if it didn't land. On partial captures it is close to required:
capturableAmount is the LAST CONFIRMED balance, so it reads stale while a
capture of yours is still in flight, and picking the next amount from it is how
you over- or under-capture. ('payments wait' settles it separately if you'd
rather not block the capture itself.)

Pass --private-key (-p): the CLI signs locally and broadcasts in one step.`,
	Example: `  # Full capture, waiting for the chain to confirm it
  rail0 payments capture 0xrail0Id… --amount 1.00 -p @merchant-key --wait

  # Partial capture — --wait settles the balance before the next one
  rail0 payments capture 0xrail0Id… --amount 0.50 -p @merchant-key --wait`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		signingKey, err := signingKeyOrPrompt(capturePrivateKey)
		if err != nil {
			return err
		}
		client := newClient()
		ctx := context.Background()
		idInput, err := pickPaymentID(ctx, client, args, "capture", signingKey)
		if err != nil {
			return err
		}
		rail0Id := idInput
		// validateAmount was wired only into `create`, so the two commands that
		// actually move money took the amount raw: `-a 1,50`, `-a 0` or `-a -1` each
		// burned a session round-trip AND ensureSignerFor's payment fetch before the
		// gateway answered 422 — while the identical typo on `create` was caught
		// instantly. Checked here, before any network call, and inside the prompt so
		// interactive input is rejected inline. (#61)
		if captureAmount == "" {
			captureAmount, err = promptValidated("Amount", "decimal in token units (e.g. 1.00)", false, validateAmount)
			if err != nil {
				return err
			}
		}
		if err := validateAmount(captureAmount); err != nil {
			return err
		}
		// Capture settles escrow to the merchant, irreversibly — the same gate
		// void/release/refund already have, naming the amount at stake. (#104)
		if err := confirmDestructive(fmt.Sprintf("Capture %s from payment %s? This settles the funds to the merchant.", captureAmount, shortID(rail0Id))); err != nil {
			return err
		}
		return ui.RunAPIWithMessage(actionLabel("Capturing…"), func() (any, error) {
			sc, err := ensureSignerFor(ctx, client, rail0Id, signingKey, "capture")
			if err != nil {
				return nil, err
			}
			prep, err := prepareOp(ctx, client, rail0Id, rail0.OpCapture, rail0.PrepareRequest{Amount: captureAmount})
			if err != nil {
				return nil, err
			}
			if replayedPastPending(prep) {
				return resumeReplayed(ctx, client, rail0Id, sc.payment.ChainID, "capture", prep)
			}
			// The calldata's amount is checked against what the user typed, scaled by
			// the payment's token decimals inside the SDK's check — fail-closed like
			// refund's authorization value.
			sc.amount = captureAmount
			if err := sc.verify(prep.UnsignedTransaction); err != nil {
				return nil, err
			}
			signedTx, err := signTx(prep.UnsignedTransaction, signingKey)
			if err != nil {
				return nil, fmt.Errorf("sign: %w", err)
			}
			return submitThenWait(ctx, client, rail0Id, sc.payment.ChainID, "capture", func() (any, error) {
				return client.Payments.Capture(ctx, rail0Id,
					rail0.SubmitTransactionRequest{SignedTransaction: signedTx})
			})
		})
	},
}

// ── payments void ─────────────────────────────────────────────────────────────

var voidPrivateKey string

var paymentsVoidCmd = &cobra.Command{
	Use:   "void <rail0Id>",
	Short: "Void a payment (prepare, sign, and broadcast)",
	Long: `Prepare the transaction that calls void() on the RAIL0 contract.

The payment must be 'authorized' or 'expired' with NOTHING captured yet: void is
forbidden once any (even partial) capture has occurred (the contract reverts
AlreadyCaptured) — recover the uncaptured remainder via 'release' instead. Void
cancels the authorization and returns the full escrowed balance to the payer.
It has no time limit: the contract's void carries no expiry check, so an expired,
untouched authorization can still be voided. Only the payee can call it.

The API returns 202 immediately: broadcasting is not settling. Add -w/--wait to
block until the operation confirms on-chain (or fails) and exit non-zero if it
didn't land, instead of polling 'payments get <rail0Id>' yourself.

Pass --private-key (-p): the CLI signs locally and broadcasts in one step.`,
	Example: `  rail0 payments void 0xrail0Id… -p @merchant-key --wait`,
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		signingKey, err := signingKeyOrPrompt(voidPrivateKey)
		if err != nil {
			return err
		}
		client := newClient()
		ctx := context.Background()
		idInput, err := pickPaymentID(ctx, client, args, "void", signingKey)
		if err != nil {
			return err
		}
		rail0Id := idInput
		if err := confirmDestructive(fmt.Sprintf("Void payment %s? This returns the full escrow to the payer.", shortID(rail0Id))); err != nil {
			return err
		}
		return ui.RunAPIWithMessage(actionLabel("Voiding…"), func() (any, error) {
			sc, err := ensureSignerFor(ctx, client, rail0Id, signingKey, "void")
			if err != nil {
				return nil, err
			}
			prep, err := prepareOp(ctx, client, rail0Id, rail0.OpVoid)
			if err != nil {
				return nil, err
			}
			if replayedPastPending(prep) {
				return resumeReplayed(ctx, client, rail0Id, sc.payment.ChainID, "void", prep)
			}
			if err := sc.verify(prep.UnsignedTransaction); err != nil {
				return nil, err
			}
			signedTx, err := signTx(prep.UnsignedTransaction, signingKey)
			if err != nil {
				return nil, fmt.Errorf("sign: %w", err)
			}
			return submitThenWait(ctx, client, rail0Id, sc.payment.ChainID, "void", func() (any, error) {
				return client.Payments.Void(ctx, rail0Id,
					rail0.SubmitTransactionRequest{SignedTransaction: signedTx})
			})
		})
	},
}

// ── payments release ──────────────────────────────────────────────────────────

var releasePrivateKey string

var paymentsReleaseCmd = &cobra.Command{
	Use:   "release <rail0Id>",
	Short: "Release a payment after expiry (prepare, sign, and broadcast)",
	Long: `Prepare the transaction that calls release() on the RAIL0 contract.

Release is only available after authorizationExpiry has passed on-chain.
Returns the remaining (uncaptured) escrowed balance to the payer. Only the payer
or the payee may release — the contract accepts no other sender, and the gateway
refuses anyone else with 422 release_submitter_not_a_party. The caller is whoever
the signing key belongs to (derived from the key), so pass the payer's key to
release as the payer.

The API returns 202 immediately: broadcasting is not settling. Add -w/--wait to
block until the operation confirms on-chain (or fails) and exit non-zero if it
didn't land.

Note that the payment STATUS advances to "released" only on a TOTAL release (an
untouched authorization, nothing captured); if a capture left a refundable
residual the status stays unchanged and that residual remains refundable. A
release that leaves BOTH balances at zero — the captured part was already
refunded — closes the payment as "refunded" instead: fully settled. This
does not weaken --wait: it waits on THIS operation's transaction reaching
confirmed or failed, not on a status change — so it settles a partial release
correctly, where waiting for a new status would hang until the deadline.

Pass --private-key (-p): the CLI signs locally and broadcasts in one step.`,
	Example: `  # Payee releases
  rail0 payments release 0xrail0Id… -p @merchant-key --wait

  # Payer releases (just use the payer's key)
  rail0 payments release 0xrail0Id… -p @buyer-key --wait`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		signingKey, err := signingKeyOrPrompt(releasePrivateKey)
		if err != nil {
			return err
		}
		// The on-chain caller is whoever signs, so derive it from the signing key
		// rather than taking a separate flag.
		caller, err := addressFromKey(signingKey)
		if err != nil {
			return err
		}
		client := newClient()
		ctx := context.Background()
		idInput, err := pickPaymentID(ctx, client, args, "release", signingKey)
		if err != nil {
			return err
		}
		rail0Id := idInput
		if err := confirmDestructive(fmt.Sprintf("Release payment %s? This returns the uncaptured escrow to the payer.", shortID(rail0Id))); err != nil {
			return err
		}
		return ui.RunAPIWithMessage(actionLabel("Releasing…"), func() (any, error) {
			sc, err := ensureSignerFor(ctx, client, rail0Id, signingKey, "release")
			if err != nil {
				return nil, err
			}
			prep, err := prepareOp(ctx, client, rail0Id, rail0.OpRelease, rail0.PrepareRequest{From: caller})
			if err != nil {
				return nil, err
			}
			if replayedPastPending(prep) {
				return resumeReplayed(ctx, client, rail0Id, sc.payment.ChainID, "release", prep)
			}
			if err := sc.verify(prep.UnsignedTransaction); err != nil {
				return nil, err
			}
			signedTx, err := signTx(prep.UnsignedTransaction, signingKey)
			if err != nil {
				return nil, fmt.Errorf("sign: %w", err)
			}
			return submitThenWait(ctx, client, rail0Id, sc.payment.ChainID, "release", func() (any, error) {
				return client.Payments.Release(ctx, rail0Id,
					rail0.SubmitTransactionRequest{SignedTransaction: signedTx})
			})
		})
	},
}

// ── payments refund ───────────────────────────────────────────────────────────

var refundAmount string
var refundPrivateKey string
var refundReason string
var refundNote string

// refundReasons backs shell completion only, like webhookTopics: the gateway validates the
// code on phase 1, before anything is signed, and its list can grow.
var refundReasons = []string{
	string(rail0.RefundReasonRequestedByCustomer),
	string(rail0.RefundReasonOrderCancelled),
	string(rail0.RefundReasonReturned),
	string(rail0.RefundReasonOutOfStock),
	string(rail0.RefundReasonDuplicate),
	string(rail0.RefundReasonFraudulent),
	string(rail0.RefundReasonOther),
}

var paymentsRefundCmd = &cobra.Command{
	Use:   "refund <rail0Id>",
	Short: "Refund a payment (prepare, sign, and broadcast)",
	Long: `Prepare the transaction that calls refund() on the RAIL0 contract,
pulling refundAmount from the payee and returning it to the payer.

The payment must be in 'charged', 'captured', or 'partially_captured' status
with a positive refundableAmount. Partial refunds are supported: pass --amount
less than refundableAmount.

No separate approval step is needed: the CLI signs the payee's EIP-3009
ReceiveWithAuthorization payload locally with the same key, so the refund
funds are pulled from the payee without a prior allowance grant.

--reason and --note say why, and are optional. Both are kept by the gateway, not
on-chain, and BOTH PARTIES can read them: the payer sees them on the refund
transaction. --reason is one of requested_by_customer, order_cancelled, returned,
out_of_stock, duplicate, fraudulent, other; --note is at most 255 characters. The
gateway checks them before anything is signed (422 unknown_refund_reason /
invalid_refund_note). A re-run that finds the refund already prepared under the
same --idempotency-key keeps the reason and note it was prepared with.

The API returns 202 immediately: broadcasting is not settling. Add -w/--wait to
block until the operation confirms on-chain (or fails) and exit non-zero if it
didn't land.

Note that the payment STATUS advances to "refunded" only when the payment is
fully settled (both escrow and refundable drained); a partial refund leaves it
unchanged. This does not weaken --wait: it waits on THIS operation's transaction
reaching confirmed or failed, not on a status change — so it settles a partial
refund correctly, where waiting for a new status would hang until the deadline.

Pass --private-key (-p): the CLI signs locally and broadcasts in one step.`,
	Example: `  # Full refund
  rail0 payments refund 0xrail0Id… --amount 1.00 -p @merchant-key --wait

  # Partial refund
  rail0 payments refund 0xrail0Id… --amount 0.25 -p @merchant-key --wait

  # Say why (the payer can read both)
  rail0 payments refund 0xrail0Id… --amount 1.00 --reason returned --note "Size too small" -p @merchant-key`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		signingKey, err := signingKeyOrPrompt(refundPrivateKey)
		if err != nil {
			return err
		}
		client := newClient()
		ctx := context.Background()
		idInput, err := pickPaymentID(ctx, client, args, "refund", signingKey)
		if err != nil {
			return err
		}
		rail0Id := idInput
		// Same local check as capture — see the note there. (#61)
		if refundAmount == "" {
			refundAmount, err = promptValidated("Amount", "decimal in token units (e.g. 1.00)", false, validateAmount)
			if err != nil {
				return err
			}
		}
		if err := validateAmount(refundAmount); err != nil {
			return err
		}
		if err := confirmDestructive(fmt.Sprintf("Refund payment %s? This sends funds back to the payer.", shortID(rail0Id))); err != nil {
			return err
		}
		// Sent on both phases: the first is where a bad one is refused, before the payee
		// signs anything; the second is the one the gateway stores.
		reason := rail0.RefundReason(strings.TrimSpace(refundReason))
		note := strings.TrimSpace(refundNote)
		return ui.RunAPIWithMessage(actionLabel("Refunding…"), func() (any, error) {
			// Phase 1: get the EIP-712 ReceiveWithAuthorization signing payload.
			// Omitting the signature returns a Transaction whose SigningPayload is set.
			sc, err := ensureSignerFor(ctx, client, rail0Id, signingKey, "refund")
			if err != nil {
				return nil, err
			}
			// Keyed from phase 1 on: the gateway checks the key before anything else,
			// so a re-run whose refund already went out gets the ORIGINAL transaction
			// here instead of a fresh signing payload — which would otherwise be
			// signed, only for phase 2 to hand back that same row anyway.
			phase1, err := prepareOp(ctx, client, rail0Id, rail0.OpRefund, rail0.PrepareRequest{
				Amount: refundAmount, Reason: reason, Note: note,
			})
			if err != nil {
				return nil, err
			}
			if replayedPastPending(phase1) {
				return resumeReplayed(ctx, client, rail0Id, sc.payment.ChainID, "refund", phase1)
			}
			// `refundAmount` is what the user typed. It is the right-hand side of BOTH
			// refund checks, each scaled by the payment's decimals inside the SDK: the
			// authorization's value (want) and the amount the refund() calldata carries.
			want, err := sc.payloadExpectation(refundAmount)
			if err != nil {
				return nil, err
			}
			sc.amount = refundAmount
			// A replayed row still `pending` already carries the unsigned tx with the
			// authorization embedded: finish it rather than asking for a new signature.
			if idempotencyKey != "" && phase1.ID != "" && phase1.SigningPayload == nil {
				if err := sc.verify(phase1.UnsignedTransaction); err != nil {
					return nil, err
				}
				signedTx, err := signTx(phase1.UnsignedTransaction, signingKey)
				if err != nil {
					return nil, fmt.Errorf("sign tx: %w", err)
				}
				return submitThenWait(ctx, client, rail0Id, sc.payment.ChainID, "refund", func() (any, error) {
					return client.Payments.Refund(ctx, rail0Id,
						rail0.SubmitTransactionRequest{SignedTransaction: signedTx})
				})
			}
			if phase1.SigningPayload == nil {
				return nil, errors.New("refund prepare did not return a signing_payload")
			}

			// This is the payload the whole guard exists for: a ReceiveWithAuthorization
			// is honoured by the token itself, so an endpoint that answered with the
			// payee's whole balance as `value` used to get exactly that signed. Verify,
			// then sign it (payee key).
			v, r, s, err := signRefundPayload(phase1.SigningPayload, signingKey, want)
			if err != nil {
				return nil, err
			}
			// Combine V/R/S into a single 65-byte 0x-prefixed signature for phase 2.
			signature := "0x" + r[2:] + s[2:] + fmt.Sprintf("%02x", v)

			// Phase 2: submit the signature → get the unsigned transaction with the
			// EIP-3009 authorization embedded.
			phase2, err := prepareOp(ctx, client, rail0Id, rail0.OpRefund, rail0.PrepareRequest{
				Amount:    refundAmount,
				Signature: signature,
				Reason:    reason,
				Note:      note,
			})
			if err != nil {
				return nil, fmt.Errorf("refund prepare phase 2: %w", err)
			}

			// Sign the unsigned EIP-1559 transaction and broadcast.
			if err := sc.verify(phase2.UnsignedTransaction); err != nil {
				return nil, err
			}
			signedTx, err := signTx(phase2.UnsignedTransaction, signingKey)
			if err != nil {
				return nil, fmt.Errorf("sign tx: %w", err)
			}
			return submitThenWait(ctx, client, rail0Id, sc.payment.ChainID, "refund", func() (any, error) {
				return client.Payments.Refund(ctx, rail0Id,
					rail0.SubmitTransactionRequest{SignedTransaction: signedTx})
			})
		})
	},
}

// ── payments dispute ───────────────────────────────────────────────────────

var disputeReason string
var disputePrivateKey string
var closeDisputeReason string
var closeDisputePrivateKey string

var paymentsDisputeCmd = &cobra.Command{
	Use:   "dispute <rail0Id>",
	Short: "Open a dispute (payer-submitted, signal-only): prepare, sign, broadcast",
	Long: `Prepare the transaction that calls dispute() on the RAIL0 contract, then
sign and submit it like any other operation (the gateway broadcasts it).

Disputes are payer-driven and signal-only: they move no money. Only the payer
may dispute, while the refund window is open and the merchant holds the funds.

A reason is optional: --reason takes a code from the gateway's dispute-reason
dictionary (e.g. not_received, duplicate, other) or exactly its bytes32. It is
checked locally before anything is sent. Leave it out to open the dispute with
no reason (the zero bytes32, read back as "No reason given"); on a terminal,
leaving it out offers the list with "No reason" first. 'rail0 disputes reasons'
lists the codes and what they mean.

Signal-only does not mean instant: it is still an on-chain transaction, so the
API returns 202 and the dispute is not visible until it confirms. Add -w/--wait
to block until it does (or fails).

Pass --private-key (-p): the CLI signs locally with the payer key and broadcasts.`,
	Example: `  rail0 payments dispute 0xrail0Id… -p @buyer-key --reason not_received --wait`,
	Args:    cobra.MaximumNArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		// A bad --reason is a typo: fail before any prompt, key or request.
		if disputeReason != "" {
			if _, err := openDisputeReasons.resolve(disputeReason); err != nil {
				return err
			}
		}
		signingKey, err := signingKeyOrPrompt(disputePrivateKey)
		if err != nil {
			return err
		}
		client := newClient()
		ctx := context.Background()
		idInput, err := pickPaymentID(ctx, client, args, "dispute", signingKey)
		if err != nil {
			return err
		}
		rail0Id := idInput
		reason, err := openDisputeReasons.orPick(disputeReason)
		if err != nil {
			return err
		}
		openDisputeReasons.report(reason)
		// An on-chain, gas-burning action the counterparty sees — not undoable
		// except by explicitly closing the dispute. (#104)
		if err := confirmDestructive(fmt.Sprintf("Open a dispute on payment %s (reason: %s)? This is an on-chain action the merchant will see.", shortID(rail0Id), reasonLabel(reason))); err != nil {
			return err
		}
		return ui.RunAPIWithMessage(actionLabel("Opening dispute…"), func() (any, error) {
			sc, err := ensureSignerFor(ctx, client, rail0Id, signingKey, "dispute")
			if err != nil {
				return nil, err
			}
			key, err := operationKey()
			if err != nil {
				return nil, err
			}
			prep, err := client.Payments.DisputePrepareWithKey(ctx, rail0Id, key, reason)
			if err != nil {
				return nil, err
			}
			if replayedPastPending(prep) {
				return resumeReplayed(ctx, client, rail0Id, sc.payment.ChainID, "dispute", prep)
			}
			if err := sc.verify(prep.UnsignedTransaction); err != nil {
				return nil, err
			}
			signedTx, err := signTx(prep.UnsignedTransaction, signingKey)
			if err != nil {
				return nil, fmt.Errorf("sign: %w", err)
			}
			return submitThenWait(ctx, client, rail0Id, sc.payment.ChainID, "dispute", func() (any, error) {
				return client.Payments.Dispute(ctx, rail0Id,
					rail0.SubmitTransactionRequest{SignedTransaction: signedTx})
			})
		})
	},
}

var paymentsDisputeCloseCmd = &cobra.Command{
	Use:   "close <rail0Id>",
	Short: "Close a dispute (payer only): prepare, sign, broadcast",
	Long: `Prepare the transaction that calls closeDispute() on the RAIL0 contract, then
sign and submit it like any other operation.

Only the PAYER may withdraw a dispute — a merchant cannot dismiss one. The
merchant's only way to close a dispute is a full 'refund', which closes it
automatically. A withdrawn dispute can be reopened while the refund window is
open.

A reason is optional; when given it comes from the CLOSE list
(resolved_with_merchant, withdrawn, item_received, other) or is exactly its
bytes32 — not the open list. full_refund is recorded by the protocol when a
refund closes the dispute and can't be chosen. Leave --reason out to close with
no reason ("No reason given"); on a terminal, leaving it out offers the list with
"No reason" first. 'rail0 disputes reasons --kind close' lists the codes.

Like 'dispute', this is an on-chain transaction: the API returns 202 and the
close is not visible until it confirms. Add -w/--wait to block until it does
(or fails).

Pass --private-key (-p): the CLI signs locally with the payer key and broadcasts.`,
	Example: `  rail0 payments dispute close 0xrail0Id… -p @buyer-key --reason withdrawn --wait`,
	Args:    cobra.MaximumNArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		if closeDisputeReason != "" {
			if _, err := closeDisputeReasons.resolve(closeDisputeReason); err != nil {
				return err
			}
		}
		signingKey, err := signingKeyOrPrompt(closeDisputePrivateKey)
		if err != nil {
			return err
		}
		client := newClient()
		ctx := context.Background()
		idInput, err := pickPaymentID(ctx, client, args, "close dispute", signingKey)
		if err != nil {
			return err
		}
		rail0Id := idInput
		reason, err := closeDisputeReasons.orPick(closeDisputeReason)
		if err != nil {
			return err
		}
		closeDisputeReasons.report(reason)
		// Closing is on-chain too, and reopening requires a fresh dispute. (#104)
		if err := confirmDestructive(fmt.Sprintf("Close the dispute on payment %s (reason: %s)?", shortID(rail0Id), reasonLabel(reason))); err != nil {
			return err
		}
		return ui.RunAPIWithMessage(actionLabel("Closing dispute…"), func() (any, error) {
			sc, err := ensureSignerFor(ctx, client, rail0Id, signingKey, "close dispute")
			if err != nil {
				return nil, err
			}
			key, err := operationKey()
			if err != nil {
				return nil, err
			}
			prep, err := client.Payments.CloseDisputePrepareWithKey(ctx, rail0Id, key, reason)
			if err != nil {
				return nil, err
			}
			if replayedPastPending(prep) {
				return resumeReplayed(ctx, client, rail0Id, sc.payment.ChainID, "close_dispute", prep)
			}
			if err := sc.verify(prep.UnsignedTransaction); err != nil {
				return nil, err
			}
			signedTx, err := signTx(prep.UnsignedTransaction, signingKey)
			if err != nil {
				return nil, fmt.Errorf("sign: %w", err)
			}
			return submitThenWait(ctx, client, rail0Id, sc.payment.ChainID, "close_dispute", func() (any, error) {
				return client.Payments.CloseDispute(ctx, rail0Id,
					rail0.SubmitTransactionRequest{SignedTransaction: signedTx})
			})
		})
	},
}

var (
	disputesStatus  string
	disputesSort    string
	disputesPage    int
	disputesPerPage int
)

var paymentsDisputesCmd = &cobra.Command{
	Use:   "disputes <rail0Id>",
	Short: "List a payment's dispute open/close history",
	Args:  cobra.ExactArgs(1),
	Example: `  rail0 payments disputes 0xrail0Id…
  rail0 payments disputes 0xrail0Id… --status open`,
	RunE: func(_ *cobra.Command, args []string) error {
		return ui.RunAPI(func() (any, error) {
			ctx := context.Background()
			client := newReadClient()
			id := args[0]
			resp, err := client.Payments.Disputes(ctx, id,
				rail0.ListDisputesParams{Status: disputesStatus, Sort: disputesSort, Page: disputesPage, PerPage: disputesPerPage})
			if err != nil {
				return nil, err
			}
			return paged(table(resp.Data, disputeColumns), resp.Meta), nil
		})
	},
}

// ── init ──────────────────────────────────────────────────────────────────────

func init() {
	// payments create — creates the payment and signs it with the payer's key
	signCreateFlags.addTo(paymentsCreateCmd)
	paymentsCreateCmd.Flags().StringVarP(&signPrivateKey, "private-key", "p", "",
		"Payer's secp256k1 private key (0x-prefixed hex); creates the payment and signs locally")
	paymentsCreateCmd.Flags().StringVar(&signPrivateKey, "pk", "", "Alias for --private-key")
	_ = paymentsCreateCmd.Flags().MarkHidden("pk")
	paymentsCreateCmd.Flags().StringVar(&signCreateIdempotencyKey, "idempotency-key", "",
		"Replay-safety key (default: a fresh one per invocation). Reuse it to retry the SAME create without minting a second payment")
	paymentsCmd.AddCommand(paymentsCreateCmd)

	// payments sign — deposits the payer signature on an already-created payment
	paymentsSignCmd.Flags().StringVarP(&signPrivateKey, "private-key", "p", "",
		"Payer's secp256k1 private key (0x-prefixed hex); signs locally, the key never leaves this machine")
	paymentsSignCmd.Flags().StringVar(&signPrivateKey, "pk", "", "Alias for --private-key")
	_ = paymentsSignCmd.Flags().MarkHidden("pk")
	paymentsCmd.AddCommand(paymentsSignCmd)

	// payments get
	paymentsCmd.AddCommand(paymentsGetCmd)

	// payments update
	paymentsUpdateCmd.Flags().StringVarP(&paymentsUpdateDescription, "description", "d", "",
		"New description (max 255 characters)")
	paymentsUpdateCmd.Flags().BoolVar(&paymentsUpdateClear, "clear", false, "Remove the description")
	paymentsUpdateCmd.Flags().StringVar(&paymentsUpdateNote, "note", "", "The payee's internal note, never shown to the payer (\"\" clears it)")
	paymentsUpdateCmd.Flags().StringVar(&paymentsUpdateReference, "reference", "", "The payment's identifier in your own system (\"\" clears it and its origin)")
	paymentsUpdateCmd.Flags().StringVar(&paymentsUpdateReferenceOrigin, "reference-origin", "", "Which system the reference comes from: a lowercase slug, e.g. commercelayer")
	paymentsUpdateCmd.MarkFlagsMutuallyExclusive("description", "clear")
	paymentsCmd.AddCommand(paymentsUpdateCmd)

	// payments list
	paymentsListCmd.Flags().StringVar(&paymentsListSort, "sort", "", "Sort fields (e.g. -created_at,amount)")
	// StringSlice, so --status repeats and also accepts a comma-separated list.
	paymentsListCmd.Flags().StringSliceVar(&paymentsListStatuses, "status", nil,
		"Filter by payment status; repeat or comma-separate for any of several (e.g. authorized,partially_captured)")
	paymentsListCmd.Flags().StringVar(&paymentsListMode, "mode", "", "Filter by mode (authorize or charge)")
	paymentsListCmd.Flags().StringVar(&paymentsListPayer, "payer", "", "Filter by payer: a 0x address, or @name from 'rail0 aliases'")
	paymentsListCmd.Flags().StringVar(&paymentsListPayee, "payee", "", "Filter by payee: a 0x address, or @name from 'rail0 aliases'")
	paymentsListCmd.Flags().StringVar(&paymentsListToken, "token", "", "Filter by token contract address ('rail0 tokens' lists them)")
	addChainFlag(paymentsListCmd, &paymentsListChainID, "", "Filter by chain")
	paymentsListCmd.Flags().BoolVar(&paymentsListDisputed, "disputed", false, "Filter by whether an open dispute exists")
	paymentsListCmd.Flags().StringVar(&paymentsListMinAmount, "min-amount", "",
		"Minimum amount as a decimal in token units (inclusive); needs --chain and --token")
	paymentsListCmd.Flags().StringVar(&paymentsListMaxAmount, "max-amount", "",
		"Maximum amount as a decimal in token units (inclusive); needs --chain and --token")
	paymentsListCmd.Flags().StringVar(&paymentsListCreatedFrom, "created-from", "", "Only payments created at/after this ISO-8601 time")
	paymentsListCmd.Flags().StringVar(&paymentsListCreatedTo, "created-to", "", "Only payments created at/before this ISO-8601 time")
	paymentsListCmd.Flags().StringVar(&paymentsListOperation, "operation", "",
		"Only payments with at least one transaction of this operation (e.g. dispute, refund)")
	paymentsListCmd.Flags().StringVar(&paymentsListRail0ID, "rail0-id", "", "Filter by the logical on-chain payment id (0x…)")
	paymentsListCmd.Flags().BoolVar(&paymentsListCSV, "csv", false, "Write the payments as CSV instead of JSON (with --all: every page)")
	paymentsListCmd.Flags().StringVar(&paymentsListReference, "reference", "", "Filter by the payment's identifier in the merchant's own system (exact)")
	paymentsListCmd.Flags().StringVar(&paymentsListRefOrigin, "reference-origin", "", "Filter by the system the reference comes from")
	_ = paymentsListCmd.RegisterFlagCompletionFunc("operation", fixedCompletions(transactionOperations...))
	paymentsListCmd.Flags().IntVar(&paymentsListPage, "page", 0, "Page number (1-based)")
	paymentsListCmd.Flags().IntVar(&paymentsListPerPage, "per-page", 0, "Results per page")
	paymentsListCmd.Flags().BoolVar(&paymentsListAll, "all", false, "Fetch every page (ignores --page)")
	paymentsListCmd.Flags().StringVar(&paymentsListScope, "scope", "", "mine (default): your wallet's payments; all: every payment on the gateway (admin only)")
	paymentsListCmd.Flags().StringVar(&paymentsListAccount, "account", "", "With --scope all: payments whose payee is one of this account's wallets")
	paymentsListCmd.Flags().BoolVar(&paymentsListHasError, "has-error", false, "With --scope all: payments carrying a last_error_code (--has-error=false: none)")
	paymentsListCmd.Flags().DurationVar(&paymentsListExpiringWithin, "expiring-within", 0, "With --scope all: authorized payments whose hold lapses within this duration (e.g. 24h; max 90 days)")
	_ = paymentsListCmd.RegisterFlagCompletionFunc("scope", fixedCompletions("mine", "all"))
	_ = paymentsListCmd.RegisterFlagCompletionFunc("status", fixedListCompletions(paymentStatuses...))
	_ = paymentsListCmd.RegisterFlagCompletionFunc("mode", fixedCompletions("authorize", "charge"))
	_ = paymentsListCmd.RegisterFlagCompletionFunc("payer", completeAliasNames)
	_ = paymentsListCmd.RegisterFlagCompletionFunc("payee", completeAliasNames)
	paymentsCmd.AddCommand(paymentsListCmd)

	// payments transactions
	paymentsTransactionsCmd.Flags().StringVar(&paymentsTransactionsSort, "sort", "", "Sort fields: created_at, updated_at, block_number, confirmed_at (prefix - for descending, comma-separated)")
	paymentsTransactionsCmd.Flags().StringVar(&paymentsTransactionsOperation, "operation", "",
		"Filter by operation ("+strings.Join(transactionOperations, ", ")+")")
	paymentsTransactionsCmd.Flags().StringSliceVar(&paymentsTransactionsStatuses, "status", nil,
		"Filter by transaction status ("+strings.Join(transactionStatuses, ", ")+"); repeat or comma-separate for any of several")
	_ = paymentsTransactionsCmd.RegisterFlagCompletionFunc("operation", fixedCompletions(transactionOperations...))
	_ = paymentsTransactionsCmd.RegisterFlagCompletionFunc("status", fixedListCompletions(transactionStatuses...))
	paymentsTransactionsCmd.Flags().IntVar(&paymentsTransactionsPage, "page", 0, "Page number (1-based)")
	paymentsTransactionsCmd.Flags().IntVar(&paymentsTransactionsPerPage, "per-page", 0, "Results per page")
	paymentsCmd.AddCommand(paymentsTransactionsCmd)

	// payments authorize
	addSigningFlags(paymentsAuthorizeCmd, &authorizePrivateKey)
	addWaitFlags(paymentsAuthorizeCmd)
	paymentsCmd.AddCommand(paymentsAuthorizeCmd)

	// payments charge
	addSigningFlags(paymentsChargeCmd, &chargePrivateKey)
	addWaitFlags(paymentsChargeCmd)
	addYesFlag(paymentsChargeCmd)
	paymentsCmd.AddCommand(paymentsChargeCmd)

	// payments capture
	paymentsCaptureCmd.Flags().StringVarP(&captureAmount, "amount", "a", "",
		"Amount to capture as a decimal in token units (e.g. 1.00); > 0 and ≤ the last confirmed capturable")
	addSigningFlags(paymentsCaptureCmd, &capturePrivateKey)
	addWaitFlags(paymentsCaptureCmd)
	addYesFlag(paymentsCaptureCmd)
	paymentsCmd.AddCommand(paymentsCaptureCmd)

	// payments void
	addSigningFlags(paymentsVoidCmd, &voidPrivateKey)
	addWaitFlags(paymentsVoidCmd)
	addYesFlag(paymentsVoidCmd)
	paymentsCmd.AddCommand(paymentsVoidCmd)

	// payments release
	addSigningFlags(paymentsReleaseCmd, &releasePrivateKey)
	addWaitFlags(paymentsReleaseCmd)
	addYesFlag(paymentsReleaseCmd)
	paymentsCmd.AddCommand(paymentsReleaseCmd)

	// payments refund
	paymentsRefundCmd.Flags().StringVarP(&refundAmount, "amount", "a", "",
		"Amount to refund as a decimal in token units (e.g. 1.00); > 0 and ≤ refundable")
	paymentsRefundCmd.Flags().StringVar(&refundReason, "reason", "",
		"Optional. Why the refund is made: a code, e.g. returned or duplicate; the payer can read it")
	paymentsRefundCmd.Flags().StringVar(&refundNote, "note", "",
		"Optional. A short message to the payer, at most 255 characters")
	_ = paymentsRefundCmd.RegisterFlagCompletionFunc("reason", fixedCompletions(refundReasons...))
	addSigningFlags(paymentsRefundCmd, &refundPrivateKey)
	addWaitFlags(paymentsRefundCmd)
	addYesFlag(paymentsRefundCmd)
	paymentsCmd.AddCommand(paymentsRefundCmd)

	// payments dispute / dispute close / disputes
	addSigningFlags(paymentsDisputeCmd, &disputePrivateKey)
	addWaitFlags(paymentsDisputeCmd)
	addYesFlag(paymentsDisputeCmd)
	paymentsDisputeCmd.Flags().StringVar(&disputeReason, "reason", "",
		"Optional. Why the dispute is opened: a code from 'rail0 disputes reasons' (open list) or its bytes32; omit for no reason")
	_ = paymentsDisputeCmd.RegisterFlagCompletionFunc("reason", fixedCompletions(openDisputeReasons.codes()...))
	addSigningFlags(paymentsDisputeCloseCmd, &closeDisputePrivateKey)
	addWaitFlags(paymentsDisputeCloseCmd)
	addYesFlag(paymentsDisputeCloseCmd)
	paymentsDisputeCloseCmd.Flags().StringVar(&closeDisputeReason, "reason", "",
		"Optional. Why the dispute is closed: a code from 'rail0 disputes reasons' (close list) or its bytes32; omit for no reason")
	_ = paymentsDisputeCloseCmd.RegisterFlagCompletionFunc("reason", fixedCompletions(closeDisputeReasons.codes()...))
	paymentsDisputeCmd.AddCommand(paymentsDisputeCloseCmd)
	paymentsCmd.AddCommand(paymentsDisputeCmd)
	paymentsDisputesCmd.Flags().StringVar(&disputesStatus, "status", "", "Filter by dispute status: open or closed")
	paymentsDisputesCmd.Flags().StringVar(&disputesSort, "sort", "", "Sort fields (e.g. -opened_at)")
	paymentsDisputesCmd.Flags().IntVar(&disputesPage, "page", 0, "Page number (1-based)")
	paymentsDisputesCmd.Flags().IntVar(&disputesPerPage, "per-page", 0, "Results per page")
	paymentsCmd.AddCommand(paymentsDisputesCmd)
}
