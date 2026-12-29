## rail0 payments refund

Refund a payment (prepare, sign, and broadcast)

### Synopsis

Prepare the transaction that calls refund() on the RAIL0 contract,
pulling refundAmount from the payee and returning it to the payer.

The payment must be in 'charged', 'captured', or 'partially_captured' status
with a positive refundableAmount. Partial refunds are supported: pass --amount
less than refundableAmount.

No separate approval step is needed: the CLI signs the payee's EIP-3009
ReceiveWithAuthorization payload locally with the same key, so the refund
funds are pulled from the payee without a prior allowance grant.

--reason and --note say why, and are optional. Both are kept by the gateway, not
on-chain, and BOTH PARTIES can read them: the payer sees them on the refund
transaction. --reason is one of requested_by_customer, order_cancelled, returned,
out_of_stock, duplicate, fraudulent, other; --note is at most 255 characters. The
gateway checks them before anything is signed (422 unknown_refund_reason /
invalid_refund_note). A re-run that finds the refund already prepared under the
same --idempotency-key keeps the reason and note it was prepared with.

The API returns 202 immediately: broadcasting is not settling. Add -w/--wait to
block until the operation confirms on-chain (or fails) and exit non-zero if it
didn't land.

Note that the payment STATUS advances to "refunded" only when the payment is
fully settled (both escrow and refundable drained); a partial refund leaves it
unchanged. This does not weaken --wait: it waits on THIS operation's transaction
reaching confirmed or failed, not on a status change — so it settles a partial
refund correctly, where waiting for a new status would hang until the deadline.

Pass --private-key (-p): the CLI signs locally and broadcasts in one step.

```
rail0 payments refund <rail0Id> [flags]
```

### Examples

```
  # Full refund
  rail0 payments refund 0xrail0Id… --amount 1.00 -p @merchant-key --wait

  # Partial refund
  rail0 payments refund 0xrail0Id… --amount 0.25 -p @merchant-key --wait

  # Say why (the payer can read both)
  rail0 payments refund 0xrail0Id… --amount 1.00 --reason returned --note "Size too small" -p @merchant-key
```

### Options

```
  -a, --amount string            Amount to refund as a decimal in token units (e.g. 1.00); > 0 and ≤ refundable
  -h, --help                     help for refund
      --idempotency-key string   Make a re-run safe: the same key returns the first transaction instead of opening a second (default: a fresh one per run, shown when the outcome is unknown)
      --note string              Optional. A short message to the payer, at most 255 characters
  -p, --private-key string       Caller's secp256k1 private key (0x-prefixed hex); signs and broadcasts in one step
      --reason string            Optional. Why the refund is made: a code, e.g. returned or duplicate; the payer can read it
      --timeout duration         Max time to wait when --wait is set; unset, 10× the chain's measured p90 settlement, kept within 5m–15m (default 15m0s)
  -w, --wait                     Block until the operation confirms on-chain (or fails)
  -y, --yes                      Skip the confirmation prompt (required to run non-interactively)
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

