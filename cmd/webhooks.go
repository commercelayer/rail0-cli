package cmd

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	rail0 "github.com/commercelayer/rail0-go"
	"github.com/rail0/cli/internal/ui"
	"github.com/spf13/cobra"
)

var webhooksCmd = &cobra.Command{
	Use:   "webhooks",
	Short: "Webhook subscription management (requires login)",
	Example: `  rail0 webhooks list
  rail0 webhooks create --name "order hook" \
    --callback-url https://example.com/hook -t payments.captured -t payments.refunded
  rail0 webhooks event-callbacks whk_abc123 --status failed   # why isn't it arriving?
  rail0 webhooks redeliver whk_abc123 <callback_id>           # replay a lost event`,
	Long: `Manage webhook subscriptions for the authenticated account.

A webhook subscribes to one or more payment-lifecycle topics and delivers a
signed callback to your endpoint. One subscription means ONE shared secret and
ONE circuit breaker however many topics it carries, and each delivery names the
event that fired in X-Rail0-Topic — so four events on one endpoint is one
subscription, not four to keep in step. The secret is returned only once, on
create and rotate-secret.

Two subscriptions for the same callback URL must not overlap: the same event
arriving twice under two different secrets is indistinguishable from a duplicate
at the receiving end, so the gateway refuses it and names the topic that
collided.

A webhook delivers only when it is active, and there are TWO independent ways
for it to stop being active:

  disabled       you turned it off              → 'enable' brings it back
  circuit open   10 consecutive failed events   → 'reset-circuit', and
                 tripped the breaker              nothing else, brings it back

They are not interchangeable. A tripped breaker also marks the webhook
disabled, so 'enable' appears to work — it returns 200 — while the webhook
stays silent, because the breaker is still open. Read 'active' in the response
rather than trusting the exit code: it is false whenever either switch is off,
and 'circuit_state' says which.

Topics (-t/--topic completes them):

  payments.created, payments.signed, payments.authorized, payments.charged,
  payments.captured, payments.voided, payments.released, payments.refunded,
  payments.expired, payments.failed, payments.disputed, payments.dispute_closed
                                   a payment's lifecycle, one event per transition
  payments.authorization_expiring  a WARNING, not a transition: fires once, while
                                   there is still time to capture, when an
                                   authorization with capturable funds is about to
                                   lapse (inside the gateway's
                                   AUTHORIZATION_EXPIRING_NOTICE window, 24h by
                                   default). The status does not change; a window
                                   that already closed sends payments.expired.
  payouts.confirmed                a payout's transfer was mined with the expected
                                   ERC-20 Transfer
  payouts.failed                   a payout failed — its error_code says how
                                   (reverted, dropped, cancelled, …)
  payout_destinations.verified     a payout destination was confirmed`,
}

// webhookTopics is the topic vocabulary, taken from the SDK's constants rather than
// spelled out here. It backs shell completion ONLY: the gateway validates topics, and
// refusing one locally would turn a CLI older than the gateway into a CLI that cannot
// subscribe to a new event.
var webhookTopics = []string{
	rail0.TopicPaymentsCreated,
	rail0.TopicPaymentsSigned,
	rail0.TopicPaymentsAuthorized,
	rail0.TopicPaymentsCharged,
	rail0.TopicPaymentsCaptured,
	rail0.TopicPaymentsVoided,
	rail0.TopicPaymentsReleased,
	rail0.TopicPaymentsRefunded,
	rail0.TopicPaymentsAuthorizationExpiring,
	rail0.TopicPaymentsExpired,
	rail0.TopicPaymentsFailed,
	rail0.TopicPaymentsDisputed,
	rail0.TopicPaymentsDisputeClosed,
	rail0.TopicPayoutsConfirmed,
	rail0.TopicPayoutsFailed,
	rail0.TopicPayoutDestinationsVerified,
}

