## rail0 payments authorize

Authorize a payment (prepare, sign, and broadcast)

### Synopsis

Prepare the transaction that calls authorize() on the RAIL0 contract,
pulling funds from the payer into escrow.

The payer must have created and signed the payment first via
'payments create -p' (create + sign in one atomic step).
The API returns 202 immediately: broadcasting is not settling. The payment
stays at "signed" until rail0-indexer sees the on-chain event and the API
transitions it to "authorized".

Add -w/--wait to block until that happens (or the operation fails) and exit
non-zero if it didn't land — that is almost always what you want, and it saves
polling 'payments get <rail0Id>' by hand. Without it the command returns as
soon as the transaction is broadcast.

Pass --private-key (-p): the CLI signs locally and broadcasts in one step.

```
rail0 payments authorize <rail0Id> [flags]
```

### Examples

```
  # 1. Payer creates and signs the payment in one step
  rail0 payments create --from @buyer --to @merchant \
    --token USDC --amount 1.00 --chain arc -p @payer

  # 2. Payee authorizes, and waits for the chain to confirm it
  rail0 payments authorize <rail0Id> -p @merchant-key --wait
```

### Options

```
  -h, --help                     help for authorize
      --idempotency-key string   Make a re-run safe: the same key returns the first transaction instead of opening a second (default: a fresh one per run, shown when the outcome is unknown)
  -p, --private-key string       Caller's secp256k1 private key (0x-prefixed hex); signs and broadcasts in one step
      --timeout duration         Max time to wait when --wait is set; unset, 10× the chain's measured p90 settlement, kept within 5m–15m (default 15m0s)
  -w, --wait                     Block until the operation confirms on-chain (or fails)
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

* [rail0 payments](rail0_payments.md)	 - Payment lifecycle operations

