## rail0 events

Read the account's events: what the webhooks announce, as a list to poll

### Synopsis

Read the events of the signed-in account: the same events, with the same ids and
bodies, that a webhook delivers, whether or not a webhook subscribes to them.

For an integration with no public endpoint, or to read what a webhook missed.

### Options

```
  -h, --help   help for events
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

* [rail0](rail0.md)	 - CLI for the RAIL0 stablecoin payment protocol
* [rail0 events list](rail0_events_list.md)	 - List the account's events, oldest first, after the last one seen

