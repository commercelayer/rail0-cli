## rail0 analytics timeseries

Order counts bucketed by day, week or month

### Synopsis

Order counts over time, one row per bucket.

Each row carries a volume only when a SINGLE token and chain are filtered: summing
different tokens' base units would be meaningless, so the gateway returns null
instead of a number that looks addable.

```
rail0 analytics timeseries [flags]
```

### Examples

```
  rail0 analytics timeseries
  rail0 analytics timeseries --interval month --chain arc --token 0x3600…
```

### Options

```
      --chain chain       Filter by chain: a slug (arc, base, …) or a chain id; the environment's gateway decides testnet vs mainnet
      --from string       Only payments created at/after this ISO-8601 time
  -h, --help              help for timeseries
      --interval string   Bucket width: day (default), week or month
      --mode string       Filter by mode: authorize or charge
      --payee string      Restrict to one of your account's wallets (0x address or @alias); default: the whole account
      --status string     Filter by payment status (e.g. captured)
      --to string         Only payments created at/before this ISO-8601 time
      --token string      Filter by token address (0x…)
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

* [rail0 analytics](rail0_analytics.md)	 - Account sales analytics: summary, timeseries, breakdown (requires login)