// ── webhooks list ──────────────────────────────────────────────────────────────

var webhooksListTopic string
var webhooksListActive string
var webhooksListCircuit string
var webhooksListSort string
var webhooksListPage int
var webhooksListPerPage int

var webhooksListCmd = &cobra.Command{
	Use:     "list",
	Short:   "List webhooks for the authenticated account",
	Example: `  rail0 webhooks list --topic payments.captured --active true`,
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		p := rail0.ListWebhooksParams{
			Topic:        webhooksListTopic,
			CircuitState: webhooksListCircuit,
			Sort:         webhooksListSort,
			Page:         webhooksListPage,
			PerPage:      webhooksListPerPage,
		}
		active, err := parseBoolFlag(webhooksListActive)
		if err != nil {
			return err
		}
		p.Active = active
		return ui.RunAPI(func() (any, error) {
			resp, err := newReadClient().Webhooks.List(context.Background(), p)
			if err != nil {
				return nil, err
			}
			return paged(table(resp.Data, webhookColumns), resp.Meta), nil
		})
	},
}

// ── webhooks get ────────────────────────────────────────────────────────────────

var webhooksGetCmd = &cobra.Command{
	Use:     "get <webhook_id>",
	Short:   "Fetch a single webhook",
	Example: `  rail0 webhooks get whk_abc123`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return ui.RunAPI(func() (any, error) {
			return newReadClient().Webhooks.Get(context.Background(), args[0])
		})
	},
}

// ── webhooks create ──────────────────────────────────────────────────────────────

var webhooksCreateName string
var webhooksCreateURL string
var webhooksCreateTopics []string

var webhooksCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Register a new webhook (returns the one-time shared secret)",
	Long: `Register a webhook for one or more topics on the logged-in account.

Repeat -t/--topic for each event, or pass them comma-separated. They share one
secret and one circuit breaker, which is the point: a per-topic subscription
means a key to verify against and a rotation to coordinate for each one.

The response carries the shared SECRET, and it is the only time it is shown:
the gateway stores a hash, not the value, so it cannot be read back. Capture it
now — 'rotate-secret' issues a new one, which is the recovery, not a lookup.

With -q/--quiet the command prints the secret rather than the id, since the id can
be looked up again ('webhooks list') and the secret cannot.

An account holds at most 20 webhooks (the gateway's WEBHOOKS_PER_ACCOUNT default).
Past the limit the create is refused with 422 webhook_limit_reached. Disabled
webhooks count toward it, deleted ones do not: delete one ('webhooks delete'), or
add topics to an existing webhook ('webhooks update') instead.

Use the secret to verify the X-Rail0-Signature header on each delivery. A
delivery whose signature you cannot verify should be treated as untrusted, not
as a malformed request.`,
	Example: `  rail0 webhooks create --name "order lifecycle" \
    --callback-url https://example.com/hook \
    -t payments.authorized -t payments.captured -t payments.voided -t payments.refunded

  # warned before an uncaptured authorization lapses
  rail0 webhooks create --name "capture reminder" \
    --callback-url https://example.com/hook -t payments.authorization_expiring`,
	RunE: func(cmd *cobra.Command, args []string) error {
		req := rail0.CreateWebhookRequest{
			Name:        webhooksCreateName,
			CallbackURL: webhooksCreateURL,
			Topics:      webhooksCreateTopics,
		}
		return ui.RunAPI(func() (any, error) {
			return newClient().Webhooks.Create(context.Background(), req)
		})
	},
}

// ── webhooks update ──────────────────────────────────────────────────────────────

var webhooksUpdateName string
var webhooksUpdateURL string
var webhooksUpdateTopics []string

