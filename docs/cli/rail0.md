## rail0

CLI for the RAIL0 stablecoin payment protocol

### Synopsis

rail0 is a command-line interface for the RAIL0 stablecoin payment gateway.

QUICKSTART
  rail0 init                       guided setup: gateway, key, sign-in
  rail0 payment-methods -A 0x…     what a merchant accepts (public, no login)
  rail0 payments create …          create + sign a payment as the payer
  rail0 payments capture <id> -a … capture it as the payee

Defaults to https://api.rail0.xyz. Override with --base-url or RAIL0_BASE_URL.

Note the singular/plural pair: 'rail0 token' prints your SESSION JWT, while
'rail0 tokens' lists the gateway's accepted PAYMENT tokens.

AGENTS
  --agent (or RAIL0_AGENT=1) prints one JSON envelope per command on stdout
  ({"ok":true,"data":…} or {"ok":false,"error":…}), JSON events on stderr, and
  never prompts. Exit codes: 2 usage, 3 auth, 4 forbidden, 5 not found,
  6 conflict, 7 rejected, 8 gateway, 9 network, 10 rate-limited, 11 in flight.
  'rail0 help [command]' answers with the commands and their flags as data.

Use 'rail0 <command> --help' for detailed usage of any command.

### Options

```
      --agent             Agent mode: one JSON envelope on stdout, JSON events on stderr, no prompts (env: RAIL0_AGENT=1)
      --base-url string   RAIL0 gateway base URL (env: RAIL0_BASE_URL)
      --debug             Print HTTP request/response details to stderr
  -h, --help              help for rail0
      --json              Force plain (uncolored) JSON output (useful in scripts)
      --pretty            Readable view: tables and records (the default on a terminal)
  -q, --quiet             Print only the result's id/hash, one per line (useful in scripts)
```

### SEE ALSO

* [rail0 account](rail0_account.md)	 - Show or update the signed-in account's profile (shows when run bare)
* [rail0 admin](rail0_admin.md)	 - Operator commands: diagnostics, transactions, sync errors, webhooks, disputes, accounts, wallets, onboarding, payouts, operators, audit, configuration, catalogue, write mode
* [rail0 aliases](rail0_aliases.md)	 - Address book — list saved addresses, or manage them with add/rm
* [rail0 analytics](rail0_analytics.md)	 - Account sales analytics: summary, timeseries, breakdown (requires login)
* [rail0 auth](rail0_auth.md)	 - Authenticate with the RAIL0 gateway using SIWE
* [rail0 balance](rail0_balance.md)	 - Read an address's on-chain balance straight from the chain (like cast balance)
* [rail0 chains](rail0_chains.md)	 - List supported blockchains (the slugs and chain IDs --chain takes)
* [rail0 config](rail0_config.md)	 - Manage persisted CLI defaults (base-url, chain, token, output, http-timeout)
* [rail0 disputes](rail0_disputes.md)	 - List every dispute on your payments (requires login)
* [rail0 events](rail0_events.md)	 - Read the account's events: what the webhooks announce, as a list to poll
* [rail0 health](rail0_health.md)	 - Report gateway health (liveness/readiness)
* [rail0 init](rail0_init.md)	 - Guided first-run setup: gateway, key, sign-in
* [rail0 keys](rail0_keys.md)	 - Generate signing keys locally and manage them in the OS keychain
* [rail0 open](rail0_open.md)	 - Open the admin app in the browser, on a payment's page when given its id
* [rail0 payment-methods](rail0_payment-methods.md)	 - Discover a merchant's accepted wallets/tokens (public, no login)
* [rail0 payments](rail0_payments.md)	 - Payment lifecycle operations
* [rail0 token](rail0_token.md)	 - Print the stored session token, or suggest logging in
* [rail0 tokens](rail0_tokens.md)	 - List supported tokens (symbols used in --token)
* [rail0 update](rail0_update.md)	 - Update rail0 to the latest release
* [rail0 version](rail0_version.md)	 - Print the rail0 CLI version
* [rail0 wallets](rail0_wallets.md)	 - Manage the logged-in account's wallets (lists when run bare)
* [rail0 webhooks](rail0_webhooks.md)	 - Webhook subscription management (requires login)

