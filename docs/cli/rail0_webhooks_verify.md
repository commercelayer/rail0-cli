## rail0 webhooks verify

Check a received delivery's signature, and say what is wrong when it fails

### Synopsis

Check a delivery your endpoint received, on this machine: nothing is sent anywhere and
no login is needed. Pass the body exactly as it arrived and the values of the
X-Rail0-Timestamp and X-Rail0-Signature headers.

When the check fails it says what is wrong as far as can be told:

  the body       it was changed after it was signed: a line break added, or JSON parsed
                 and written again (verify the RAW body, before parsing it)
  the date       the timestamp is outside the tolerance, 5 minutes either way unless
                 --tolerance says otherwise
  the secret     nothing else explains the mismatch, so it is most likely another
                 webhook's secret, or one that has been rotated

For a delivery saved earlier, pass the time you received it with --at: the date is
compared with now otherwise. --tolerance 0 skips the date.

The secret is read from --secret-file (a path, or - for stdin) or asked for without
showing it. It is never a flag's value, which other programs on the machine can read.

Exits 0 when the delivery is valid, 1 when it is not, after printing the report.

```
rail0 webhooks verify [flags]
```

### Examples

```
  rail0 webhooks verify --body body.json --timestamp 1770000000 --signature 5f2c… --secret-file secret.txt
  rail0 webhooks verify --body body.json --timestamp 1770000000 --signature 5f2c… --at 2026-02-02T02:40:05Z
```

### Options

```
      --at string                   When the delivery was received, ISO-8601 (default: now)
      --body string                 File holding the raw body as received (- for stdin)
  -h, --help                        help for verify
      --secret-file string          File holding the webhook's shared secret (- for stdin); asked for when omitted
      --signature string            The X-Rail0-Signature header
      --signature-previous string   The X-Rail0-Signature-Previous header, sent for a while after a rotation
      --timestamp string            The X-Rail0-Timestamp header
      --tolerance duration          How far the timestamp may be from the time received; 0 skips the check (default 5m0s)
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