var webhooksUpdateCmd = &cobra.Command{
	Use:   "update <webhook_id>",
	Short: "Update a webhook's name, callback URL, or topics",
	Long: `Change a webhook's name, callback URL, or topics in place. The id and the shared
secret are kept, so the receiver keeps verifying with the secret it already has.

--topic REPLACES the whole set, which is also how a topic is REMOVED: pass the
ones you want to keep. Adding one means passing the existing topics plus the new
one, so read them first with 'webhooks get <id>'.

This does NOT change whether the webhook is active. Repointing a broken webhook
at a URL that works leaves it exactly as inactive as it was — which is the
second half of the repair sequence worth knowing:

  1. 'webhooks event-callbacks <id> --status failed'   what was it failing on
  2. 'webhooks update <id> --callback-url …'           fix it
  3. 'webhooks reset-circuit <id>'                     let it deliver again
  4. 'webhooks redeliver <id> <callback_id>'           replay what was lost

Step 3 is not optional after a tripped breaker, and doing it before step 2 just
spends another 10 events reopening it. Step 4 replays one failed attempt's
payload per call; skipping step 3 makes the replay drop silently.`,
	Example: `  rail0 webhooks update whk_abc123 --callback-url https://example.com/new`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		req, err := webhookUpdateRequest(cmd)
		if err != nil {
			return err
		}
		return ui.RunAPI(func() (any, error) {
			return newClient().Webhooks.Update(context.Background(), args[0], req)
		})
	},
}

// webhookUpdateRequest builds the PATCH from the flags that were PASSED. A blank value is
// refused rather than dropped (`--topic "$TOPICS"` with the variable unset): the request
// leaves blanks out, so the gateway answered 200 with the webhook unchanged and the
// command read as done. Same rule as `account update`.
func webhookUpdateRequest(cmd *cobra.Command) (rail0.UpdateWebhookRequest, error) {
	var req rail0.UpdateWebhookRequest
	changed := cmd.Flags().Changed
	if changed("name") {
		if req.Name = strings.TrimSpace(webhooksUpdateName); req.Name == "" {
			return req, usagef("--name cannot be empty")
		}
	}
	if changed("callback-url") {
		if req.CallbackURL = strings.TrimSpace(webhooksUpdateURL); req.CallbackURL == "" {
			return req, usagef("--callback-url cannot be empty")
		}
	}
	if changed("topic") {
		for _, t := range webhooksUpdateTopics {
			if t = strings.TrimSpace(t); t == "" {
				return req, usagef("--topic cannot be empty")
			}
			req.Topics = append(req.Topics, t)
		}
		if len(req.Topics) == 0 {
			return req, usagef("--topic cannot be empty")
		}
	}
	if req.Name == "" && req.CallbackURL == "" && len(req.Topics) == 0 {
		return req, usagef("nothing to update: pass --name, --callback-url and/or --topic")
	}
	return req, nil
}

// ── webhooks enable / disable / rotate-secret / reset-circuit ─────────────────────

var webhooksEnableCmd = &cobra.Command{
	Use:   "enable <webhook_id>",
	Short: "Re-enable a disabled webhook",
	Long: `Turn a manually disabled webhook back on.

This clears ONLY the manual disable. If the delivery circuit breaker tripped,
the webhook stays inactive and no delivery goes out — the command still returns
200, so check 'active' in the response rather than the exit code. When it comes
back false with circuit_state "open", the fix is 'reset-circuit'.`,
	Example: `  rail0 webhooks enable whk_abc123`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return ui.RunAPI(func() (any, error) {
			return newClient().Webhooks.Enable(context.Background(), args[0])
		})
	},
}

var webhooksDisableCmd = &cobra.Command{
	Use:   "disable <webhook_id>",
	Short: "Disable a webhook",
	Long: `Stop deliveries without deleting the webhook.

Reversible with 'enable', and it keeps the subscription, its id and its secret —
which is what makes it the right tool for a receiver that is down for
maintenance. 'delete' is the permanent form and loses the secret with it.

Note this is only ONE of the two ways a webhook goes inactive; see the circuit
breaker under 'rail0 webhooks --help'.`,
	Example: `  rail0 webhooks disable whk_abc123`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return ui.RunAPI(func() (any, error) {
			return newClient().Webhooks.Disable(context.Background(), args[0])
		})
	},
}

