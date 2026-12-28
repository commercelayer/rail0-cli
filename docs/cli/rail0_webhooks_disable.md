## rail0 webhooks disable

Disable a webhook

### Synopsis

Stop deliveries without deleting the webhook.

Reversible with 'enable', and it keeps the subscription, its id and its secret —
which is what makes it the right tool for a receiver that is down for
maintenance. 'delete' is the permanent form and loses the secret with it.

Note this is only ONE of the two ways a webhook goes inactive; see the circuit
breaker under 'rail0 webhooks --help'.

```
rail0 webhooks disable <webhook_id> [flags]
```

### Examples

```
  rail0 webhooks disable whk_abc123
```

### Options

```
  -h, --help   help for disable
```

### Options inherited from parent commands

```
      --agent             Agent mode: one JSON envelope on stdout, JSON events on stderr, no prompts (env: RAIL0_AGENT=1)
      --base-url string   RAIL0 gateway base URL (env: RAIL0_BASE_URL)
      --debug             Print HTTP request/response details to stderr
      --json              Force plain (uncolored) JSON output (useful in scripts)
      --pretty            Readable view: tables and records (the default on a terminal)
  -q, --quiet             Print only the result's id/hash, one per line (useful in scripts)
```

### SEE ALSO

* [rail0 webhooks](rail0_webhooks.md)	 - Webhook subscription management (requires login)

