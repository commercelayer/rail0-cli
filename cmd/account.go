package cmd

import (
	"context"
	"strconv"
	"strings"
	"time"

	rail0 "github.com/commercelayer/rail0-go"
	"github.com/rail0/cli/internal/ui"
	"github.com/spf13/cobra"
)

// accountCmd reads and edits the account PROFILE — the account row itself (name,
// email, priority-tip fee setting, payment windows), as opposed to `wallets`, which manages the
// addresses under it. Like
// `wallets`, the account id comes from the session (the JWT's account_id claim, the
// one `auth status` prints); --account names another one, which the gateway answers
// only for an admin (anyone else gets 403 not_your_account).
//
// The account's `active` flag is deliberately NOT exposed here: it is the operator's
// field (the gateway refuses it from an owner with 403), and reactivating or parking
// an account belongs on the operator surface: `rail0 admin accounts deactivate|activate`.

var accountID string
var accountUpdateName string
var accountUpdateEmail string
var accountUpdatePriorityTip bool
var accountUpdateAuthTTL string
var accountUpdateRefundTTL string
var accountUpdateEmailNotifications []string

var accountCmd = &cobra.Command{
	Use:   "account",
	Short: "Show or update the signed-in account's profile (shows when run bare)",
	Long: `Read and update the profile of the signed-in account: its id, name, email,
priority-tip setting and timestamps.

Requires a login ('rail0 auth login') by a wallet that belongs to an account — a
wallet-only session has no account to show. The account is the session's own
('rail0 auth status' prints its id); --account reads or updates another one, which
the gateway allows only for an admin (anyone else gets 403 not_your_account).

Run bare, or as 'account get', to show it; 'account update' changes the name,
email, priority tip, payment windows and/or email notifications. The account's active flag is operator-only and is not
settable here (an operator: 'rail0 admin accounts deactivate').`,
	Example: `  rail0 account                          # the signed-in account
  rail0 account get --account 019e748b-… # another account (admin only)
  rail0 account update --email ops@example.com
  rail0 account update --priority-tip=false`,
	Args: cobra.NoArgs,
	RunE: runAccountGet,
}

// ── account get ───────────────────────────────────────────────────────────────

var accountGetCmd = &cobra.Command{
	Use:   "get",
	Short: "Show the account's profile (the same as 'rail0 account')",
	Example: `  rail0 account get
  rail0 account get --account 019e748b-…`,
	Args: cobra.NoArgs,
	RunE: runAccountGet,
}

// runAccountGet is shared by the bare `account` and `account get`, which are the
// same read under two spellings.
func runAccountGet(_ *cobra.Command, _ []string) error {
	account, err := resolveAccountID(accountID)
	if err != nil {
		return err
	}
	return ui.RunAPI(func() (any, error) {
		return newReadClient().Accounts.Get(context.Background(), account)
	})
}

// ── account update ────────────────────────────────────────────────────────────

