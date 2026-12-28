## rail0 webhooks delete

Remove a webhook

### Synopsis

Remove a webhook permanently.

The subscription and its shared secret go with it — there is no undo and no way
to recover the secret, so a recreated webhook needs its receiver reconfigured
with the new one. To stop deliveries reversibly, use 'disable' instead.

```
rail0 webhooks delete <webhook_id> [flags]
```

### Examples

```
  rail0 webhooks delete whk_abc123
```

### Options

```
  -h, --help   help for delete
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