var webhooksRotateSecretCmd = &cobra.Command{
	Use:   "rotate-secret <webhook_id>",
	Short: "Generate a new shared secret (returned once on the response)",
	Long: `Issue a new shared secret for a webhook, returned once on the response.

For a while after the rotation (an hour, unless the gateway is set otherwise) every
delivery carries two signatures: X-Rail0-Signature with the new secret and
X-Rail0-Signature-Previous with the old one. A receiver that checks both keeps
working while it is updated. One that checks only X-Rail0-Signature with the old
secret rejects deliveries until it has the new one, and those count as failed,
which feeds the circuit breaker.

Rotate on suspected exposure, and after anyone who had the secret loses
access.

With -q/--quiet the command prints just the new secret.`,
	Example: `  rail0 webhooks rotate-secret whk_abc123`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		// Gated like every other destructive command. Rotating is not "undoable by
		// rotating back": the previous secret is gone, and from the instant this
		// returns, every live consumer verifying X-Rail0-Signature against the old
		// one rejects deliveries — a silent production break with no undo. The
		// prompt names that consequence rather than just asking "are you sure".
		if err := confirmDestructive(fmt.Sprintf(
			"Rotate the shared secret for webhook %s? Consumers still verifying with the "+
				"current secret will reject deliveries until they are updated.", args[0],
		)); err != nil {
			return err
		}
		return ui.RunAPI(func() (any, error) {
			return newClient().Webhooks.RotateSecret(context.Background(), args[0])
		})
	},
}

var webhooksResetCircuitCmd = &cobra.Command{
	Use:   "reset-circuit <webhook_id>",
	Short: "Reset the delivery circuit breaker and re-enable the webhook",
	Long: `Close the delivery circuit breaker and re-enable the webhook.

The breaker opens after 10 consecutive failed EVENTS (a distinct event, not
each retry of one), and opening it also marks the webhook disabled. Once open
it never closes on its own: a later success cannot close it, because nothing is
delivered while it is open. This command is the only way back, and it clears
the manual disable at the same time — so it works whichever way the webhook
went inactive.

Fix the endpoint FIRST. Resetting a breaker in front of a receiver that is
still failing just spends another 10 events reopening it. 'event-callbacks
<id> --status failed' shows what it was failing on.`,
	Example: `  rail0 webhooks reset-circuit whk_abc123`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return ui.RunAPI(func() (any, error) {
			return newClient().Webhooks.ResetCircuit(context.Background(), args[0])
		})
	},
}

var webhooksTestCmd = &cobra.Command{
	Use:   "test <webhook_id>",
	Short: "Send a test event to the webhook's endpoint and show what it answered",
	Long: `Send one test event to the webhook's callback URL now, and print what the
endpoint did: delivered (a 2xx), the status code and the start of its response
body — or, when no response came, why (a refused address, TLS, a timeout).

The event has topic "webhooks.test", "test": true and no payment, and is signed
and delivered exactly like a real one, so it checks reachability, TLS and your
signature verification without waiting for a real payment. It is not logged in
'event-callbacks', does not count toward the circuit breaker, and works on a
disabled webhook too — test the endpoint before re-enabling it.`,
	Example: `  rail0 webhooks test whk_abc123`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return ui.RunAPI(func() (any, error) {
			return newClient().Webhooks.Test(context.Background(), args[0])
		})
	},
}

// ── webhooks event-callbacks ──────────────────────────────────────────────────────

var webhooksEventsStatus string
var webhooksEventsSort string
var webhooksEventsTopic string
var webhooksEventsPaymentID string
var webhooksEventsSince string
var webhooksEventsUntil string
var webhooksEventsResponseCode string
var webhooksEventsPage int
var webhooksEventsPerPage int

