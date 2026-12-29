## rail0 admin doctor

Check everything an operation needs, with a remedy for each problem

### Synopsis

Check in one go what an operation needs, and say what to do about each problem:

  configuration  the environment, the config file, the gateway's address
  gateway        it answers, and its database does
  session        signed in, not expired, and an operator's
  diagnostics    the gateway's own verdict ('admin health')
  gateway rpc    the gateway reaches the chain ('admin health --rpc')
  key            the signing key resolves: only with -p, or RAIL0_PRIVATE_KEY
  rpc            the chain's public RPC endpoints answer from this machine
  wallet         the wallet is registered and can be paid
  gas            the wallet holds the coin that pays for transactions

The last two look at the key's wallet, or at the session's when no key is given. The
chain is --chain, or the configured one.

Only reads: nothing is signed, sent or changed. For operators, like every 'rail0 admin'
command: a session that is not an operator's is refused. Without a usable session it
still runs the checks that need none, since a missing session is one of the problems it
is here to find.

A check that is not ok shows the figures behind it and the command to look closer.
--details shows them for every check: each of the gateway's diagnostics, the latency and
the last block of each endpoint, the tokens accepted, the exact balance. They come from
the same answers, so it asks the gateway nothing more. With --json they are in "details".

Exits 1 when a check failed, after printing the report; a warning alone exits 0.

```
rail0 admin doctor [flags]
```

### Examples

```
  rail0 admin doctor
  rail0 admin doctor --details
  rail0 admin doctor -p @merchant-key --chain arc
  rail0 admin doctor --json | jq '.checks[] | select(.status != "ok")'
```

### Options

```
  -c, --chain chain          Chain to check (default: the configured one): a slug (arc, base, …) or a chain id; the environment's gateway decides testnet vs mainnet
  -d, --details              Show the figures behind every check, not only behind the ones that are not ok
  -h, --help                 help for doctor
  -p, --private-key string   Key to check, best as @name of a saved one; it is used only to work out its address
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

* [rail0 admin](rail0_admin.md)	 - Operator commands: diagnostics, transactions, sync errors, webhooks, disputes, accounts, wallets, onboarding, payouts, operators, audit, configuration, catalogue, write mode

