## rail0 auth revoke

Revoke a token you hold elsewhere (a script, a backend, another machine)

### Synopsis

Revoke a JWT that is NOT this machine's session: one kept by a script, a
backend, another machine, or found in a log. The equivalent of Commerce Layer's
token revocation (RFC 7009): the token itself is the proof, so no session or key
is needed.

'auth logout' cannot reach such a token: it revokes the one stored here.
'auth revoke-all' reaches every session of an address but needs its key. This
revokes exactly the token you give it. The effect is a logout with that token:
the gateway refuses it from then on, and a write-mode token also ends the session
it was minted from.

The token is never taken as an argument, so it stays out of the shell history
and the process list. It is read from a hidden prompt, or from --token-file
(a path, or - for stdin).

Input that is not a JWT is refused here, before anything is sent. The gateway
answers the same for an expired, already revoked or FOREIGN token, so the result
says "accepted", not that a live token was ended: check --base-url (or the
environment) names the gateway that issued it.
It fails only when the gateway could not record the revocation
(token_store_unavailable): the token is then STILL valid, so retry.

If the token is this machine's session (or its write-mode token) for the current
gateway, the local copy is removed as well.

```
rail0 auth revoke [flags]
```

### Examples

```
  rail0 auth revoke
  rail0 auth revoke --token-file ./leaked.jwt
  pbpaste | rail0 auth revoke --token-file -
```

### Options

```
  -h, --help                help for revoke
      --token-file string   Read the token to revoke from this file (- for stdin) instead of a hidden prompt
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

* [rail0 auth](rail0_auth.md)	 - Authenticate with the RAIL0 gateway using SIWE