var webhooksEventCallbacksCmd = &cobra.Command{
	Use:   "event-callbacks <webhook_id>",
	Short: "List delivery attempts for a webhook",
	Long: `List the delivery attempts for a webhook — the log to read when a callback did
not arrive.

Each row is one attempt, with its status and the event it carried, so it
answers the two questions worth asking: is the gateway trying at all (no rows
means the event never dispatched — check that the webhook is active and the
topic matches), and if it is, what is the receiver returning.

'--status failed' is the usual starting point, and the one to read before
'reset-circuit'; '--response-code 500' then tells the receiver's crashes apart
from its rate limits. '--payment-id' narrows to one payment, named by either
its UUID or its 0x rail0_id — any payment of the account, whichever of its
wallets it belongs to. The gateway keeps 15 days of attempts; page through them
with --page / --per-page.`,
	Example: `  rail0 webhooks event-callbacks whk_abc123 --status failed
  rail0 webhooks event-callbacks whk_abc123 --topic payments.captured
  rail0 webhooks event-callbacks whk_abc123 --status failed --response-code 500
  rail0 webhooks event-callbacks whk_abc123 --payment-id 0x… --since 2026-01-01T00:00:00Z`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		p := rail0.ListEventCallbacksParams{
			Status:       webhooksEventsStatus,
			Topic:        webhooksEventsTopic,
			PaymentID:    webhooksEventsPaymentID,
			ResponseCode: webhooksEventsResponseCode,
			Since:        webhooksEventsSince,
			Until:        webhooksEventsUntil,
			Sort:         webhooksEventsSort,
			Page:         webhooksEventsPage,
			PerPage:      webhooksEventsPerPage,
		}
		// Checked before any request, so a mistyped id is named here rather than
		// coming back as the gateway's 400.
		if err := validateEventCallbackPaymentID(p.PaymentID); err != nil {
			return err
		}
		return ui.RunAPI(func() (any, error) {
			resp, err := newReadClient().Webhooks.EventCallbacks(context.Background(), args[0], p)
			if err != nil {
				return nil, err
			}
			return paged(table(resp.Data, eventCallbackColumns), resp.Meta), nil
		})
	},
}

// eventCallbackPaymentIDPattern is the gateway's own rule for the payment_id filter:
// either identifier a payment answers to — its UUID (UUID_FORMAT) or its 0x rail0_id
// (BYTES32_FORMAT). The gateway resolves both itself, so the value is passed through
// unchanged.
var eventCallbackPaymentIDPattern = regexp.MustCompile(
	`^(?:[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}|0x[0-9a-fA-F]{64})$`)

// validateEventCallbackPaymentID checks --payment-id locally ("" = no filter).
//
// It replaces a client-side resolution: the CLI used to turn a 0x rail0_id into the
// payment's UUID with Payments.Get, which is readable only by the payment's payer or
// payee — so filtering the account's deliveries by a payment of ANOTHER wallet of the
// same account failed, and every 0x filter cost an extra request. The gateway now
// accepts the rail0_id directly, so the only thing left to do here is refuse a value
// that is neither form, with a message naming both.
func validateEventCallbackPaymentID(id string) error {
	if id == "" || eventCallbackPaymentIDPattern.MatchString(id) {
		return nil
	}
	return usagef("--payment-id %q is neither a payment UUID nor a 0x rail0_id (0x + 64 hex)", id)
}

// ── webhooks redeliver ────────────────────────────────────────────────────────────

