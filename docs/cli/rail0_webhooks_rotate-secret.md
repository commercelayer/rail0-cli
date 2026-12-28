## rail0 webhooks rotate-secret

Generate a new shared secret (returned once on the response)

### Synopsis

Issue a new shared secret for a webhook, returned once on the response.

For a while after the rotation (an hour, unless the gateway is set otherwise) every
delivery carries two signatures: X-Rail0-Signature with the new secret and
X-Rail0-Signature-Previous with the old one. A receiver that checks both keeps
working while it is updated. One that checks only X-Rail0-Signature with the old
secret rejects deliveries until it has the new one, and those count as failed,
which feeds the circuit breaker.

Rotate on suspected exposure, and after anyone who had the secret loses
access.

With -q/--quiet the command prints just the new secret.

```
rail0 webhooks rotate-secret <webhook_id> [flags]
```

### Examples

```
  rail0 webhooks rotate-secret whk_abc123
```

### Options

```
  -h, --help   help for rotate-secret
  -y, --yes    Skip the confirmation prompt (required to run non-interactively)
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