var accountUpdateCmd = &cobra.Command{
	Use:   "update",
	Short: "Change the account's name, email, priority tip, payment windows and/or email notifications",
	Long: `Change the account's display name, contact email, priority-tip setting,
payment windows and/or email notifications. At least one of --name / --email /
--priority-tip / --auth-ttl / --refund-ttl / --email-notifications is required.

Name and email are unique across accounts: a value another account already holds
is refused with 409. A deactivated account, or a session signed in with a
deactivated wallet, cannot change them (403) — a revoked key must not be able to
redirect the contact email, which is where the merchant's operational
notifications go. An admin may update another account with --account; the
gateway audits an operator's change with the values it replaced.

--priority-tip is the fee setting of the account's OWN transactions (authorize,
capture, void, release, refund). On, the default, they tip the network's suggested
priority fee; '--priority-tip=false' uses the chain's minimum tip instead (0 on
most chains, 25 gwei on Polygon PoS/Amoy) — cheaper, slower to confirm under load.
The buyer's dispute and close-dispute never read it.

--auth-ttl and --refund-ttl set the deadlines the account's NEW
payments are created with: how long an authorization can be captured, and how
long a payment can be refunded or disputed. A duration in days or hours ('2d',
'36h'), or 'default' to go back to the gateway default. The bounds are on the
profile ('rail0 account', payment_windows); outside them, or with the refund
window less than a day past the authorization, the gateway answers 422
invalid_payment_windows. Existing payments keep their signed deadlines.

--email-notifications chooses which events are emailed to the contact address. The
list REPLACES the current one, so pass every topic you want to keep; 'none' turns
the mails off and 'default' goes back to the gateway's own set. The topics that can
be emailed, and the default ones, are on the profile ('rail0 account',
email_notification_options); any other is refused with 422
invalid_email_notifications. Webhooks are not affected.

No confirmation is asked: the change is not destructive and 'account update'
reverses it.`,
	Example: `  rail0 account update --name "Acme Store"
  rail0 account update --name "Acme Store" --email ops@acme.example
  rail0 account update --priority-tip=false   # minimum tip on the account's transactions
  rail0 account update --priority-tip         # back to the suggested priority fee
  rail0 account update --auth-ttl 2d --refund-ttl 60d
  rail0 account update --refund-ttl default # back to the gateway default
  rail0 account update --email-notifications payments.disputed,payments.failed
  rail0 account update --email-notifications none    # no mail`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		req, err := accountUpdateRequest(cmd)
		if err != nil {
			return err
		}
		account, err := resolveAccountID(accountID)
		if err != nil {
			return err
		}
		return ui.RunAPI(func() (any, error) {
			return newClient().Accounts.Update(context.Background(), account, req)
		})
	},
}

// accountUpdateRequest builds the PATCH body from the flags, refusing locally what
// the gateway would refuse with a 400: nothing to change, or a flag passed with a
// blank value. A blank value matters more than it looks — the SDK omits empty
// fields, so `--name ""` alone would otherwise go out as an empty PATCH, and
// `--name "" --email x` would silently drop the name the user thought they set.
func accountUpdateRequest(cmd *cobra.Command) (rail0.UpdateAccountRequest, error) {
	var req rail0.UpdateAccountRequest
	for _, f := range []struct {
		name string
		val  string
		dst  *string
	}{
		{"name", accountUpdateName, &req.Name},
		{"email", accountUpdateEmail, &req.Email},
	} {
		if !cmd.Flags().Changed(f.name) {
			continue
		}
		v := strings.TrimSpace(f.val)
		if v == "" {
			return req, usagef("--%s cannot be empty", f.name)
		}
		*f.dst = v
	}
	// A bool flag has no blank to refuse, but it has the same ambiguity the SDK's
	// omitempty would create: false must reach the wire. Changed, not the value, is
	// what says the user asked for it.
	if cmd.Flags().Changed("priority-tip") {
		v := accountUpdatePriorityTip
		req.PriorityTip = &v
	}
	for _, f := range []struct {
		name string
		val  string
		dst  **rail0.WindowSetting
	}{
		{"auth-ttl", accountUpdateAuthTTL, &req.AuthorizationTTL},
		{"refund-ttl", accountUpdateRefundTTL, &req.RefundTTL},
	} {
		if !cmd.Flags().Changed(f.name) {
			continue
		}
		w, err := parseWindow(f.val)
		if err != nil {
			return req, usageWrap(err, "--%s: %v", f.name, err)
		}
		*f.dst = w
	}
	if cmd.Flags().Changed("email-notifications") {
		setting, err := parseEmailNotifications(accountUpdateEmailNotifications)
		if err != nil {
			return req, err
		}
		req.EmailNotifications = setting
	}
	if req.Name == "" && req.Email == "" && req.PriorityTip == nil &&
		req.AuthorizationTTL == nil && req.RefundTTL == nil && req.EmailNotifications == nil {
		return req, usagef("nothing to update: pass --name, --email, --priority-tip, " +
			"--auth-ttl, --refund-ttl and/or --email-notifications")
	}
	return req, nil
}