var webhooksRedeliverCmd = &cobra.Command{
	Use:   "redeliver <webhook_id> <callback_id>",
	Short: "Replay one recorded delivery attempt's exact payload",
	Long: `Replay a recorded delivery attempt — the way to recover events that were lost
while a webhook was failing.

Every attempt in 'webhooks event-callbacks' stores the payload it sent, and a
redelivery sends THAT payload verbatim: the same embedded event id, so a
receiver that already processed it can deduplicate, under a fresh timestamped
signature signed with the webhook's current secret. <callback_id> is the id of
a row from 'webhooks event-callbacks <webhook_id>'.

The webhook must be active for the replay to go out. A disabled webhook, or one
whose circuit breaker is open, drops the replay silently like any other
delivery — so run 'webhooks enable <id>' or 'webhooks reset-circuit <id>' first
(reset-circuit covers both).

Delivery is asynchronous: the gateway answers 202 with status "queued" once the
replay is accepted, not once it has arrived. Check 'webhooks event-callbacks
<webhook_id>' for the new attempt to see the outcome. A 404 means the webhook or
callback is not this account's, or the attempt was recorded before payloads
were stored — there is nothing to replay. If the gateway's job queue is down the
replay cannot be queued and the command fails with nothing recorded: retry later.`,
	Example: `  rail0 webhooks event-callbacks whk_abc123 --status failed   # pick the callback id
  rail0 webhooks reset-circuit whk_abc123                      # make sure it can deliver
  rail0 webhooks redeliver whk_abc123 7f1c0c8e-1d2b-4c3a-9e8f-0123456789ab`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		return ui.RunAPI(func() (any, error) {
			return newClient().Webhooks.Redeliver(context.Background(), args[0], args[1])
		})
	},
}

// ── webhooks delete ──────────────────────────────────────────────────────────────

var webhooksDeleteCmd = &cobra.Command{
	Use:   "delete <webhook_id>",
	Short: "Remove a webhook",
	Long: `Remove a webhook permanently.

The subscription and its shared secret go with it — there is no undo and no way
to recover the secret, so a recreated webhook needs its receiver reconfigured
with the new one. To stop deliveries reversibly, use 'disable' instead.`,
	Example: `  rail0 webhooks delete whk_abc123`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := confirmDestructive(fmt.Sprintf(
			"Delete webhook %s? Its delivery history goes with it and this cannot be undone.", args[0],
		)); err != nil {
			return err
		}
		return ui.RunAPI(func() (any, error) {
			return nil, newClient().Webhooks.Delete(context.Background(), args[0])
		})
	},
}

// parseBoolFlag turns a "true"/"false"/"" string flag into an *bool, returning
// nil for the empty string (no filter) and an error for any other value.
func parseBoolFlag(s string) (*bool, error) {
	switch s {
	case "":
		return nil, nil
	case "true":
		t := true
		return &t, nil
	case "false":
		f := false
		return &f, nil
	default:
		return nil, usagef("flag must be 'true' or 'false'")
	}
}

