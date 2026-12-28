## rail0 events list

List the account's events, oldest first, after the last one seen

### Synopsis

List the events of the signed-in account, OLDEST FIRST, one page at a time.

To poll, keep the id of the last event you handled and pass it as --after. When a page
is not the last, ask again at once with the id it ends on; when it is, ask again later
with the same --after. An event keeps its id in every webhook delivery of it, so a
receiver that uses both can deduplicate.

Without --after the list starts from the oldest event kept, or from --since. Events are
kept 30 days and appear about two seconds after they happen.

--follow keeps running and prints each event as it happens, one per line, until Ctrl-C.
It starts from now unless --after or --since says otherwise, and on the way out prints the
--after that goes on from there. Piped or with --json each line is one event as JSON. Not
in agent mode, where a command prints one result and ends: poll with --after.

Requires a login ('rail0 auth login') by a wallet that belongs to an account.

```
rail0 events list [flags]
```

### Examples

```
  rail0 events list --since 2026-12-01T00:00:00Z --pretty
  rail0 events list --after 01a0f3c2-…                      # what came after it
  rail0 events list --topic payments.captured,payments.refunded --per-page 100
  rail0 events list --follow                                # as they happen
  rail0 events list --follow --json | jq -r .topic
```

### Options

```
      --after string    Id of the last event already handled: the page starts right after it
  -f, --follow          Keep running and print each event as it happens, until Ctrl-C
  -h, --help            help for list
      --per-page int    Events per page (at most 100)
      --since string    Only events recorded at/after this ISO-8601 time (for a first call)
  -t, --topic strings   Only these event topics; repeat or separate with commas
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

* [rail0 events](rail0_events.md)	 - Read the account's events: what the webhooks announce, as a list to poll