// parseEmailNotifications reads the --email-notifications values: topics, or one of the
// two words alone. A blank one is refused rather than read as "no mail", which an unset
// shell variable would otherwise turn on; the topics themselves are the gateway's to check.
func parseEmailNotifications(values []string) (*rail0.EmailNotificationSetting, error) {
	topics := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		word := strings.ToLower(v)
		switch {
		case v == "":
			return nil, usagef("--email-notifications has a blank topic; use 'none' for no mail")
		case word != "none" && word != "default":
			topics = append(topics, v)
		case len(values) > 1:
			return nil, usagef("--email-notifications %s cannot be combined with other values", word)
		case word == "none":
			return rail0.EmailTopics(), nil
		default:
			return rail0.EmailNotificationsDefault(), nil
		}
	}
	if len(topics) == 0 {
		return nil, usagef("--email-notifications is empty; use 'none' for no mail")
	}
	return rail0.EmailTopics(topics...), nil
}

// parseWindow reads a payment window flag: 'default', a number of days ('30d'), or a
// Go duration in hours ('36h', '1h30m'). The gateway takes whole seconds, so anything
// finer than a second, or not above zero, is refused here rather than rounded.
func parseWindow(s string) (*rail0.WindowSetting, error) {
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "default") {
		return rail0.WindowDefault(), nil
	}
	var d time.Duration
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil {
			return nil, usagef("%q is not a whole number of days", s)
		}
		d = time.Duration(n) * 24 * time.Hour
	} else {
		var err error
		if d, err = time.ParseDuration(s); err != nil {
			return nil, usagef("%q is not a duration (e.g. 2d, 36h) or 'default'", s)
		}
	}
	if d <= 0 || d%time.Second != 0 {
		return nil, usagef("%q must be a whole number of seconds above zero", s)
	}
	return rail0.WindowSeconds(int(d / time.Second)), nil
}

// accountConflictHint is what a 409 on `account update` means. The gateway's
// conflict body is generic ("A resource with those identifying values already
// exists") because it comes from the unique index, not the route — so it cannot say
// which field collided, but the command can say which fields could have.
const accountConflictHint = "that name or email is already used by another account — choose a different one"

// ── init ──────────────────────────────────────────────────────────────────────

func init() {
	// Persistent, so it reads the same on the bare command and on both verbs.
	accountCmd.PersistentFlags().StringVar(&accountID, "account", "", "Account id (default: the logged-in session account; another account's needs an admin session)")

	accountUpdateCmd.Flags().StringVar(&accountUpdateName, "name", "", "New display name (unique across accounts)")
	accountUpdateCmd.Flags().StringVar(&accountUpdateEmail, "email", "", "New contact email (unique across accounts)")
	accountUpdateCmd.Flags().BoolVar(&accountUpdatePriorityTip, "priority-tip", true,
		"Tip the network's suggested priority fee on the account's own transactions; --priority-tip=false uses the chain's minimum tip")
	accountUpdateCmd.Flags().StringVar(&accountUpdateAuthTTL, "auth-ttl", "",
		"Capture window of new payments: days or hours (2d, 36h), or 'default'")
	accountUpdateCmd.Flags().StringVar(&accountUpdateRefundTTL, "refund-ttl", "",
		"Refund and dispute window of new payments: days or hours (60d), or 'default'")
	accountUpdateCmd.Flags().StringSliceVar(&accountUpdateEmailNotifications, "email-notifications", nil,
		"REPLACE the events emailed to the account: topics (repeat or comma-separate), 'none' or 'default'")
	_ = accountUpdateCmd.RegisterFlagCompletionFunc("email-notifications", fixedCompletions("none", "default"))

	accountCmd.AddCommand(accountGetCmd, accountUpdateCmd)
}