func init() {
	webhooksListCmd.Flags().StringVar(&webhooksListTopic, "topic", "",
		"Show subscriptions that INCLUDE this topic (e.g. payments.captured)")
	_ = webhooksListCmd.RegisterFlagCompletionFunc("topic", fixedCompletions(webhookTopics...))
	webhooksListCmd.Flags().StringVar(&webhooksListActive, "active", "", "Filter by active flag ('true' or 'false')")
	webhooksListCmd.Flags().StringVar(&webhooksListCircuit, "circuit-state", "", "Filter by circuit state ('closed' or 'open')")
	webhooksListCmd.Flags().StringVar(&webhooksListSort, "sort", "", "Sort fields (e.g. -created_at)")
	webhooksListCmd.Flags().IntVar(&webhooksListPage, "page", 0, "Page number (1-based)")
	webhooksListCmd.Flags().IntVar(&webhooksListPerPage, "per-page", 0, "Results per page")
	webhooksCmd.AddCommand(webhooksListCmd)

	webhooksCmd.AddCommand(webhooksGetCmd)

	webhooksCreateCmd.Flags().StringVarP(&webhooksCreateName, "name", "n", "", "Human-readable webhook name")
	webhooksCreateCmd.Flags().StringVarP(&webhooksCreateURL, "callback-url", "u", "", "HTTPS endpoint that receives deliveries")
	// StringSlice, so -t repeats and also accepts a comma-separated list.
	webhooksCreateCmd.Flags().StringSliceVarP(&webhooksCreateTopics, "topic", "t", nil,
		"Topic to subscribe to; repeat for several (e.g. -t payments.captured -t payments.refunded)")
	_ = webhooksCreateCmd.MarkFlagRequired("name")
	_ = webhooksCreateCmd.MarkFlagRequired("callback-url")
	_ = webhooksCreateCmd.MarkFlagRequired("topic")
	_ = webhooksCreateCmd.RegisterFlagCompletionFunc("topic", fixedListCompletions(webhookTopics...))
	webhooksCmd.AddCommand(webhooksCreateCmd)

	webhooksUpdateCmd.Flags().StringVarP(&webhooksUpdateName, "name", "n", "", "New webhook name")
	webhooksUpdateCmd.Flags().StringVarP(&webhooksUpdateURL, "callback-url", "u", "", "New callback URL")
	webhooksUpdateCmd.Flags().StringSliceVarP(&webhooksUpdateTopics, "topic", "t", nil,
		"REPLACE the topic set; repeat for several. Omitting a topic removes it")
	_ = webhooksUpdateCmd.RegisterFlagCompletionFunc("topic", fixedListCompletions(webhookTopics...))
	webhooksCmd.AddCommand(webhooksUpdateCmd)

	webhooksCmd.AddCommand(webhooksEnableCmd)
	webhooksCmd.AddCommand(webhooksDisableCmd)
	addYesFlag(webhooksRotateSecretCmd)
	webhooksCmd.AddCommand(webhooksRotateSecretCmd)
	webhooksCmd.AddCommand(webhooksResetCircuitCmd)
	webhooksCmd.AddCommand(webhooksTestCmd)

	webhooksEventCallbacksCmd.Flags().StringVar(&webhooksEventsStatus, "status", "", "Filter by delivery status ('delivered', 'failed')")
	webhooksEventCallbacksCmd.Flags().StringVar(&webhooksEventsTopic, "topic", "", "Filter by event topic (e.g. payments.captured)")
	_ = webhooksEventCallbacksCmd.RegisterFlagCompletionFunc("topic", fixedCompletions(webhookTopics...))
	webhooksEventCallbacksCmd.Flags().StringVar(&webhooksEventsPaymentID, "payment-id", "", "Filter by the payment the delivery is for: its UUID or its 0x rail0_id")
	webhooksEventCallbacksCmd.Flags().StringVar(&webhooksEventsResponseCode, "response-code", "", "Filter by the receiver's exact HTTP response code (e.g. 500)")
	// Without these the log stopped, silently, at the gateway's default page.
	webhooksEventCallbacksCmd.Flags().IntVar(&webhooksEventsPage, "page", 0, "Page number (1-based)")
	webhooksEventCallbacksCmd.Flags().IntVar(&webhooksEventsPerPage, "per-page", 0, "Attempts per page")
	webhooksEventCallbacksCmd.Flags().StringVar(&webhooksEventsSince, "since", "", "Only deliveries at/after this ISO-8601 time")
	webhooksEventCallbacksCmd.Flags().StringVar(&webhooksEventsUntil, "until", "", "Only deliveries at/before this ISO-8601 time")
	webhooksEventCallbacksCmd.Flags().StringVar(&webhooksEventsSort, "sort", "", "Sort fields (e.g. -created_at)")
	webhooksCmd.AddCommand(webhooksEventCallbacksCmd)

	webhooksCmd.AddCommand(webhooksRedeliverCmd)

	addYesFlag(webhooksDeleteCmd)
	webhooksCmd.AddCommand(webhooksDeleteCmd)
}
