# rail0-cli

Command-line interface for the [RAIL0](https://rail0.xyz) stablecoin payment protocol. Wraps the RAIL0 gateway's REST API and exposes every payment lifecycle step as a subcommand. Output is always JSON — syntax-highlighted on a terminal and plain (machine-readable) when piped or when `--json` is passed.

**New here? [Download and install](#download-and-install) the CLI, then follow [Your first payment](#your-first-payment)**, a start-to-finish walkthrough: install, save the buyer and merchant addresses, sign in, and settle one payment on a testnet. The rest of this file is reference material you can come back to.

## Download and install

Download the latest release for your platform. Each archive holds the `rail0` binary
(`rail0.exe` on Windows), the shell completions, the man pages and the command reference.

| Platform | Intel / AMD (`amd64`) | ARM (`arm64`) |
|---|---|---|
| macOS | [rail0_darwin_amd64.tar.gz](https://github.com/commercelayer/rail0-cli/releases/latest/download/rail0_darwin_amd64.tar.gz) | [rail0_darwin_arm64.tar.gz](https://github.com/commercelayer/rail0-cli/releases/latest/download/rail0_darwin_arm64.tar.gz) (Apple silicon) |
| Linux | [rail0_linux_amd64.tar.gz](https://github.com/commercelayer/rail0-cli/releases/latest/download/rail0_linux_amd64.tar.gz) | [rail0_linux_arm64.tar.gz](https://github.com/commercelayer/rail0-cli/releases/latest/download/rail0_linux_arm64.tar.gz) |
| Windows | [rail0_windows_amd64.zip](https://github.com/commercelayer/rail0-cli/releases/latest/download/rail0_windows_amd64.zip) | [rail0_windows_arm64.zip](https://github.com/commercelayer/rail0-cli/releases/latest/download/rail0_windows_arm64.zip) |

SHA-256 of every archive: [checksums.txt](https://github.com/commercelayer/rail0-cli/releases/latest/download/checksums.txt). Older versions are on the
[releases page](https://github.com/commercelayer/rail0-cli/releases).

### macOS and Linux

The install script picks the right archive, verifies its checksum and installs `rail0`
and the short alias `r0` into `~/.local/bin` (no `sudo`):

```sh
curl -fsSL https://raw.githubusercontent.com/commercelayer/rail0-cli/main/install.sh | sh
```

If it says `~/.local/bin` is not on your `PATH`, add it (zsh shown):

```sh
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.zshrc && source ~/.zshrc
```

Or install a downloaded archive by hand:

```sh
shasum -a 256 -c checksums.txt --ignore-missing     # Linux: sha256sum -c checksums.txt --ignore-missing
tar -xzf rail0_*.tar.gz rail0
mkdir -p ~/.local/bin && mv rail0 ~/.local/bin/ && ln -sf rail0 ~/.local/bin/r0
xattr -d com.apple.quarantine ~/.local/bin/rail0     # macOS only, after a browser download
```

### Windows

1. Download the `.zip` above (`amd64` on most PCs, `arm64` on ARM laptops such as
   Snapdragon; **Settings › System › About › System type** says which).
2. Extract it into a folder of your own, for example `%LOCALAPPDATA%\Programs\rail0`.
3. Add that folder to your user `Path` (**Settings › System › About › Advanced system
   settings › Environment Variables › Path › Edit › New**) and open a new terminal.

A PowerShell snippet that downloads, verifies and installs it in one go is in
[INSTALL.md](INSTALL.md#powershell).

### Then

```sh
rail0 version    # check the install
rail0 init       # guided setup
rail0 update     # later: update in place
```

Step-by-step instructions, containers, updating and uninstalling are in
[INSTALL.md](INSTALL.md); all install options are under [Installation](#installation).

---

## Safe re-runs (`--idempotency-key`)

Every on-chain operation takes `--idempotency-key`. The hazard it closes is not this
process retrying — it does not. It is a **script re-running the command**: a `--wait`
that timed out on a slow chain exits non-zero, and the natural response to a non-zero
capture is to capture again. Without a key the gateway cannot tell that re-run from a
deliberate second partial capture, because by then the first transaction has left
`pending` — so it opens a second one and the money moves twice.

```bash
rail0 payments capture <id> --amount 50.00 --idempotency-key "$ORDER_ID"
```

With a key, a re-run returns the first transaction and nothing moves: the CLI does not
sign or broadcast it again, and with `--wait` it waits on that original transaction. If
the first attempt never got as far as broadcasting, the re-run finishes it; if it
**failed** on-chain, the re-run exits non-zero with the decoded reason, and retrying
needs a **new** key — the old one can only bring the failed attempt back. The same key with
a different amount is refused `422 idempotency_key_reused`, so a key you forgot to
rotate is reported rather than silently honoured. Keys are scoped to the payment.

Without the flag the CLI sends a fresh key per run, so deliberate partial captures or
refunds stay separate. When a signed operation gets no usable answer (a timeout, a cut
connection, a 5xx) the command exits `11` and prints that key inside the re-run to use:
run **that** command, not the original one. A key added only to the re-run protects
nothing when the first attempt was sent under another. A process killed while the
request is out prints nothing, so a script should still pass a key of its own.

## Contents

- [Download and install](#download-and-install) — direct links for every platform
- [Requirements](#requirements)
- [Installation](#installation) — **[step by step for macOS, Linux and Windows](INSTALL.md)** · [install script](#install-script-macos-and-linux) · [manual download](#manual-download-any-platform-windows-included) · [from source](#build-from-source-contributors) · [`rail0 update`](#updating-rail0-update) · [`rail0 init`](#guided-setup-rail0-init)
- [**Your first payment**](#your-first-payment) — the guided path
- [Shell completion](#shell-completion)
- [Configuration](#configuration) — [defaults](#persisted-defaults-config) · [`--chain`](#chains---chain-slugid) · [address book](#address-book-aliases) · [signing keys](#signing-keys-os-keychain) · [new wallet](#new-wallet-keys-generate) · [`balance`](#on-chain-balance-balance)
- [Signing modes](#signing-modes) — who signs what, and when
- [Commands](#commands) — the full reference, including [repairing a webhook](#repairing-a-webhook-that-stopped-delivering), [payouts](#payouts) and the [operator commands](#operator-commands-admin)
- [Full flow examples](#full-flow-examples) — authorize/capture, charge, refund
- [Output modes](#output-modes) — including [agent mode (`--agent`)](#agent-mode---agent)
- [Releasing](#releasing) — for maintainers

---

## Requirements

- Go ≥ 1.26 (matches the `go` directive in `go.mod`)
- Nothing else to clone: the [rail0-go](https://github.com/commercelayer/rail0-go) SDK comes from the Go module proxy at the version `go.mod` requires
- Access to a RAIL0 gateway instance (for the commands that call it — building/`rail0 --help` need no gateway)

---

## Installation

Three ways to install, all the same static binary with nothing else to set
up. Every release (see [Releasing](#releasing)) publishes it for macOS, Linux and
Windows, each on amd64 and arm64.

**Step-by-step instructions for each platform** — the install script, a manual download,
PowerShell on Windows, macOS's quarantine flag, containers, updating and uninstalling —
are in **[INSTALL.md](INSTALL.md)**. A summary follows.

### Install script (macOS and Linux)

```sh
curl -fsSL https://raw.githubusercontent.com/commercelayer/rail0-cli/main/install.sh | sh
```

[`install.sh`](install.sh) does the following:

1. Picks the archive for your OS and CPU.
2. Verifies it against the release's `checksums.txt`. It refuses to install anything
   that does not match.
3. Installs `rail0` and `r0` into `~/.local/bin`, a directory you own, so neither the
   install nor a later `rail0 update` needs `sudo`.
4. If that directory is not on your `PATH`, tells you the line to add.

It runs in any POSIX `sh`, including minimal containers. Optional variables:

- `RAIL0_VERSION=1.2.0` pins a release.
- `RAIL0_INSTALL_DIR=/somewhere/bin` changes the destination.
- `RAIL0_RELEASES_URL` points at a mirror.

### Manual download (any platform, Windows included)

Grab the archive for your platform from
[Releases](https://github.com/commercelayer/rail0-cli/releases): macOS, Linux and
Windows, each for Intel/AMD (`amd64`) and ARM (`arm64`). On Windows it is a `.zip`; a
PowerShell snippet that downloads, verifies and installs it is in
[INSTALL.md](INSTALL.md#windows). Verify it against `checksums.txt` from the same release, then put `rail0` on
your `PATH`.

Each archive also carries the **shell completions** (`completions/`), the **man pages**
(`man/man1/`) and the command reference (`docs/`), so an installed binary is
self-documenting:

```sh
sudo cp man/man1/*.1 /usr/local/share/man/man1/   # then: man rail0
cp completions/_rail0 "${fpath[1]}/"              # zsh; see `rail0 completion --help`
```

Whichever way you install, continue with [`rail0 init`](#guided-setup-rail0-init).

### Build from source (contributors)

Clone this repo and build. The `rail0-go` SDK is an ordinary module dependency, fetched
at the version `go.mod` requires.

```sh
git clone https://github.com/commercelayer/rail0-cli
cd rail0-cli
make install            # installs `rail0` + the short `r0` alias into /usr/local/bin
```

`make install` puts the binary on your `PATH` as **`rail0`** and a short alias
**`r0`** (a symlink), so the two are interchangeable — `r0 wallets` is the same
as `rail0 wallets`. Override the location with `make install PREFIX=$HOME/go/bin`.

To build against a local `rail0-go` checkout (an SDK change not released yet), use a Go
workspace instead of editing `go.mod`; `go.work` is git-ignored:

```sh
go work init . ../rail0-go
```

`bin/build` does the same as `make install` without `make` (build + install `rail0` + `r0`):

```sh
bin/build                       # into /usr/local/bin
PREFIX="$HOME/go/bin" bin/build # into a dir you own (no sudo)
```

Manual build (no alias) is `make build && mv rail0 /usr/local/bin/` — **not** a bare
`go build`, which leaves the version at its `dev` default.

Check the installed version with `rail0 version` (or `rail0 --version`). Every build
path stamps it from `git describe`: `make build` does the compile, `bin/build` and
`make install` delegate to it, and goreleaser passes the release tag as `VERSION`.
That matters more than it looks — a binary that reports `dev` cannot be told apart
from one built weeks earlier, and a stale CLI fails in ways that point at the server
rather than at itself.

### Updating (`rail0 update`)

A release binary updates itself:

```sh
rail0 update           # download the latest release and install it in place
rail0 update --check   # only report whether a newer release exists
```

It downloads this platform's archive from the latest GitHub release, with a progress
bar on a terminal. It verifies the archive's SHA-256 against the release's
`checksums.txt` and then swaps the binary. The swap is a rename, so an interrupted
update leaves the old binary intact, and nothing changes unless the download verifies.
The `r0` alias follows, since it is a link to the same file. If rail0 sits in a
directory you cannot write to (`/usr/local/bin` after `make install`), run
`sudo rail0 update`.

Interactive sessions also **check once a day** and, when a newer release exists, ask
`Update now? [Y/n]` before running your command. The command then runs normally
whatever you answer. The check never runs in CI (`CI` set), with `--json` or
`--quiet` (or a stored `output` default of `json` or `quiet`, from `rail0 config set
output …` or `RAIL0_OUTPUT`, unless another output flag is passed), when stdin or
stderr is not a terminal, or with `RAIL0_NO_UPDATE_CHECK=1`.
It is skipped for local builds (`dev` or a `git describe` version), and a failed lookup
is silent. The last check time lives in the user cache directory, next to the session
tokens (`update-check.json`).

### Guided setup (`rail0 init`)

```sh
rail0 init
```

Walks the four steps a first payment needs, each skippable: pick a gateway (writes
`base-url`), check it answers, optionally save a signing key in the OS keychain
(referenced later as `@name`), optionally sign in with it. Safe to re-run on a
half-configured machine.

It composes the existing commands rather than reimplementing them, so
`rail0 health`, `rail0 keys add` and `rail0 auth login` are exactly what it runs — and
`keys add`'s refusal to overwrite an orphaned keychain entry still applies. In a
script, run those directly; `init` is interactive and says so instead of hanging
on a prompt.

The gateway is checked **before** the key and the sign-in on purpose: both are wasted
effort against a gateway that is not there, and a connection error right after pasting
a private key reads as if the key were the problem.

### Reference docs

`bin/docs` regenerates the full command reference straight from the command tree —
Markdown in `docs/cli/` (for a docs site) and man pages in `docs/man/`. Run it after
changing any command, flag, or help text. The generator lives in `tools/gendocs`, so
its doc dependencies never enter the shipped binary.

---

## Your first payment

From an empty machine to a settled payment. Nothing below is demo-only
scaffolding — every command here is one you keep using.

### First, the two sides

A rail0 payment always has two, and keeping them straight from the start saves
most of the confusion later:

| | signs | pays gas | needs a gateway account |
| --- | --- | --- | --- |
| **buyer** (`payer`) | the EIP-3009 authorization, **off-chain** | no | **no** — any wallet can pay |
| **merchant** (`payee`) | the **on-chain** transactions | yes | yes, for wallets and analytics |

The buyer never sends a transaction. They sign a message; the merchant submits it
and pays the gas. That is why the buyer needs no account and no separate login,
and why the merchant does.

This walkthrough plays **both** roles from one machine, which is the honest way to
try it. In production they are two people on two machines.

### 1. Install and point at a gateway

```sh
rail0 init
```

Four questions — gateway, reachability check, an optional key, an optional
sign-in — each skippable, safe to re-run. If you'd rather not be asked, the CLI
talks to the production gateway out of the box:

```sh
rail0 health              # confirm it answers before going further
```

### 2. Save the two addresses

Give the buyer and merchant wallets names, so no 42-character hex ever appears
in a command again. `@name` then works on **any** address flag (`--from`,
`--to`, `--address`):

```sh
rail0 aliases add buyer    0xBuyerAddress…
rail0 aliases add merchant 0xMerchantAddress…

rail0 aliases             # bare: lists the address book
```

Names are unique — to repoint one, `rail0 aliases rm buyer` first. One address
may carry several names.

### 3. Save the two keys

Same `@name` sigil, different store: keys live in the **OS keychain**, never in
the config file and never in your shell history. `keys add` prompts for the
secret hidden.

```sh
rail0 keys add buyer-key         # prompts (hidden) for the buyer's private key
rail0 keys add merchant-key      # and the merchant's

rail0 keys address buyer-key     # the derived 0x address, to check you saved the right one
```

> **Which store does `@name` hit?** The flag decides, not the name: `@x` on
> `--private-key`/`-p` is a key, on `--from`/`--to`/`--address` it's an address.
> That is why `buyer` and `buyer-key` above are named apart — nothing forces it,
> but you will thank yourself when reading a script six months from now.

On headless Linux there may be no keychain; there, pass `--private-key` or set
`RAIL0_PRIVATE_KEY`.

No wallet yet? [`rail0 keys generate`](#new-wallet-keys-generate) creates one
locally and prints its key once.

### 4. Sign in as the merchant

```sh
rail0 auth login -p @merchant-key
rail0 auth status                  # address, account, expiry
```

**The buyer does not need this step.** `payments create` signs in on its own with
the payer key, so a buyer with a wallet and nothing else can pay. The signing
commands (`authorize`, `capture`, …) do the same with their own `-p` key, so the
merchant does not log in for those either: the login stores the merchant's session
for the commands that take no key — the reads (`payments get`, `list`, `wait`) and
the account views (`account`, `wallets`, `webhooks`, `analytics`).

### 5. Check what the merchant accepts

Public, no login — this is what a buyer's client would call first:

```sh
rail0 payment-methods -A @merchant
```

It returns the chains and tokens that merchant can be paid on. Pick one for the
next step; if you have no preference, **Arc Testnet (`5042002`)** settles in about
four confirmations, where Base Sepolia wants sixty — a much shorter wait for a
first run.

### 6. Buyer creates and signs the payment

```sh
RAIL0_ID=$(rail0 payments create \
  --from @buyer --to @merchant \
  --token USDC --amount 1.00 --chain arc \
  --private-key @buyer-key --quiet)

echo "$RAIL0_ID"
```

One step, not two: it creates the payment **and** signs the EIP-3009
authorization locally. The key never leaves your machine — the gateway stores the
signature, not the secret. Omit `--private-key` and it prompts, hidden.

`--quiet`/`-q` prints just the id, which is what you want in a variable. Drop it
to see the whole payment.

> `--amount` is a **human decimal** — `1.00` means one USDC, not one base unit.

### 7. Merchant authorizes, then captures

```sh
# funds move into escrow — and --wait blocks until the chain confirms it
rail0 payments authorize "$RAIL0_ID" -p @merchant-key --wait

# and out of escrow to the merchant
rail0 payments capture "$RAIL0_ID" --amount 1.00 -p @merchant-key --wait
```

**`--wait` is the flag that makes this pleasant.** Without it the commands return
the moment the transaction is broadcast, which is not the same as settled: the
payment sits at `signed` until rail0-indexer sees the event. With it, the command
blocks until the state actually changes, prints progress while it does, and exits
non-zero if the operation failed — so a script reads top to bottom instead of
growing a polling loop.

A payment that reaches `expired` stops the wait rather than running to the deadline: no
capture can land on a lapsed authorization, so waiting is over. The message says the
escrow is still recoverable and names the `release` command for it — `expired` is
terminal for the *wait*, not for the money.

Check the result any time:

```sh
rail0 payments get "$RAIL0_ID" --pretty
```

### That's the whole loop

Authorize-then-capture is the escrow flow. Two variants worth knowing now that
the shape is familiar:

- **One-shot**: add `-C`/`--charge` at step 6 and run `rail0 payments charge`
  instead of authorize+capture. Funds go straight from buyer to merchant, no
  escrow window.
- **Undo**: `rail0 payments refund <id> -a 1.00 -p @merchant-key --wait` sends
  captured funds back. Before anything is captured, `void` releases the hold.

Full worked versions of all three are in [Full flow examples](#full-flow-examples).

---

## Shell completion

Generate a completion script for your shell (see `rail0 completion --help` for the
per-shell install path):

```sh
rail0 completion zsh  > "${fpath[1]}/_rail0"          # zsh
rail0 completion bash > /etc/bash_completion.d/rail0  # bash
rail0 completion fish > ~/.config/fish/completions/rail0.fish
```

Beyond commands and flags: `keys rm` / `keys address` / `balance` complete the
saved key names, the address flags (`--from`, `--to`, `--address`, `--payer`,
`--payee`) complete the address book as `@name`, `--chain` completes the current
gateway's chain slugs, and the
finite enums (`--status`, `--mode`, `--by`, `--interval`, `--until`) complete their
accepted values.

---

## Configuration

Set the gateway endpoint and credentials via flags, environment variables, or the
config file. Precedence is: **flag  >  env var  >  config file  >  built-in default**.

| Flag         | Environment variable | Description                                      |
|--------------|----------------------|--------------------------------------------------|
| `--base-url` | `RAIL0_BASE_URL`     | RAIL0 gateway base URL                               |
| `--debug`    | —                    | Print HTTP request/response details to stderr    |
| `--json`     | —                    | Force plain (uncolored) JSON output (useful in scripts) |
| `--pretty`   | —                    | Readable view, tables and summaries: the default on a terminal |
| `--quiet` / `-q` | —                | Print only the result's id/hash, one per line — no JSON parser needed |
| `--agent`    | `RAIL0_AGENT=1`      | Agent mode: one JSON envelope on stdout, JSON events on stderr, never a prompt — see [agent mode](#agent-mode---agent) |
| — | `RAIL0_HTTP_TIMEOUT` | Per-request HTTP timeout in seconds (default 30). Distinct from the wait commands' `--timeout`, which is the polling deadline |

`--json`, `--pretty` and `--quiet` select one output mode each. Combined, they do not
error: one wins silently in the order **`--quiet`  >  `--pretty`  >  `--json`** — so
`rail0 aliases --json --pretty` shows the pretty view, and `-q` beats either.
`--agent` is the exception: it overrides any stored `output` default, and combined with
`--quiet` or `--pretty` it is refused (exit `2`).

#### If the config file goes bad

A file the CLI cannot parse is **ignored, with a warning naming it** — commands keep working on flags, env vars and defaults, so nothing is blocked. Reads refuse rather than act on settings they could not read.

Any command that *writes* the config replaces it: `config set`, `config unset`, `aliases add`/`rm`, `keys add`/`rm`. They say on stderr that the old contents are gone — which they are, since keys inside unparseable YAML cannot be recovered by any means. So the fastest repair is simply to set something again:

```sh
rail0 config path          # where it lives, if you'd rather look first
rail0 config set chain arc # rewrites the file, valid
```

### Amounts and expiries in the output

Every payment the CLI prints — `payments get`, `payments list` (one page or `--all`),
the lifecycle commands — carries a **human companion** next to each raw amount:
`amount_human`, `capturable_amount_human`, `refundable_amount_human`. Transaction rows
(`payments transactions`, `payments transaction`) carry `amount_human` too, on their
payment's scale; their gas figures stay in the chain's native wei. The two expiries
get `authorization_expiry_at` / `refund_expiry_at` (RFC3339) and
`authorization_expires_in` / `refund_expires_in` ("2h 5m", or "expired") beside the raw
epoch integers.

The scale is the payment's own `decimals` field, which the gateway sets on every
payment — so these views cost no `GET /tokens`. Only a payment whose `decimals` is null
(a token the gateway cannot resolve) falls back to the token catalogue.

Every payment also carries `in_flight`, the gateway's own answer to "is a transaction
on its way to the chain" (submitting, submitted, or signed and pending broadcast) — the
field to read before deciding whether a balance is settled enough to act on.

The raw fields are untouched, so a script reading `amount` keeps working — the
companions are additive. They are **omitted** when the token's decimals are unknown
(null on the payment and missing from `rail0 tokens`), because a base-unit integer in a field named
`_human` would be worse than no field: `4050000` reads as four million rather than
4.05, and that is a six-order-of-magnitude error someone can act on. The interactive
payment picker, which has no script to keep compatible, instead labels it
`4050000 (base units)`.

### Scripting

`--quiet` prints just the primary identifier of the result (`rail0_id`, else the
transaction hash, else `id`; one per line for a list), so you can capture it
directly: `id=$(rail0 payments create … -q)`.

The one exception is a response carrying a **one-time secret**: `webhooks create` and
`webhooks rotate-secret` print the `shared_secret` under `-q`, because it is shown only
once and the id can be looked up again with `webhooks list`:
`secret=$(rail0 webhooks rotate-secret <id> -q)`.

Exit codes distinguish the failure class:

| Code | Meaning |
|---|---|
| `0` | success |
| `1` | any other failure |
| `2` | usage: unknown command or flag, wrong arguments, a flag value that is invalid or conflicts with another, a required value (the signing key included) or `--yes` missing where nobody can be asked, a command not offered in agent mode |
| `3` | unauthorized: the gateway answered 401, or the command needs a session and none is stored (not signed in, or the stored one expired) |
| `4` | forbidden: the gateway answered 403, or the stored session belongs to a wallet with no account and the command needs one |
| `5` | not found (404) |
| `6` | conflict (409) |
| `7` | rejected by the gateway (400, 422) |
| `8` | gateway error (5xx) |
| `9` | network: no response |
| `10` | rate-limited (429) |
| `11` | in flight: a `--wait` ran out of time — even when its last poll hit a network error — or a signed operation was sent and got no usable answer. It may still settle: check it, never repeat it as it was |
| `130` | cancelled by the user |

`2` and `11` are new in this release: before, both exited `1`, and a 400 exited `1`
instead of `7`.

`10` is the one class where re-running the identical command later is the correct
response, which is why it is not folded into the generic failure.

`130` is what you get by pressing Ctrl-C (or ESC) at any prompt, and by answering `N`
to a destructive confirmation — the POSIX convention for SIGINT, so `&&` chains stop
there. Nothing was executed; it is a cancellation, not a failure.

Errors are printed as the gateway's own sentence plus, where the CLI can add
something, the command to run next: a `422` on `capture` explains that the amount
exceeds the capturable balance and points at `rail0 payments get <id>`, and a wallet
with no gas is named as such rather than as an opaque RPC failure.

A `404` never says which of its two causes it is — the gateway answers the same for
an id that does not exist and one this session may not see. For a `payments` command
the CLI adds that you may not be the payment's payer or payee (check `-p`); for
webhooks, wallets, wallet tokens and accounts, which belong to the account rather
than to a party, it says only that the id may be wrong or not visible to this session.
A `409` on [`account update`](#account-update) adds that the name or email is already
used by another account — the gateway's conflict body cannot say which field collided.

The failures you actually hit are mostly not raised by RAIL0: the token reverts when
the buyer is short of balance (`insufficient_token_balance`), signed with the wrong
key (`invalid_token_signature`) or reuses an authorization
(`authorization_already_used`), and the node refuses a transaction that never reaches
the chain (`insufficient_gas_funds`, `nonce_too_low`). All of these arrive with a
title and a sentence instead of raw revert bytes or `rpc_error: -32000`.

A failed transaction shows the same code and sentence in `rail0 payments
transactions <id>`, whether it reverted on-chain or was refused before broadcast.

The list commands (`payments list`, `payments transactions`, `payments disputes`,
`disputes`, `wallets`, `webhooks list`, `webhooks event-callbacks`) take `--page` and
`--per-page`; `payments list` also accepts `--all` to walk every page and return the
full set. A terminal shows a note under a page that is not the last one (`page 1 of 3, 70 in all — next: --page 2`); `--json` prints the array alone; [agent mode](#agent-mode---agent) carries the same facts as `"page"` beside `"data"`. [`events list`](#events) is paged by cursor instead: `--after`, no total, and `"next_cursor"` in agent mode.

> **Which gateway.** The production gateway (`https://api.rail0.xyz`, the default) is **not open
> yet**: its address does not answer. To try the CLI today use the test gateway, on
> Arc Testnet with test funds only: `rail0 config set base-url https://api.stg.rail0.xyz`, or
> `RAIL0_BASE_URL`. Its API reference is an OpenAPI schema:
> <https://api.stg.rail0.xyz/openapi.json>.

Minimal setup:

```sh
export RAIL0_BASE_URL=https://api.rail0.xyz
rail0 auth login -p @payee     # caches a JWT via SIWE; the commands that take no key read it from there
```

The session lives only in the OS cache dir, keyed **per gateway**
(`~/.cache/rail0/tokens/<digest of the base URL>`), so each environment keeps its own
session across switches. There is no environment variable to supply it: the token is a
bearer credential, and the environment is the one place it would leak into every child
process and `env` dump.

`rail0 auth logout` **revokes** the token on the gateway (its `jti` goes into the
denylist, so the JWT stops being accepted before it expires) and then removes the local
copy. Removing the local copy alone is not a logout — the JWT stays valid for the rest
of its lifetime, so anyone holding another copy keeps the session. If the gateway cannot
be reached, the local file is removed anyway (an unreachable gateway is a normal reason
to log out) and the command warns that the token was NOT revoked.

### Persisted defaults (`config`)

Persist non-sensitive defaults in the config file so you don't repeat them on
every command. The gateway, the chain and the token have **built-in defaults** — the
production gateway, `arc`, `USDC` — so out of the box a payment command needs neither
`-c` nor `-t`; `config set` stores your own value over a default, `config unset`
removes it and the default applies again. Run bare to list the settings in effect,
with each value and where it comes from (flag, env var, config file or default); a key
with no default and no value is not listed. (Secrets like private keys are never stored
here.)

```sh
rail0 config                                  # list the settings in effect + origin
rail0 config set chain arc                     # fills --chain/-c when omitted (slug or id)
rail0 config set token EURC                    # fills --token/-t when omitted
rail0 config get chain                         # value + origin; a key with no value is an error
rail0 config unset token                       # back to the default
rail0 config set output pretty
rail0 config path                              # config file location
```

| Key | Fills | Env var | Default |
| --- | --- | --- | --- |
| `base-url` | `--base-url` | `RAIL0_BASE_URL` | `https://api.rail0.xyz` |
| `chain` | `--chain` / `-c` | `RAIL0_CHAIN` | `arc` |
| `chain-id` | legacy numeric form of `chain` | `RAIL0_CHAIN_ID` | — |
| `token` | `--token` / `-t` | `RAIL0_TOKEN_SYMBOL` | `USDC` |
| `admin-url` | — (the page `rail0 open` opens) | `RAIL0_ADMIN_URL` | — |
| `output` | `--json` / `--pretty` / `--quiet` | `RAIL0_OUTPUT` | `auto` |
| `http-timeout` | — (per-request timeout, seconds) | `RAIL0_HTTP_TIMEOUT` | `30` |

A stored value is the lowest-priority source but the default, so the matching flag or
env var still overrides it for a single command: **flag > env var > config file >
default**. When `payments create` fills the chain or the token from a stored setting or
a default, it says so on stderr ("Using Arc (5042) (production default) — pass -c/-t to
override…"), so a refusal never names a chain you did not type without telling you
where it came from.

**Addresses and signing keys are not settable here**, and that is deliberate. Each
already has a mechanism for not retyping the value — the [address book](#address-book-aliases)
for payer/payee (`--from @buyer`), the OS keychain for keys (`-p @payer`) — so a
second home in the config file would duplicate them and, worse, make the two parties
and the signer of a fund-moving command resolve from a file rather than from the
command line. `RAIL0_PRIVATE_KEY` stays the only name that carries a raw key.

`--amount` has no stored default for a related reason: it is the one field that
differs every time, and a default there would silently price a payment.
`--description` is left out as the mirror image — it is the reconciliation reference,
and a constant one is worse than none.

`chain` takes a slug (`arc`) or a chain id, resolved against the current gateway
when a command uses it. The legacy numeric `chain-id` is still read (`chain` wins when
both are set in the same place; across the two, the one set in the higher-priority
place wins, so an exported `RAIL0_CHAIN_ID` overrides a stored `chain`, and a stored
`chain-id` overrides the default `chain`).

Note that `token`'s env var is `RAIL0_TOKEN_SYMBOL`, not `RAIL0_TOKEN` — that name was
a session-token source until it was removed, and reusing it would make a stale
exported JWT arrive as a payment token symbol.

### Chains (`--chain <slug|id>`)

Every command that takes a chain takes `--chain` (`-c` where it had one): a **slug**
(`arc`, `base`, `optimism`, `arbitrum`, `polygon`, `avalanche`, `sonic`, `ethereum`, …)
or a numeric **chain id**. A slug is shared by a chain's testnet and mainnet, and a
gateway serves one network class — testnets on a staging gateway, mainnets on
production — so the slug is resolved against the configured gateway
(`GET /blockchains`, once per command) and picks the right network on its own:
`--chain arc` is Arc Testnet on a staging gateway and Arc on production.

```sh
rail0 tokens --chain arc
rail0 payments create … -c base
rail0 wallets balances @merchant --chain 84532     # an id still works, no lookup
```

- An unknown slug lists the available ones: `no chain with slug "solana" (available: arc (5042002), base (84532))`.
- A numeric id is used as is, without asking the gateway — exactly as before.
- An unreachable gateway is reported as such; pass the id to skip the lookup.
- `--chain-id <id>` is still accepted as a hidden alias. Passing both with different
  chains is an error.
- `rail0 chains` lists each chain's `slug`; shell completion offers the slugs on `--chain`.

Commands with `--chain`: `payments create`, `payments list`,
`analytics summary|timeseries|breakdown`, `tokens`, `wallets`, `wallets balances`,
`wallets tokens add|enable|disable`, `payouts destinations add`, `balance`.

### Address book (aliases)

Save frequently-used addresses and reference them as `@name` on any address flag
(`--from` / `--to` / `--address`). Stored in `config.yaml` in the OS config dir
(`~/.config/rail0/` on Linux, `~/Library/Application Support/rail0/` on macOS).

Alias **names are unique**: adding a name that already exists is rejected — `rm`
it first to repoint it. The same address may carry more than one name.

```sh
rail0 aliases add payee 0xAbC123…
rail0 aliases add buyer 0xDeF456…
rail0 wallets alias 0xAbC123… payee  # same as 'aliases add', address-first order
rail0 aliases                        # bare command lists the address book
rail0 aliases rm payee               # remove (e.g. to repoint a name)

rail0 payments create --from @buyer --to @merchant -t USDC -a 10.50 -c 84532 -p @buyer-key
```

The JWT session token is **not** stored in the config file — it stays in the OS cache dir (written by `rail0 auth login`).

### Signing keys (OS keychain)

Save signing keys in the **OS keychain** and reference them as `@name` on the
`--private-key` flag, instead of pasting a raw key or exporting `RAIL0_PRIVATE_KEY`.
The same `@name` sigil as the address book — the **flag decides** which it means:
`@name` on `--private-key`/`-p` is a key, on `--from`/`--to`/`--address` it's an
address alias. When a signing command has no key and prompts for one interactively,
that hidden prompt also accepts `@name` (not just a raw 0x key).

The secret never touches the config file or your shell history (`keys add`
prompts for it, hidden); it lives in the keychain.

**There is no `rail0 keys` listing, on purpose.** A keychain cannot be enumerated,
so a listing could only replay a copy of the names kept next to the config — and
that copy drifts from what the keychain actually holds. Delete `config.yaml` to
start clean, or copy one between machines, and such a list names keys that are gone
and omits keys that are there, with nothing in its output to say which you are
looking at. A list that can be wrong is worse than no list. Ask about one key at a
time instead: `keys address <name>` reads the keychain itself and either derives the
address or tells you the key is not there, so it cannot be stale.

The names still sit in `config.yaml`, but only as a **hint for shell completion** —
a wrong suggestion at the TAB key is the whole cost of a stale entry.

That drift is also why `keys add` **refuses** to write over an entry the keychain
holds but the names do not list (a private key cannot be recovered, so it errors
rather than asking a yes/no you'd answer by reflex), and why `keys rm` clears one
anyway — otherwise the name would be neither addable nor removable. `keys address
<name>` is how you inspect one before deciding.

```sh
rail0 keys add payer            # prompts for the key (hidden), saves it as "payer"
rail0 keys address payer        # shows the derived 0x address (never the key)
rail0 balance payer             # on-chain balance of that address
rail0 keys rm payer             # remove

rail0 payments create -F @buyer -T @payee -a 1.00 -p @payer
```

### On-chain balance (`balance`)

`rail0 balance <address|@name|name>` reads a balance straight from the chain's RPC
nodes (like `cast balance`): no session, nothing signed. The argument is a `0x` address
or a saved key name (`@` optional — the address is derived, the key is never printed);
a name that is not a saved key is tried in the address book.

```sh
rail0 balance 0xABCD…                           # native balance on the default chain (arc)
rail0 balance @payer --token USDC               # one ERC-20 (symbol or 0x address)
rail0 balance payer --tokens --chain base       # native + every active rail0 token
rail0 balance 0xABCD… --rpc-url https://rpc.example.org -q
```

| Flag | Short | Description |
| --- | --- | --- |
| `--chain` | `-c` | Chain slug or id; defaults to the configured `chain` |
| `--rpc-url` | | Read from this node instead (its `eth_chainId` names the chain; `--chain`, if passed, must agree) |
| `--token` | `-t` | One ERC-20: a symbol from `rail0 tokens` (USDC) or a `0x` address (symbol/decimals read on-chain) |
| `--tokens` | | Native balance plus every active rail0 token of the chain |

The RPC endpoints are the chain's keyless `public_rpc_urls` from the gateway, tried in
order with a per-endpoint timeout until one answers. Output: `balance` (wei / base
units) and `balance_human` per asset; `-q` prints the raw value (one
`<asset> <symbol> <value>` line each when there are several), `--json` / `--pretty` /
`--agent` as everywhere. **On Arc the native gas token is USDC with 18 decimals**, while
the USDC ERC-20 (`--token USDC`) uses 6 — the same money on two scales.

```json
{
  "address": "0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266",
  "chain_id": 5042002,
  "chain": "arc",
  "chain_name": "Arc Testnet",
  "balances": [
    { "asset": "native", "symbol": "USDC", "decimals": 18, "balance": "1500000000000000000", "balance_human": "1.5 USDC" },
    { "asset": "0x3600000000000000000000000000000000000000", "symbol": "USDC", "decimals": 6, "balance": "2500000", "balance_human": "2.5 USDC" }
  ]
}
```

Backends: macOS Keychain, Windows Credential Manager, Linux Secret Service
(gnome-keyring/KWallet). On a system without one (e.g. **headless Linux**) the
keychain `keys` commands return an error — there, pass `--private-key` or set
`RAIL0_PRIVATE_KEY`.

### New wallet (`keys generate`)

No wallet yet? `rail0 keys generate` creates a new key pair **on your machine** and
prints its EIP-55 address and its private key (0x-prefixed hex). It is fully
offline — no gateway call, no update check — and writes nothing: not the config,
not the keychain, not a file.

```sh
rail0 keys generate           # address + private key on stdout, warning on stderr
rail0 keys generate --json    # {"address": "0x…", "private_key": "0x…"} — stdout stays clean JSON
```

> **The private key is shown once and cannot be recovered** — not by RAIL0, not by
> anyone. Store it right away in a password manager. Whoever has it controls the
> funds: never paste it into a website or a chat, never share it with RAIL0
> operators (they will never ask), and mind shell history, terminal scrollback,
> screen sharing and wherever you redirect stdout.

Next steps:

1. `rail0 keys add <name>` saves it in the OS keychain (prompted hidden), so you sign
   with `-p @<name>` instead of pasting it.
2. Register the **address** — never the key — with RAIL0: sign up as a merchant
   (`/signup` in the admin) or ask an operator for an invite, then claim the account
   from the emailed link by signing with this wallet (import the key into a wallet
   you control to sign there). After that, `rail0 auth login -p @<name>`.

Adding the address to an account you already have (`wallets create`) is currently
unavailable (`403 wallet_add_unavailable`).

---

## Signing modes

### Payer — `payments create` / `payments sign`

The payer creates the payment and signs the EIP-712 payload with their key
(`--private-key` / `-p`), submitting the signature in one step:

```sh
rail0 payments create -F @buyer -T @merchant -t USDC -a 10.50 -c arc -p @buyer-key
```

> **Auto sign-in.** The gateway requires a SIWE session for every `/payments`
> write and binds the payment to the payer (the `payer` must equal the signed-in
> address). `payments create` handles this: it signs in with the payer's key (the
> same `-p` key it signs the payload with) when there's no valid session for that
> address — so no separate `rail0 auth login` is needed, and the session's address
> matches `--from`. A stored session for the same address that would expire before the
> command finishes (a minute, plus the `--timeout` budget with `--wait`) is renewed and
> saved. If a session for a *different* address is already stored, that one is left
> alone: the sign-in serves this command only, and the CLI says so.

> **Replay safety.** Each `payments create` sends an `Idempotency-Key`, a fresh one per
> run unless you pass `--idempotency-key`. So simply running the command again after a
> lost response creates a **second** payment: do what the error says instead. When the
> create's answer was lost it names the key to repeat the command with; when the payment
> exists but its signature may not, it names the payment and `payments sign <id>`. Re-running with a key whose create already went
> through prints a note and returns that payment (exit 0) — it is already signed, so
> nothing is signed again; one replayed still `unsigned` is finished by signing it.

> **Checked before signing.** Before the payer's key signs anything, the CLI checks
> the payment the gateway created against the request you built: `payer`, `payee`,
> `token` (addresses compared case-insensitively), `mode`, `chain_id`, and `amount` in
> base units (your `--amount` scaled locally). The EIP-3009 authorization must be from
> the signing key, on that chain and token, addressed to the payment's RAIL0 contract,
> for exactly that amount. Any mismatch refuses to sign, and so does anything the check
> cannot compare: a created payment without a `rail0_contract` is refused, never signed
> unchecked. `payments sign` and `payments refund` run the same check against the
> fetched payment (its stored amount, or the refund `--amount` scaled by its decimals).
> Not yet checked: the
> authorization's `nonce`, which binds it to the payment terms on-chain — recomputing it
> needs the contract version, which the SDK cannot read from `GET /blockchains` yet.

**If the signature step fails** (a dropped connection, a rate limit, the wrong
key), the payment exists at `unsigned` with no signature. Don't create it again —
deposit the signature on the existing one:

```sh
rail0 payments sign 0xRail0Id… -p @buyer-key
```

If `payments sign` says the payment is unsigned but the gateway could not build its
signing payload, the gateway's chain read failed (usually a transient RPC issue):
retry the same command in a moment.

**Token/chain discovery from the payee.** On a terminal, if you give `--to` but
omit `--token` and/or `--chain`, the CLI looks up what that merchant accepts
(public `GET /payment_methods` for the payee address) and prompts you to pick
from those combinations — a single accepted method is used automatically. So a
buyer who knows only the merchant's address can run:

```sh
rail0 payments create -F @buyer -T @merchant -a 10.50 -p @payer
# → prompts "Select the token and chain the merchant accepts" (skipped if only one)
```

If you don't pass `--to` (or that merchant exposes no matching method), the
interactive form still helps: `--chain` and `--token` are offered as
**pickers from the public catalog** (`GET /blockchains`, then `GET /tokens` for
the chosen chain) rather than free-text — a single active chain/token is taken
automatically. All of this needs a **reachable gateway**; if none is reachable
it falls back to plain free-text prompts.

**Description prompt.** On a terminal, if `--description` (`-d`) is omitted the
CLI always asks for it — even when every required flag was supplied. It's
optional (leave it blank to omit), but it's the reconciliation reference, so
you're prompted to fill it in consciously rather than forget the flag.

**Validation happens up front.** A value you pass on the command line is checked
before any prompt is shown — a malformed `--amount`, an unknown `@alias`, or a
`--token` that isn't listed on the chain fails immediately, so you never answer
the description prompt only to have the whole command rejected afterwards.
Interactive prompts validate the same way, field by field: the form won't move to
the next field until the current one is valid (chain is asked before token, since
a token symbol is only meaningful on a chosen chain).

### Payee — action commands

Every on-chain action command (`authorize`, `charge`, `capture`, `void`, `release`, `refund`, `dispute`) is **atomic**: it prepares the unsigned transaction, signs it locally, and broadcasts it in a single step.

| Flag | Short | Description |
|------|-------|-------------|
| `--private-key` | `-p` | Caller's secp256k1 private key: 0x-prefixed hex, or `@name` for a key saved in the OS keychain (`rail0 keys add`) |
| `--wait` | `-w` | Block until the operation confirms on-chain (or fails) instead of returning at the `202` |
| `--timeout` | — | Max time to wait with `--wait`. Unset, it follows the payment's chain: **10× the chain's measured p90 settlement** (`settlement.p90_seconds` on `rail0 chains`), kept between `5m` and `15m` — never longer than the old fixed default, never short enough to report one slow-but-healthy operation as a failure. It stays `15m` when the chain has too few confirmed transactions to be measured, and on `payments redrive`, which holds no payment to read the chain from. Settlement is end to end — the chain's `safe`/`finalized` lag plus the gateway's pipeline — so it is minutes on some chains (~11 min on Arbitrum Sepolia) and seconds on others. A `--wait` that gives up exits non-zero, which a script reads as a failed capture, so raise it rather than lower it when in doubt; an explicit value always wins |
| `--idempotency-key` | — | Make a re-run safe: the same key returns the first transaction instead of opening a second — see [Safe re-runs](#safe-re-runs---idempotency-key) |
| `--yes` | `-y` | Skip the confirmation prompt (every action except `authorize`); required to run non-interactively |

**Waiting for confirmation.** The gateway returns `202` immediately and the indexer
confirms the on-chain event a moment later. Pass `--wait` to have the command poll
until the operation's transaction is `confirmed` (then print the settled payment)
or `failed`, instead of polling `payments get` by hand. You can also wait on an
existing payment: `rail0 payments wait <rail0Id> [--until <status>]` (default: until
no transaction is still in flight). Polling backs off: a read every 2s for the first
30s, then each pause half again as long, up to one every 10s — and a `429` is waited
out for its `Retry-After` rather than polled through.

While it waits it prints the transaction's hash and its page on the block explorer as soon
as they exist. When the wait gets longer than usual (the chain's p90 settlement, at least
30s, or one minute where the gateway has no figure) it also asks the chain itself, on the
public RPC the gateway publishes, and says whether the transaction is not in a block yet,
is there and succeeded, or reverted. That is information only: the gateway's answer alone
ends the wait.

**`@last`.** Wherever a command takes a payment's id, `@last` is the last payment created
from this machine on the current gateway:

```sh
rail0 payments create -F @buyer -T @merchant -t USDC -a 1.00 -c arc -p @buyer-key
rail0 payments authorize @last -p @merchant-key --wait
rail0 open @last --tx
```

The real id is printed before anything else, so check it before confirming: a payment
created from another window moves `@last` too. In a script use the id that `create -q`
prints; agent mode refuses `@last`.

**Confirmations.** Every irreversible action prompts for a `y/N` confirmation first;
pass `--yes` to skip it (and to run it in a non-interactive shell, where it otherwise
refuses rather than blocking on a hidden prompt). That covers every fund-moving
on-chain op — `capture`, `charge`, `void`, `release`, `refund`, `dispute`,
`dispute close` — and, identically, `auth revoke-all`, `keys rm`, `wallets delete`
(and `wallets update --active false`, the same operation), `wallets tokens disable`,
`webhooks delete` and `webhooks rotate-secret`. A sweep test asserts the whole
surface, so a new fund-moving command cannot ship ungated.

`webhooks rotate-secret` is gated for a reason that is easy to miss: it is not
undoable by rotating back. The previous secret is gone, and from that moment every
consumer still verifying `X-Rail0-Signature` against it rejects deliveries — so a
mistyped webhook id silently breaks production verification.

The signing key is resolved in this order: `--private-key` (`-p` / `--pk`, where `@name` pulls the key from the OS keychain) > `RAIL0_PRIVATE_KEY` env var. If none is set, the CLI prompts for the key **hidden** on a terminal (or reads one line from a piped stdin), so it never lands in the shell history or process arguments — the same masked input as `keys add`. In [agent mode](#agent-mode---agent) nothing is read from stdin: with no key the command answers `missing_private_key` (exit `2`) at once. A pipe that delivers nothing gets the same answer.

**Checked before signing.** The gateway prepares the transaction, but the CLI checks it
locally before your key touches it, and refuses to sign on any mismatch: it must be
value-0, on the payment's chain, from the signing key, addressed to the payment's RAIL0
contract (required: a transaction without `to`, or a payment without a
`rail0_contract`, is refused), call **the RAIL0 function you asked for** (its 4-byte selector — so a `void`
answered with `capture` calldata, or a `dispute` with `closeDispute`, is refused) on
**this payment's id**, and — for `capture` and `refund` — move **exactly the `--amount`
you typed**, scaled to base units locally. Like the refund authorization's check, the
amount check fails closed: if the token's decimals cannot be resolved, the command
refuses rather than signing unchecked.

#### Addressing a payment: UUID or rail0_id

Commands that take a payment argument (`get`, `transactions`, and the action commands) accept either form, passed straight through to the gateway, which resolves both:

- the payment **UUID** `id`;
- the logical **`rail0_id`** (`0x…`, 64 hex).

Either form needs the same authorization: the gateway serves a payment only to its payer or payee. The action commands sign in as their `-p` key; the reads (`get`, `transactions`, `wait`, …) use the stored session, which must be one of the two parties'. The CLI no longer pre-resolves the `rail0_id` client-side; a value that is neither a UUID nor a `rail0_id` is a clean 404.

---

## Commands

### Authentication

Every `/payments` operation requires a SIWE session (the gateway rejects anonymous writes and binds a created payment to the payer). **Every signing command signs in automatically as its own key** — `payments create`/`sign` with the payer key, the action commands with their `-p` key — so none of them needs a prior login (see [Payer — `payments create`](#payer--payments-create--payments-sign)). The commands that take no key (the payment reads, `payments redrive`, and the account views) use the session stored by `auth login`; for a payment read it must be the payer's or the payee's.

#### `auth login`

Obtain a JWT via SIWE (Sign-In With Ethereum) and cache it under `~/.cache/rail0/tokens/<digest of the base URL>` — one file per gateway; the exact path is printed on success and by `auth status`. **Any wallet can sign in — no gateway account is required** (a buyer signs in with just its key); an account only unlocks merchant features.

```sh
rail0 auth login -p 0xYourPrivateKey…
rail0 auth login -p @merchant-key -t   # also print the token + its expiry
```

The cache is **per gateway**, so pointing the CLI at another gateway switches session along with it rather than logging you out — come back and the earlier session is still there, if it has not expired.

On success the command prints the session (address, expiry) but **not** the raw token. Pass `--token` / `-t` to also print the token itself along with its duration and expiry timestamp, or fetch it later with [`rail0 token`](#token).

> Note: `auth login -p` accepts the same key forms as the payment action commands — a raw **0x-prefixed hex key**, an **`@name`** OS-keychain reference (`rail0 keys add`), or, with `-p` omitted, the **`RAIL0_PRIVATE_KEY`** environment variable.

#### `auth status`

Print the wallet address, account id, and expiry encoded in the cached JWT. The address
is in the EIP-55 mixed case, the same spelling `auth login` prints.

```sh
rail0 auth status
```

#### `auth logout`

Revoke the session on the gateway and remove the cached JWT. The result says what
happened: `session` is `none` (nothing was stored), `revoked`, or `abandoned` (removed
locally but not revoked — `session_detail` says why).
An operator's [write mode](#write-mode), if it is on, ends first: its token is revoked
and removed with the session.

```sh
rail0 auth logout
rail0 auth logout --json | jq -r .session
```

#### `auth revoke`

Revoke a token you hold **elsewhere** — kept by a script, a backend, another machine,
or found in a log — like Commerce Layer's token revocation (RFC 7009). `auth logout`
cannot reach it (it revokes the token stored here) and `auth revoke-all` needs the
address's key; this revokes exactly the token you give it, and the token itself is
the proof, so no session or key is needed. The gateway refuses it from then on, and a
write-mode token also ends the session it was minted from.

The token is never an argument, so it stays out of the shell history and the process
list: it is read from a hidden prompt, or from `--token-file` (a path, or `-` for
stdin; agent mode requires the flag).

```sh
rail0 auth revoke
rail0 auth revoke --token-file ./leaked.jwt
pbpaste | rail0 auth revoke --token-file -
```

Input that is not a bare JWT (quoted, or inside JSON) is refused before anything is
sent. The gateway answers the same for an expired, already-revoked or **foreign** token,
so the result says `accepted: true`, not that a live token was ended: check that the
current gateway is the one that issued it. On `token_store_unavailable` the revocation
could not be recorded and the token is still valid — retry. `local_session` is `removed`
when the token was this machine's session (or a write-mode token of it) for the current
gateway, otherwise `kept` or `none`.

#### `auth revoke-all`

End **every** session of an address: the ones on this machine, on other machines,
and any a thief is holding. `auth logout` revokes one token, the one stored here;
this is per **address**. The gateway records a cutoff instant and refuses every
earlier session of the address, including this machine's.

It is authorized by a fresh signature of the address's **key**, not by the session,
because whoever reacts to a leaked key holds the wallet, not the stolen token. The
signed message carries its own statement ("Sign out of RAIL0 everywhere"), so a
login signature cannot be replayed to trigger it. It asks first (`--yes` skips).

```sh
rail0 auth revoke-all -p @merchant-key
```

The result carries `cutoff_at`, and `local_session` says what happened to this
machine's stored session: `removed` (it was this address's, and is now dead),
`kept` (another address's, still valid) or `none`. Sign in again afterwards. If the
**key** itself leaked, ending its sessions does not make it safe: move the funds.

#### `token`

Print the cached session JWT and its expiry, so it can be copied or piped. If you're not logged in (or the token has expired), it suggests logging in instead. This is the **singular** session token — distinct from [`rail0 tokens`](#tokens), which lists the gateway's accepted payment tokens.

```sh
rail0 token
TOKEN="$(rail0 token --json | jq -r .token)"   # e.g. to call the gateway with curl
```

Exporting it does **not** configure the CLI — it reads the session from its cache file
and nowhere else.

Not available in [agent mode](#agent-mode---agent), where the token would land in the
agent's context: `rail0 token` and `rail0 auth login --token` answer
`unavailable_in_agent_mode` there. `rail0 auth status` says who is signed in and until
when, without the token.

---

### Account

`account` shows and edits the **profile** of the signed-in account — its id, name, email, `priority_tip` setting and timestamps — as opposed to [`wallets`](#wallets), which manages the addresses under it. It needs a login (`auth login`) by a wallet that belongs to an account; the account is the session's own, the id `auth status` prints. `--account <id>` (on the bare command and both verbs) names another account, which the gateway answers only for an **admin** — anyone else gets `403 not_your_account`. The account's `active` flag is operator-only and is not exposed.

#### `account` / `account get`

Show the account. Run bare or as `account get` — the same read.

```sh
rail0 account                          # the signed-in account
rail0 account get --pretty
rail0 account get --account 019e748b-… # another account (admin only)
```

| Flag | Short | Description |
|------|-------|-------------|
| `--account` | — | Account id; defaults to the logged-in session account (another account's needs an admin session) |

#### `account update`

Change the display name, contact email, priority-tip setting, payment windows and/or email notifications. At least one of `--name` / `--email` / `--priority-tip` / `--auth-ttl` / `--refund-ttl` / `--email-notifications` is required, and a name or email may not be blank — both are refused locally, before any request.

```sh
rail0 account update --name "Acme Store"
rail0 account update --name "Acme Store" --email ops@acme.example
rail0 account update --priority-tip=false   # minimum tip on the account's own transactions
rail0 account update --priority-tip         # back to the network's suggested priority fee
rail0 account update --auth-ttl 2d --refund-ttl 60d
rail0 account update --refund-ttl default # back to the gateway default
rail0 account update --email-notifications payments.disputed,payments.failed
rail0 account update --email-notifications none    # no mail
```

| Flag | Short | Description |
|------|-------|-------------|
| `--name` | — | New display name (unique across accounts) |
| `--email` | — | New contact email (unique across accounts) |
| `--priority-tip` | — | Tip the network's suggested priority fee on the account's own transactions (the default); `--priority-tip=false` uses the chain's minimum tip |
| `--auth-ttl` | — | Capture window of new payments: days or hours (`2d`, `36h`), or `default` |
| `--refund-ttl` | — | Refund and dispute window of new payments: days or hours (`60d`), or `default` |
| `--email-notifications` | — | **Replaces** the events emailed to the account: topics (repeated or comma-separated), `none` or `default` |
| `--account` | — | Account id; defaults to the logged-in session account (another account's needs an admin session) |

Name and email are **unique across accounts**: one another account already holds is refused with `409`, and the CLI says it is the name or email. A deactivated account, or a session signed in with a deactivated wallet, cannot change them (`403 account_deactivated` / `wallet_deactivated`) — a revoked key must not be able to redirect the contact email. An admin may update another account with `--account`; the gateway audits an operator's change with the values it replaced. No confirmation is asked: the change is not destructive, and another `account update` reverses it.

`--priority-tip` is the fee setting of the account's **own** transactions — authorize, capture, void, release, refund. On, the default, they tip the network's suggested priority fee; off, they pay the chain's minimum tip (0 on most chains, 25 gwei on Polygon PoS/Amoy): cheaper, and slower to confirm when the chain is busy. The buyer's dispute and close-dispute never read it. The flag is sent only when given, so `account update --name X` leaves the setting alone.

`--auth-ttl` and `--refund-ttl` set the deadlines the account's **new** payments are created with: how long an authorization can be captured, and how long a payment can be refunded or disputed. Each takes days or hours (`2d`, `36h`), or `default` to go back to the gateway default; a malformed or zero value is refused locally. The bounds are on the profile (`payment_windows` in `rail0 account`): outside them, or with the refund window less than a day past the authorization, the gateway answers `422 invalid_payment_windows`. Existing payments keep their signed deadlines.

`--email-notifications` chooses which events are emailed to the contact address. The list replaces the current one, `none` turns the mails off and `default` goes back to the gateway's set. The topics that can be emailed, and the default ones, are on the profile (`email_notification_options` in `rail0 account`); any other is `422 invalid_email_notifications`. A blank value is refused locally, so an unset variable cannot turn the mails off. Webhooks are not affected.

---

### Wallets

`wallets` manages **your own** account's wallets and requires a login (`auth login`) — the gateway now protects the whole account section with SIWE. When **listing**, `--account` defaults to the logged-in session's account; if given it must be your own account (another account's id is rejected with 403). Run bare to list; the verbs act on one wallet, named by its id or **0x address** (the wallet's own identity, unique per account). Address-book `@aliases` are for external addresses in `payments`, not for your own wallets. To discover **another** merchant's accepted wallets/tokens without logging in, use [`payment-methods`](#payment-methods).

A session is bound to the wallet it signed in with: reads cover every wallet of the account, but `update`, `delete` and `tokens` act only on that wallet (`403 not_your_wallet` otherwise). Adding a wallet (`wallets create`) is currently unavailable (`403 wallet_add_unavailable`).

#### `wallets` — list

Lists the account's wallets, each with its token holdings nested under `tokens`. A wallet with no tokens still appears (with an empty `tokens`), so it is never hidden just because nothing is associated.

```sh
rail0 wallets                                   # logged-in session account
rail0 wallets --account 019e748b-…              # your own account, stated explicitly
rail0 wallets --chain arc --symbol USDC --active true
rail0 wallets --default true --sort -created_at
```

| Flag | Short | Description |
|------|-------|-------------|
| `--account` | — | Your account id to list; defaults to the logged-in session account (must be your own — requires login) |
| `--chain` | — | Restrict the nested tokens to this chain id (wallets still listed) |
| `--symbol` | `-s` | Restrict the nested tokens to this symbol, e.g. `USDC` (wallets still listed) |
| `--active` | — | Filter the wallets by active flag (`true` or `false`) |
| `--default` | — | Restrict the nested token holdings to the default one (`true` or `false`) |
| `--token-active` | — | Restrict the nested token holdings by active flag (`true` or `false`) |
| `--sort` | — | Sort wallets, e.g. `-created_at` |
| `--page` / `--per-page` | — | Page through the wallets (the gateway's default page is 25) |

#### `wallets get <wallet>`

Every `wallets` verb that takes a `<wallet>` (`get`, `update`, `delete`, `balances`,
`tokens add/enable/disable`) accepts the wallet's UUID, its `0x` address, or an
[address-book](#address-book-aliases) `@alias`.

```sh
rail0 wallets get 0xABCD…
rail0 wallets get <wallet_uuid>
rail0 wallets get @merchant
```

#### `wallets create`

> **Currently unavailable.** The gateway refuses `wallets create` for every session with `403 wallet_add_unavailable`, and the CLI prints that adding a wallet is not available yet. A session is bound to the one wallet it signed in with. Adding another wallet returns with the merchant wallet-management section, which keeps the proof below, so the command stays.

Register a new EVM wallet address on the account. The gateway requires a **SIWE
proof-of-ownership** of the address being added, so this command needs the
private key **of that address**: it fetches a nonce, builds and signs the same
EIP-4361 message as `auth login` (for the added address), and submits the
message + signature. The added address need not be your session address (a
merchant may register several payee wallets), but the key must match `--address`
— the command derives the signer from the key and rejects a mismatch. Addresses
are globally unique; one already registered to any account is refused.

The key is resolved like every signing command: `-p` as a raw `0x` hex key, as
`@name` for an OS-keychain key (`rail0 keys add`), or `RAIL0_PRIVATE_KEY` (you
are prompted if none is set).

```sh
rail0 wallets create --address 0xABCD… -p @treasury --label "Treasury"
rail0 wallets create --address @merchant -p 0xYourKey…
```

| Flag | Short | Required | Description |
|------|-------|----------|-------------|
| `--address` | `-A` | yes | EVM wallet address to add (0x-prefixed, or `@alias`) |
| `--private-key` | `-p` | yes¹ | Signing key **of the address being added**: `0x` hex, `@name` (keychain), or `RAIL0_PRIVATE_KEY` |
| `--label` | `-l` | no | Human-readable label |

¹ Falls back to `RAIL0_PRIVATE_KEY`, then an interactive hidden prompt.

A new wallet **accepts no token**, so it cannot receive payments until you add one:
payment creation refuses a payee with no active holding. After a successful create the
command prints that next step on stderr (`rail0 wallets tokens add <address> …`), except
under `--quiet`. The result on stdout is unchanged.

#### `wallets update <wallet>`

```sh
rail0 wallets update 0xABCD… --label "New label" --active false
```

| Flag | Short | Description |
|------|-------|-------------|
| `--label` | `-l` | New wallet label |
| `--active` | — | Set active flag (`true` or `false`) |

`--active false` is the merchant's **revocation** switch, and it does more than hide a row:

- the address stops being offered by [`payment-methods`](#payment-methods), so buyers can no longer discover it and no new payment can name it;
- webhooks stop being dispatched for payments to it — deliberately: deactivation says "stop trusting this address", and an outbound push about its payments would contradict that.

Existing payments are unaffected. They carry their own payee address and settle whatever the flag says now.

**Switching it back on.** Every switch-off records who did it in the wallet's `deactivated_by` (`owner` or `operator`, shown by `wallets get`). A deactivated wallet's session is read-only (`403 wallet_deactivated`) except for one write: `wallets update <wallet> --active true` on its **own** wallet, which switches it back on when you switched it off yourself. A wallet an operator switched off — or one switched off before the gateway recorded who did it (`deactivated_by` null) — is refused with `403 wallet_deactivated_by_operator`, and the CLI tells you to ask an operator to reactivate it. Another wallet's session cannot change it at all (`403 not_your_wallet`). The flip side: a wallet you switched off can be switched back on by whoever holds its key, so a definitive revocation (a leaked key) must come from an operator.

The account's **only active wallet cannot be switched off** — the gateway refuses it with `422 last_active_wallet`. Login resolves the account from the signing wallet, so an account with no active wallet could neither act nor add a wallet back. Another wallet must be active first; adding one is currently unavailable, so sign in with a wallet you switched off and switch it back on (`--active true`), or ask an operator to reactivate one.

**Only the wallet you signed in with.** `wallets update`, `wallets delete` and `wallets tokens` act on the session's own wallet: another wallet of the same account is refused with `403 not_your_wallet`, and the CLI prints the hint to `rail0 auth login` with that wallet's key. Reads (`wallets`, `wallets get`, `wallets balances`) still cover every wallet of the account.

#### `wallets delete <wallet>`

**A soft delete, despite the verb.** The gateway sets `active=false` and keeps the row — it is the *same operation* as `wallets update <wallet> --active false`, with the same consequences and the same way back. Nothing is removed, nothing on-chain is touched, no funds move.

Both spellings exist because the API exposes a `DELETE` verb as well as the flag. Use whichever reads better where you are writing it. The same last-active-wallet guard (`422 last_active_wallet`) and own-wallet rule (`403 not_your_wallet`) apply.

```sh
rail0 wallets delete 0xABCD…                      # same as…
rail0 wallets update 0xABCD… --active false       # …this
rail0 wallets update 0xABCD… --active true        # back on (its own session, if you switched it off; else an operator)
```

> Contrast [`webhooks delete`](#webhooks), which really does destroy the record.

#### `wallets balances <wallet>`

Read a wallet's live on-chain balances across the configured chains. Each chain reports the native gas-token balance and the active token balances, or an error if that chain's RPC was unreachable (reported per chain, so one dead RPC never hides the others).

```sh
rail0 wallets balances 0xABCD… --chain base --symbol USDC
rail0 wallets balances @merchant --chain arc
```

| Flag | Short | Description |
|------|-------|-------------|
| `--chain` | | Restrict to one chain id |
| `--symbol` | `-s` | Restrict tokens to this symbol (e.g. USDC) |

#### `wallets tokens` — what a wallet accepts

A wallet's **token holdings** — the (chain, token) pairs it accepts — are what
[`payment-methods`](#payment-methods) offers buyers and what payment creation checks: a
wallet with no active holding cannot be paid. So registering a wallet is only half the
setup; this is the other half.

```sh
rail0 wallets tokens add 0xABCD… --chain base --token USDC --default
rail0 wallets tokens disable 0xABCD… USDC --chain base    # alias: remove
rail0 wallets tokens enable 0xABCD… USDC --chain base
```

- `add` is an upsert: a disabled holding is re-enabled, never duplicated. `--token` is a
  symbol resolved on `--chain`, or the token's `0x` address; both fall back to the
  configured `chain` / `token`.
- `enable` / `disable` take `<token>` as a symbol, an address, or the `token_id` shown by
  `rail0 wallets`, matched against the holdings the wallet actually has. When the wallet
  holds one symbol on several chains, `--chain` picks the chain; the CLI never guesses.
- A wallet with active holdings has exactly **one default**, the method buyers see first.
  The first holding takes it; `add … --default` moves it. The default cannot be disabled
  (`422 default_payment_method`), so move it first.
- Disabling is soft and reversible, and asks first (`--yes` skips the prompt). Payments
  already created with that token are unaffected.
- Only on the wallet you signed in with: another wallet of the account is refused with
  `403 not_your_wallet`.

#### `wallets alias <address> <name>`

Save an address-book alias, in address-first order — handy right after copying an address out of `wallets`. It's the same as [`aliases add <name> <address>`](#address-book-aliases) (arguments reversed) and obeys the same **unique-name** rule: an existing name is rejected, `rm` it first.

```sh
rail0 wallets alias 0xABCD… treasury
rail0 payments create --to @treasury -t USDC -a 10.50 -c 84532 -p @buyer-key
```

---

### Payment methods

`payment-methods` is the **public**, buyer-facing counterpart to `wallets`: it discovers which wallets and tokens a merchant accepts, **without a login**. Where `wallets` lists your own account (behind SIWE), this identifies **another** merchant by exactly one of `--account` (all its active wallets) or `--address` (just that one wallet). It returns the merchant's active wallets — `address`, `label`, `active` and `tokens`, with no wallet id (a payment names its payee by address) — each with the active tokens (and chains) it accepts: the values a payer needs to build a `payments create`.

```sh
rail0 payment-methods --account 019e748b-…       # all the merchant's active wallets
rail0 payment-methods --address 0xABCD…          # just that wallet
rail0 payment-methods --address @payee           # …or an address-book alias
```

| Flag | Short | Description |
|------|-------|-------------|
| `--account` | — | Merchant account id — list all its active wallets |
| `--address` | `-A` | A merchant wallet address (`0x…` or `@alias`) — list just that wallet |

Exactly one of `--account` / `--address` is required (mirrors the gateway's `GET /payment_methods`).

---

### Chains

#### `chains` (alias: `blockchains`)

List the supported blockchains. Every command's `--chain` takes a chain's `slug` or
its `chain_id` (see [Chains](#chains---chain-slugid)); `public_rpc_urls` are keyless RPC
endpoints for reading the chain directly (`rail0 balance`).

Filter with `--symbol` / `-s` (the chain's native symbol) and/or `--network-type` / `-n`
(`testnet` | `mainnet`); both match case-insensitively.

```sh
rail0 chains
rail0 blockchains                 # alias
rail0 chains --symbol USDC        # by native symbol
rail0 chains --network-type testnet
rail0 chains -s ETH -n mainnet    # combined
```

Each chain carries `settlement` — how long an operation has taken to settle **on this
gateway**, broadcast to confirmation, over a trailing window (`p50_seconds`,
`p90_seconds`, `sample_size`, `window_days`) — and a one-line `settlement_human` beside
it: `p50 11s · p90 19s (20 samples, 7d)`, or `n/a (3 samples)` while the chain has too
few confirmed transactions for the percentiles. A measurement, not a guarantee; the p90
is what sizes the default [`--timeout`](#payments-wait-rail0id) of a wait.

---

### Tokens

#### `tokens`

List the token catalog. Filter by chain with `--chain` / `-c`, by token symbol with `--symbol` / `-s` (case-insensitive), and by `--active` (`--active=false` for retired tokens only; omit it for every token).

```sh
rail0 tokens
rail0 tokens --chain arc
rail0 tokens --symbol USDC
```

---

### Webhooks

Manage webhook subscriptions for the authenticated account. A webhook subscribes to one or more payment-lifecycle topics and delivers a signed callback to your endpoint — one subscription means **one** shared secret and **one** circuit breaker however many topics it carries, and each delivery names the event that fired in `X-Rail0-Topic`. Two subscriptions for the same callback URL must not overlap, since the same event arriving twice under two different secrets is indistinguishable from a duplicate at the receiving end. All webhook commands require authentication.

#### Topics

`-t/--topic` completes these in the shell; the gateway is what validates them.

| Topic | Fires when |
| --- | --- |
| `payments.created` | a payment is created |
| `payments.signed` | the payer's signature is stored |
| `payments.authorized` | the authorization is confirmed on-chain — funds in escrow |
| `payments.charged` | a one-shot charge is confirmed |
| `payments.captured` | a capture (full or partial) is confirmed |
| `payments.voided` | the authorization is voided |
| `payments.released` | escrow is released back to the payer |
| `payments.refunded` | a refund is confirmed |
| `payments.authorization_expiring` | **a warning, not a transition**: an authorization with capturable funds (`authorized`, `partially_captured`) is about to lapse — its `authorization_expiry` falls inside the gateway's `AUTHORIZATION_EXPIRING_NOTICE` window (24h by default). Sent **once** per payment, while there is still time to capture; the status does not change and the payload's `transaction` is null. Seconds left = `payment.authorization_expiry` − `emitted_at` |
| `payments.expired` | a never-captured authorization's window lapsed (a window that already closed gets this, never `authorization_expiring`) |
| `payments.failed` | an on-chain attempt failed |
| `payments.disputed` | a dispute is opened |
| `payments.dispute_closed` | a dispute is closed |
| `payouts.confirmed` | a payout's transfer was mined with the expected ERC-20 `Transfer` |
| `payouts.failed` | a payout failed — its `error_code` says how (`reverted`, `dropped`, `cancelled`, …) |
| `payout_destinations.verified` | a payout destination was confirmed (`payouts destinations confirm`) |

Every payment payload carries `capturable_amount` and `authorization_expiry`.

#### Two ways to be off — and only one `enable`

A webhook delivers only while it is **active**, and there are two independent switches:

| | what turned it off | what turns it back on |
| --- | --- | --- |
| **disabled** | you ran `disable` | `enable` |
| **circuit open** | 10 consecutive failed *events* tripped the breaker | `reset-circuit`, and nothing else |

They are not interchangeable, and this is the trap worth knowing before you need it: **a tripped breaker also marks the webhook disabled**, so `enable` looks like it worked — it returns 200 with the webhook in the body — while the webhook stays silent, because the breaker is still open.

Read `active` in the response rather than trusting the exit code. It is false whenever either switch is off, and `circuit_state` says which.

The breaker never closes on its own: nothing is delivered while it is open, so no later success can reset it.

#### Checking a delivery you received

```sh
rail0 webhooks verify --body body.json \
  --timestamp 1770000000 --signature 5f2c… --secret-file secret.txt
```

`--timestamp` and `--signature` are the `X-Rail0-Timestamp` and `X-Rail0-Signature` headers; `--body` is the body **exactly as it arrived**. Everything happens on this machine: no request, no login. The secret comes from `--secret-file` (or `-` for stdin), or is asked for without showing it.

A failure names the cause as far as it can be told: the **body** was changed after it was signed (a line break added, JSON parsed and written again), the **date** is outside `--tolerance` (5 minutes; `0` skips it), or, when nothing else explains it, most likely the **secret**. For a delivery saved earlier pass `--at` with the time it was received. After a rotation add `--signature-previous`, and the report says which of the two secrets you have. Exit code `0` when valid, `1` when not.

#### Repairing a webhook that stopped delivering

```sh
rail0 webhooks event-callbacks <webhook_id> --status failed   # 1. what was it failing on?
rail0 webhooks update <webhook_id> --callback-url https://…   # 2. fix it
rail0 webhooks reset-circuit <webhook_id>                     # 3. let it deliver again
rail0 webhooks redeliver <webhook_id> <callback_id>           # 4. replay what was lost
```

Step 3 is not optional after a tripped breaker — `update` changes the URL but not the active state, so repointing a broken webhook at a working endpoint leaves it exactly as dead as it was. And doing 3 before 2 just spends another 10 events reopening the breaker.

Step 4 replays one failed attempt per call, taking the callback id from step 1's rows. It sends the recorded payload **verbatim** — the same event id, so a receiver that already processed it can deduplicate — under a fresh signature. The webhook must be active: a disabled webhook or an open circuit drops the replay silently, which is why it comes after step 3 (`enable` is enough when the webhook was only disabled by hand). Delivery is asynchronous — the command returns `{"status": "queued"}` — so check `rail0 webhooks event-callbacks <webhook_id>` for the new attempt.

#### The shared secret

Returned **once**, on `create` and `rotate-secret`. The gateway stores a hash, not the value, so it cannot be read back — capture it when it appears. `rotate-secret` is the recovery, not a lookup.

Rotation has a **grace window**: for `WEBHOOK_SECRET_GRACE` after `rotate-secret` (one hour by default, a gateway setting) every delivery is signed twice — `X-Rail0-Signature` under the new secret and `X-Rail0-Signature-Previous` under the replaced one — so a receiver still holding the old secret keeps verifying (against the previous header) and nothing in flight at rotation is rejected. Deploy the new secret within the window; past it the old key is gone, and a receiver not updated by then rejects every delivery, which counts as a failure and feeds the breaker. A second rotation inside the window drops the oldest key.

```sh
rail0 webhooks list --topic payments.captured --active true
rail0 webhooks get <webhook_id>
rail0 webhooks create --name "order lifecycle" --callback-url https://example.com/hook \
  -t payments.authorized -t payments.captured -t payments.voided -t payments.refunded
rail0 webhooks create --name "capture reminder" --callback-url https://example.com/hook \
  -t payments.authorization_expiring
rail0 webhooks update <webhook_id> --callback-url https://example.com/new
rail0 webhooks enable <webhook_id>
rail0 webhooks disable <webhook_id>
rail0 webhooks rotate-secret <webhook_id>
rail0 webhooks reset-circuit <webhook_id>
rail0 webhooks test <webhook_id>          # signed webhooks.test event now; shows what the endpoint answered
rail0 webhooks event-callbacks <webhook_id> --status failed
rail0 webhooks redeliver <webhook_id> <callback_id>
rail0 webhooks delete <webhook_id>
```

| Command | Description |
|---------|-------------|
| `list` | List webhooks (`--topic` shows subscriptions that *include* that event, `--active`, `--circuit-state`, `--sort`) |
| `get` | Fetch a single webhook |
| `create` | Register a webhook (`--name`, `--callback-url`, `-t/--topic` repeated or comma-separated; returns shared secret). At most **20 per account** (the gateway's `WEBHOOKS_PER_ACCOUNT` default): past it, 422 `webhook_limit_reached`. Disabled webhooks count toward the limit, deleted ones do not — delete one or add topics to an existing one |
| `update` | Patch `--name`, `--callback-url`, or `--topic` — the topic flag **replaces** the set, which is also how one is removed |
| `enable` | Clear the **manual** disable only — see [the two switches](#two-ways-to-be-off--and-only-one-enable) |
| `disable` | Stop deliveries reversibly, keeping the id and secret (`delete` is the permanent form) |
| `rotate-secret` | Issue a new shared secret (returned once) |
| `reset-circuit` | Close the breaker **and** clear the manual disable — the only way back from a trip |
| `event-callbacks` | Delivery attempts — the log to read when a callback did not arrive (`--status delivered\|failed`, `--response-code`, `--topic`, `--payment-id` as the payment's UUID or its 0x rail0_id — passed to the gateway as is, so any payment of the account matches whichever of its wallets it belongs to, `--since`, `--until`, `--sort`, `--page` / `--per-page`) |
| `redeliver` | Replay one recorded attempt's exact payload (same event id, fresh signature); async, returns `queued` — needs an active webhook, so `enable` / `reset-circuit` first. If the gateway's job queue is down nothing is queued: retry later |
| `verify` | Check a received delivery's signature on this machine, and say what is wrong — see [below](#checking-a-delivery-you-received) |
| `delete` | Destroy the webhook and its secret, permanently (unlike `wallets delete`, this one is real) |

---

### Events

The webhook events of the signed-in account as a list to **poll**: same ids, same bodies, whether or not a webhook subscribes to them. For an integration with no public endpoint, or to read what a webhook missed.

```sh
rail0 events list --since 2026-12-01T00:00:00Z --pretty
rail0 events list --after <event_id>                       # what came after it
rail0 events list --topic payments.captured,payments.refunded --per-page 100
rail0 events list --follow                                 # as they happen, like tail -f
```

| Flag | Short | Description |
|------|-------|-------------|
| `--after` | — | Id of the last event already handled: the page starts right after it |
| `--since` | — | Only events recorded at/after this ISO-8601 time, for a first call |
| `--topic` | `-t` | Only these topics; repeated or comma-separated |
| `--per-page` | — | Events per page, at most 100 |
| `--follow` | `-f` | Keep running and print each event as it happens, one per line, until Ctrl-C. Starts from now unless `--after` or `--since` is given. Piped or with `--json`: one JSON object per line. Not in agent mode |

Pages are **oldest first**. Keep the id of the last event you handled and pass it as `--after`: at once when more are waiting (a terminal prints the next command's `--after`, agent mode `"has_more"` and `"next_cursor"`), later when not. Events are kept 30 days and appear about two seconds after they happen.

---

### Health

#### `health`

Report gateway liveness/readiness, including database connectivity and active chain/contract counts.

```sh
rail0 health
```

---

### Open in the admin (`open`)

Opens the rail0 admin app in the browser: its home page, or — given a payment's
`rail0_id` (`0x…`) or UUID — that payment's page. `--console` opens the operator
console's page for it instead (it needs an admin session in the browser); `--print`
only prints the URL, as the command also does with no terminal or with `--agent`.

The address is the `admin-url` setting: `RAIL0_ADMIN_URL`, or
`rail0 config set admin-url https://…`.

`--tx` opens the payment's last transaction on its chain's block explorer instead (it reads
the payment, so it needs a login, and does not need `admin-url`).

```sh
rail0 open                        # the admin's home page
rail0 open 0xabc123…              # that payment's page
rail0 open 0xabc123… --console    # the console's page for it (operators)
rail0 open 0xabc123… --print      # just the URL
rail0 open 0xabc123… --tx         # its last transaction, on the chain's block explorer
```

### Disputes

> **Operations go through the gateway.** The gateway mirrors only the operations it prepared. A dispute, close-dispute, capture, void, refund or release sent to the RAIL0 contract directly — not with these commands — happens on-chain, but `rail0 payments get` keeps showing the previous status and balances and no webhook is sent; a merchant is not told about a dispute its buyer opened that way. The gateway records it for its operators as a sync error (`external_operation`).

#### `disputes`

List **every** dispute on the payments your wallet is party to (payer or payee), each
with its parent payment embedded. Requires login.

Open **and** closed: a closed dispute stops setting the `disputed` flag on
`payments list` — which reports current state — but stays listed here, so the history
remains visible. Filter with `--status open|closed`, sort with `--sort`, page with
`--page` / `--per-page`.

```sh
rail0 disputes
rail0 disputes --status open
rail0 disputes --sort -opened_at
```

Distinct from `payments disputes <rail0Id>`, which is the open/close history of **one**
payment.

Every dispute reads its reasons back next to the raw on-chain bytes32 (`reason`,
`close_reason`): `reason_code` / `reason_description` and `close_reason_code` /
`close_reason_description`. A dispute opened or closed with no reason (the zero bytes32)
has a null code and the description `No reason given`; a non-zero bytes32 outside the
dictionary — a direct contract call — has a null code and the description
`Unrecognised reason`.

#### `disputes reasons`

The dispute-reason dictionary: the codes `--reason` accepts on `payments dispute` and
`payments dispute close`, with what each means. Local — no login, no request.

| List | Codes |
| --- | --- |
| `open` | `not_received`, `not_as_described`, `damaged_or_defective`, `duplicate`, `incorrect_amount`, `cancelled`, `refund_not_received`, `unauthorized`, `other` |
| `close` | `resolved_with_merchant`, `withdrawn`, `item_received`, `other` |
| `system` | `full_refund` — recorded by the protocol when a full refund closes the dispute; never chosen |

On-chain each reason is the bytes32 `keccak256("rail0.dispute.<code>")`; `--json` (or
piped output) adds it to every row.

```sh
rail0 disputes reasons
rail0 disputes reasons --kind close
rail0 disputes reasons --json
```

---

### Analytics

#### `analytics summary` / `timeseries` / `breakdown`

The account's sales analytics. Requires an **account**: a wallet-only session gets
`403 account_required`, because these are the merchant's figures rather than an
address's.

All three take the same filters — `--mode`, `--status`, `--token`, `--chain`,
`--from`, `--to`, `--payee`.

By default the figures cover the **whole account** — every wallet it owns. `--payee`
restricts them to **one** of the account's wallets: a `0x` address or an `@alias` from the
address book (resolved locally, like the other address flags). A wallet the account does
not own is refused with `403`, a malformed address with `400`.

```sh
rail0 analytics summary                          # orders, disputes, refund/dispute rates, volume
rail0 analytics summary --from 2026-01-01T00:00:00Z
rail0 analytics timeseries --interval week       # day (default) | week | month
rail0 analytics breakdown --by token             # token | chain | mode | status | operation
rail0 analytics summary --payee @shop-eu         # just one of the account's wallets
```

Volume figures carry a `*_human` companion (`gross_human`, `settled_human`,
`escrowed_human`, `captured_human`, `refunded_human`, `volume_human`) beside the raw base units, using the `decimals` each
row already carries — so no token lookup is involved, and a row whose token has left
the catalog simply has no companion rather than a figure at a guessed scale.

Two nulls that are deliberate, not missing data: a **timeseries** row carries a volume
only when a single token *and* chain are filtered, and a **breakdown** by `mode` or
`status` carries none at all — a group spanning several tokens has no single unit to
add up in.

**`summary` is exempt**, and it is worth knowing which rule applies where: its volume is
broken out per (token, chain) already, so every figure has one unit behind it and can be
read directly. It never returns a null for this reason.

---

### Payments

#### `payments create`

Create a payment, sign the EIP-712 payload with the payer's key, and submit the signature in one step.

| Flag | Short | Required | Default | Description |
|------|-------|----------|---------|-------------|
| `--from` | `-F` | yes | — | Payer wallet address (0x-prefixed) |
| `--to` | `-T` | yes | — | Payee wallet address (0x-prefixed) |
| `--token` | `-t` | yes | — | Token symbol as in `tokens` (e.g. `USDC`) |
| `--amount` | `-a` | yes | — | Amount in token units (e.g. `10.50`) |
| `--chain` | `-c` | yes | — | Chain slug (`arc`) or id as in `chains` |
| `--charge` | `-C` | no | (off) | Create with mode `charge` (immediate, no escrow); default is `authorize` (escrow + capture) |
| `--description` | `-d` | no | — | Reconciliation note (e.g. order id); prompted on a terminal when omitted |
| `--payment-file` | `-f` | no | — | JSON file with the full request body: `chain_id`, `mode` (`authorize` or `charge`), `amount`, `token` (the contract address), `payer`, `payee` required, `description` optional. The file is the whole request: `-F -T -t -a -c -C -d` and the stored chain/token defaults are ignored with it, so put `"mode": "charge"` in the file instead of passing `-C` |
| `--private-key` | `-p` | yes | — | Payer's key — creates and signs locally in one step |
| `--idempotency-key` | — | no | fresh per run | Reuse to retry the same create without minting a second payment |

```sh
rail0 payments create \
  -F @buyer -T @merchant -t USDC -a 10.50 -c arc \
  -p @buyer-key
```

If required flags are missing and stdin is a TTY, an interactive form launches automatically.

---

#### `payments get <rail0Id>`

Fetch the current status of a payment, including its last **confirmed** on-chain balances (mirrors the indexer reports, not live reads — a broadcast but unconfirmed capture or refund is not in them yet) and the transaction list.

```sh
rail0 payments get 0xabc123…
```

| Status | Description |
|--------|-------------|
| `unsigned` | Created; payer signature not yet submitted |
| `signed` | Payer signature stored; awaiting payee action |
| `authorized` | Funds held in escrow; capture available |
| `charged` | One-shot charge executed; refund available |
| `captured` | Funds fully captured by payee |
| `partially_captured` | Partial capture; remaining escrow still capturable |
| `voided` | Authorization cancelled (only before any capture); funds returned to payer |
| `released` | Full authorization released back to payer (total release, nothing captured) |
| `refunded` | Fully settled (both balances zero), by refund or by a final release |
| `partially_refunded` | Legacy — no longer produced; a partial refund now leaves the status unchanged |
| `expired` | Authorization window closed with nothing captured — the escrow is still on-chain and `release` (or `void`) recovers it |

---

#### `payments update <rail0Id>`

Change a payment's off-chain fields, in any status, closed ones included. They live only on the gateway (in nothing signed on-chain), so no signing key is needed, no money moves and no webhook is sent. Requires login.

- `--description`/`-d` (either party, max 255 characters), or `--clear` to remove it — not both.
- `--note` — the **payee's** internal note (max 2000 characters), never shown to the payer.
- `--reference` / `--reference-origin` — the payment's identifier in your own system and which system (a lowercase slug, e.g. `commercelayer`). Clearing the reference clears its origin.

The last three are the payee's (the payer gets `403 not_the_payee`); pass one as `""` to clear it. Only the flags given are sent, and at least one is required.

```sh
rail0 payments update 0xabc123… -d "spring collection"   # set the description
rail0 payments update 0xabc123… --clear                  # remove it
rail0 payments update 0xabc123… --note "refund agreed by email"
rail0 payments update 0xabc123… --reference ORD-1042 --reference-origin commercelayer
```

There is no `failed` payment **status**: `failed` belongs to a **transaction**. A
payment whose transaction reverts keeps the status it already held — the gateway
records the revert on the payment as `last_error_code` / `last_error_message` and
changes nothing else — so the operation can simply be attempted again. A reverted
attempt shows up in `rail0 payments transactions <rail0Id>`, under the transaction's
own status.

---

#### `payments list`

List payments for the authenticated wallet (requires login). Filter with `--status`,
`--mode`, `--payer` / `--payee`, `--token`, `--chain`, `--disputed`, `--operation`, `--reference` / `--reference-origin`,
`--rail0-id`, `--min-amount` / `--max-amount`, and `--created-from` / `--created-to`
(ISO-8601); sort with `--sort`.

`--status` takes **several values**, repeated (`--status authorized --status
partially_captured`) or comma-separated (`--status authorized,partially_captured`), and
matches payments in **any** of them — that example is every payment with escrow still
capturable. Each value is checked against the payment-status vocabulary before any
request, and an unknown one is refused by name.

`--operation` keeps payments carrying at least one transaction of that operation, so
`--operation dispute` finds every payment that was **ever** disputed, which `--disputed`
(an **open** dispute) does not.

`--min-amount` / `--max-amount` are **decimals in token units** (`1.00`), like every
other amount flag, and require `--chain` and `--token`: converting them to the base
units the gateway filters on needs the token's decimals, and an amount range across
tokens with different scales doesn't describe anything. They used to take base units —
the only flags in the CLI that did — so `--min-amount 1.00` quietly meant one
millionth of a USDC and matched everything.

```sh
rail0 payments list
rail0 payments list --sort -created_at
rail0 payments list --status authorized,partially_captured
rail0 payments list --status authorized,partially_captured --sort authorization_expiry   # still to capture, the soonest to lapse first
rail0 payments list --chain arc --disputed
rail0 payments list --chain arc --token 0x3600… --min-amount 1.00
rail0 payments list --operation refund --created-from 2026-09-01T00:00:00Z
```

**`--csv`.** Writes the result as CSV instead of JSON — one page, or every page with
`--all` — with the admin export's columns plus the two deadlines: amounts in base units
and as decimals (`amount_human`, empty when the scale is unknown), `reference` /
`reference_origin`, the payee's `merchant_note` (empty on rows where you are the payer),
`authorization_expiry` / `refund_expiry` as RFC 3339. Free text that a spreadsheet would
run as a formula (`=`, `+`, `-`, `@`) is prefixed with `'`. It cannot be combined with
`--agent`, `--quiet` or `--pretty`.

```sh
rail0 payments list --all --csv > payments.csv
rail0 payments list --created-from 2026-10-01T00:00:00Z --all --csv > october.csv
```

**`--scope all` (admin).** The operator's list: every payment on the gateway, with the
same filters, on the same command. It needs an admin session — anyone else gets `403`,
never a silent narrowing to their own payments. Three filters exist only there, and the
CLI refuses them without it (the gateway would ignore them and hand back your own list,
which reads as an answer): `--account <id>` keeps payments whose payee is one of that
account's wallets, `--has-error` those carrying a `last_error_code` (`--has-error=false`
for the clean ones), and `--expiring-within <duration>` the `authorized` payments whose
hold lapses within that time (`24h`, `90m`; sent as whole seconds, up to 90 days).

```sh
rail0 payments list --scope all --has-error                 # every failing payment, any account
rail0 payments list --scope all --expiring-within 24h       # holds lapsing within a day
rail0 payments list --scope all --account 019e748b-… --all  # one merchant's incoming payments
```

---

#### `payments transactions <rail0Id>`

One row per on-chain attempt the payment has produced, newest first by default.

**This is the view `--wait` watches.** It polls this table for the attempt it created and returns when that row reads `confirmed` or `failed` — so it is also where to look when a `--wait` timed out, or when an operation was submitted without one. The row's status says whether the chain has spoken yet, and a failed row carries the decoded revert reason.

A payment can hold several rows for the same operation (a retried broadcast, or successive partial captures), which is why the balances a payment reports are the last **confirmed** ones and not the last submitted.

```sh
rail0 payments transactions 0xabc123…
rail0 payments transactions 0xabc123… --sort -confirmed_at
rail0 payments transactions 0xabc123… --operation capture --status failed
rail0 payments transactions 0xabc123… --status submitting,submitted   # on its way to the chain
```

`--sort` takes `created_at`, `updated_at`, `block_number` or `confirmed_at`;
`--operation` and `--status` use the transaction vocabularies (`close_dispute`,
`failed` and the rest), which `--status` on `payments list` does not. Like there,
`--status` takes several values (repeated or comma-separated) and matches any of them;
each is checked locally first.

#### `payments transaction <rail0Id> <transaction_id>`

One transaction, by the id the lifecycle commands print when the gateway accepts an
operation: its status, the decoded reason of a failed one, and whether a stuck one is
`redrivable`.

#### `payments redrive <rail0Id> <transaction_id>`

Re-broadcast a transaction that was prepared and **signed** but never reached the chain
(a worker that died in between, a drained queue). The same signed bytes go out again;
no new signature is asked for and nothing about the payment changes. Only a row reading
`redrivable: true` qualifies. A `pending` row without a signature is unfinished, not
stuck, so re-run the operation instead. Payee only, and it takes no key: it runs on the
stored session, so `auth login` as the payee first. `-w/--wait` blocks until it
confirms. The gateway also redrives on its own recovery cadence; this asks for it now.
When the gateway's job queue is unreachable it answers 503 `queue_unavailable`: nothing
was enqueued and the transaction is unchanged, so retry later.

```sh
rail0 payments transaction 0xabc123… 7f1c0c8e-…
rail0 payments redrive 0xabc123… 7f1c0c8e-… --wait
```

---

#### `payments history <rail0Id>`

Print a payment's chronological timeline: the `created` and `signed` milestones plus one entry per on-chain transaction (`authorize`, `capture`, `void`, `release`, `refund`, `dispute`, `close_dispute`), oldest first. Only the significant fields are shown per entry (time, event, status, amount, tx hash, block). It is assembled client-side from a single `payments get` — there is no dedicated gateway endpoint.

Requires login: the timeline is assembled from `payments get`, which the gateway serves only to the payment's payer or payee. The `rail0_id` (or UUID) argument is resolved by the gateway in-path.

```sh
rail0 payments history 0xabc123…
```

---

> **Interactive prompts (operations).** On a terminal, the action commands below
> (`authorize`/`charge`/`capture`/`void`/`release`/`refund`/`dispute`/`dispute close`)
> prompt for anything you didn't pass: omit `<rail0Id>` to pick from a list of your
> payments the operation can act on; omit `-a`/`--amount` (capture/refund) or
> `--reason` (dispute, dispute close) to pick it from the list — its first entry, "No
> reason", goes on without one. The signing key (`-p`) is prompted
> **hidden** if you pass neither `-p` nor `RAIL0_PRIVATE_KEY`, so it never reaches
> the shell history or the process arguments. In a non-interactive shell a missing
> required value is a clear error instead.

#### `payments authorize <rail0Id>`

Prepare the `authorize()` transaction pulling funds into escrow. Payer signature must be submitted first.

```sh
rail0 payments authorize <rail0Id> -p @merchant-key
```

---

#### `payments charge <rail0Id>`

Prepare the `charge()` transaction — authorize + capture in one call (no escrow). Payment must have been created with `-C` / `--charge`.

```sh
rail0 payments charge <rail0Id> -p @merchant-key
```

---

#### `payments capture <rail0Id> -a <n>`

Prepare the `capture()` transaction. Partial captures supported: pass `-a` less than `capturableAmount`.

```sh
# Full capture
rail0 payments capture <rail0Id> -a 1.00 -p @merchant-key

# Partial capture
rail0 payments capture <rail0Id> -a 0.50 -p @merchant-key
```

---

#### `payments void <rail0Id>`

Prepare the `void()` transaction — cancels authorization and returns escrowed funds to payer. Callable on an `authorized` or `expired` payment with nothing captured yet, by the payee; the contract's `void` has no expiry check, so an expired, untouched authorization can still be voided.

```sh
rail0 payments void <rail0Id> -p @merchant-key
```

---

#### `payments release <rail0Id>`

Prepare the `release()` transaction — returns remaining escrowed funds to payer after `authorizationExpiry`. Only the payer or the payee may release — the contract accepts no other sender, and the gateway refuses anyone else with 422 `release_submitter_not_a_party`. The caller is whoever the signing key belongs to (derived from the key), so pass the payer's key to release as the payer.

The status becomes `released` only on a total release (nothing captured). After a capture it stays unchanged while a refundable residual remains — unless the captured part was already refunded, in which case the release leaves both balances at zero and the payment closes as `refunded`.

```sh
# Payee releases
rail0 payments release <rail0Id> -p @merchant-key

# Payer releases (just use the payer's key)
rail0 payments release <rail0Id> -p @buyer-key
```

---

#### `payments refund <rail0Id> -a <n>`

Prepare the `refund()` transaction. Partial refunds supported.

```sh
rail0 payments refund <rail0Id> -a 1.00 -p @merchant-key
rail0 payments refund <rail0Id> -a 1.00 --reason returned --note "Size too small" -p @merchant-key
```

`--reason` and `--note` are optional and say why. The gateway keeps them off-chain and **both parties can read them**, the payer included. `--reason` is one of `requested_by_customer`, `order_cancelled`, `returned`, `out_of_stock`, `duplicate`, `fraudulent`, `other`; `--note` is at most 255 characters. A bad one is refused before anything is signed (`422 unknown_refund_reason` / `invalid_refund_note`). A re-run that finds the refund already prepared under the same `--idempotency-key` keeps the reason and note it was prepared with.

---

#### `payments dispute <rail0Id>` / `payments dispute close <rail0Id>`

Open or withdraw a dispute. **Payer only**, so these sign with the buyer's key; signal-only
(no money moves), but still on-chain transactions, so `--wait` applies. A merchant cannot
dismiss a dispute — a full `refund` closes it. `payments disputes <rail0Id>` lists one
payment's open/close history.

`--reason` is **optional**: a code from the dispute-reason dictionary — the **open** list
for `dispute`, the **close** list for `dispute close` (see [`disputes reasons`](#disputes-reasons))
— or exactly that code's bytes32. It is checked locally, so a typo fails with the valid
codes before anything is signed; the gateway refuses anything else with 422
`unknown_dispute_reason`. Leave it out (or pass the all-zero bytes32) for no reason: the
dispute records the zero bytes32 and reads back as `No reason given`. On a terminal a
missing `--reason` opens the picker with **No reason** as the first entry; in a script it
simply means no reason.

```sh
rail0 payments dispute <rail0Id> -p @buyer-key --reason not_received --wait
rail0 payments dispute close <rail0Id> -p @buyer-key --reason withdrawn --wait
rail0 payments dispute <rail0Id> -p @buyer-key --wait   # no reason (picker on a terminal)
```

---

#### `payments wait <rail0Id>`

Block until a payment settles — no transaction still in flight — or, with `--until
<status>`, until it reaches that status; it stops early with an error once the status
can no longer be reached. Runs on the stored session.

Without `--timeout` the deadline is sized from the payment's chain: 10× its measured p90
settlement (see `rail0 chains`), kept between `5m` and `15m`, and `15m` when the chain
is not measured yet. The first poll is what names the chain, so this costs no extra
read of the payment (at most one `GET /blockchains` per process).

```sh
rail0 payments wait <rail0Id> --until captured
```

---

### Payouts

> **Hidden for now.** Payouts are not part of rail0's first phase: the gateway answers every payout route `404 unknown_route` unless it runs with `RAIL0_FEATURE_PAYOUTS` on. So `rail0 payouts` is left out of `--help`, shell completion and the generated reference (`docs/cli`, `docs/man`). It still runs when typed, against a gateway that has the feature on, and everything below describes it as it is.

Move a merchant wallet's tokens to a deposit address at a venue of your own — an exchange account, Circle Mint, another wallet you control. The gateway builds an unsigned ERC-20 `transfer` from the wallet to a registered **destination**; the CLI checks it is exactly that transfer (the destination's token and chain, its address, the amount, value 0, from your key's wallet) and signs it locally. The gateway never holds funds or keys and never talks to the venue. Every payout command needs a login; reads cover the whole account, writes act for the wallet you sign in with, which must be the destination's. A **deactivated account is read-only**: it cannot prepare, send or change payouts or destinations (`403 account_deactivated`).

#### First payout to a new venue

```sh
# 1. register the deposit address — you confirm you checked the details at the venue
rail0 payouts destinations add -c arc -t USDC -A 0xVenueDeposit… \
  -l "Exchange USDC (Arc)" --min-amount 10

# 2. send the proof: 1 token unit, raised to the minimum (--wait: until confirmed)
rail0 payouts send --destination <destination_id> --proof -p @merchant-key --wait

# 3. once the venue shows the proof CREDITED (not just mined)
rail0 payouts destinations confirm <destination_id>

# 4. pay out — a decimal, or all: the balance minus the reserves kept back
rail0 payouts send --destination <destination_id> --amount 250.00 -p @merchant-key
```

A destination is bound to **one chain and one token**: an EVM address is the same string on every chain, but a venue credits only the network it issued the address for. Generate the deposit address at the venue with the network set to `--chain`.

#### Label

Every destination has a **label** (`--label` / `-l`), **required** and **unique in the account, ignoring case**: two live destinations may not share one (`409 payout_destination_label_taken`); deleting a destination frees its label. It is trimmed before it is sent, and a blank one is refused. `destinations add` without a label prompts for it on a terminal, and is a usage error (`label_required`) without one or with `--agent`, before any request; `update --label ""` (or only spaces) is refused locally the same way.

#### Confirming the details (`--confirm-details`)

`destinations add`, and an `update` that **changes** the minimum, show what will be registered followed by the gateway's details statement (`details_v1`):

> I have checked the address, network, token and minimum deposit on the venue's deposit page and confirm they are correct. Funds sent to a wrong address or network, or below the venue's minimum, may be permanently lost and cannot be recovered by rail0.

and need your explicit consent: a y/N prompt (default **no**) on a terminal, or `--confirm-details` without one or with `--agent`. Without it nothing is sent. `--yes` does **not** count — a script that passes it everywhere must not attest, by accident, to having checked a page nobody looked at. The gateway records the attestation (version, who, when) in the destination's audit trail.

#### Minimum

`--min-amount` is the venue's minimum deposit. A venue may ignore a deposit below it, and that deposit can be lost for good — so payouts below it are refused (`payout_below_minimum`) and the proof is raised to it. Because the proof is raised to it, the gateway caps it at **100 units of the token** (`--min-amount 100.00` for USDC) on `add` and `update`; above that it answers `422 minimum_too_high`. Raising it above the destination's latest proof takes the verification away: the destination needs a new proof.

The minimum is **required**, and stated explicitly: `destinations add` takes `--min-amount <decimal>` (the figure — never negative; `0` is an ordinary figure) **or** `--no-minimum` when the venue has none (sent as `no_minimum: true`, never as a `0`). Passing neither prompts for it on a terminal — an empty answer is not accepted, type `none` if the venue has none — and is a usage error (`minimum_required`) without one or with `--agent`, before any request; passing both is a usage error (`minimum_conflict`). On `update`, `--min-amount ""` is refused locally: `--no-minimum` states the venue has none (and removes a figure), `--min-amount <decimal>` sets a figure (and clears `--no-minimum`); like any change of the minimum, either asks for the details confirmation. Destinations show it in their `minimum` field: the figure, `none` (the merchant stated the venue has none), or `not set` — a destination registered before the minimum was asked; state it with `update`:

```sh
rail0 payouts destinations update <destination_id> --min-amount 10 --confirm-details
rail0 payouts destinations update <destination_id> --no-minimum --confirm-details   # the venue has none
```

It is a **decimal in token units** (`10.00`), converted with the token's decimals, like every other amount flag.

#### Reserves (decided at payout time)

A destination stores no reserve: every payout decides, when it is prepared, what it keeps back in the wallet. Both reserves are kept **by default**:

- the **refund reserve** — the refundable balance of the wallet's payments in that token still inside their refund window (a refund is pulled from the payee wallet, so an emptied wallet fails it);
- the **gas reserve** — only on a chain whose gas is paid in this very token (Arc's USDC): the gas for those refunds and for the captures the wallet still owes. On such a chain the transfer's own gas allowance is kept back too.

They bound `--amount all` and a typed amount alike. `send` and `prepare` take `--no-refund-reserve` / `--no-gas-reserve` to skip one **for that payout only** (sent as `keep_refund_reserve` / `keep_gas_reserve: false`) — a later refund, or a later capture or refund without the gas to pay for it, **may then fail**. The payout records what it kept back (`refund_reserve`, `gas_reserve`), and the `send` / `submit` prompts show it.

```sh
rail0 payouts destinations reserves <destination_id>          # balance, both reserves, gas allowance, available
rail0 payouts destinations reserves <destination_id> --json   # the gateway's record (base units and counts)
rail0 payouts send --destination <destination_id> --amount all --no-refund-reserve -p @merchant-key
```

`available` is what `--amount all` moves with both reserves kept. The figures are computed now (balance and fees read from the chain) and can move by the time you send.

#### `payouts destinations` — list (also `destinations list`)

```sh
rail0 payouts destinations --status verified
rail0 payouts destinations get <destination_id>
rail0 payouts destinations --include-deleted               # deleted ones too (deleted_at set)
rail0 payouts destinations update <destination_id> --label "Exchange (main)"
rail0 payouts destinations update <destination_id> --min-amount 25 --confirm-details
rail0 payouts destinations update <destination_id> --no-minimum --confirm-details
rail0 payouts destinations disable <destination_id>     # reversible; any wallet of the account
rail0 payouts destinations enable <destination_id>      # keeps the verification it had
rail0 payouts destinations events <destination_id>      # its audit trail and its payouts'
rail0 payouts destinations reserves <destination_id>    # what a payout would keep back now
rail0 payouts destinations delete <destination_id>      # asks y/N (--yes to skip); cannot be undone
```

`delete` (only the destination's own wallet) removes it from the lists and frees its payment method — one destination per token and chain — so another address can be registered there, and its label; the record is kept — `get` and `events` still read it, with `deleted_at` set and status `disabled`, and its payouts keep naming it — but it takes no further change and cannot be re-enabled. `delete` and `disable` both settle the destination's pending payout first: an unsigned one fails `cancelled`; a **signed** one refuses the switch-off (`409 payout_already_signed`) because its transaction may still be mined. `confirm` asks y/N (`--yes` to skip) — confirm only after you see the deposit at the venue: a transfer can be mined and never credited.

#### `payouts send`

Prepare → verify → sign → submit in one step, with the destination wallet's key (`-p`, `@name`, `RAIL0_PRIVATE_KEY`, or a hidden prompt). Before signing it shows the amount, token, deposit address, network, sending wallet and the reserves kept back (or skipped, with `--no-refund-reserve` / `--no-gas-reserve`) and asks to confirm (y/N); `--yes` skips it and is required without a terminal. With `--amount all` or `--proof` the gateway computes the amount; to see the exact figure first, use `prepare` + `submit`. A payout to a disabled or not-yet-verified destination is refused before the prompt.

The result is the payout, `submitted` with its `transaction_hash` (`-q` prints the hash); it turns `confirmed` once its block is final. A node refusal (502) leaves it `pending` and signed: `payouts resend <id>`.

**If the submit's answer is lost** (a timeout, a cut connection, a 5xx) the CLI reads the payout back before answering: one that went out is reported as the success it is; one never signed fails as before, and sending again is safe; one signed but not yet broadcast, or that cannot be read, exits `11` with its id. Then use `payouts get <id>` or `payouts resend <id>`, never a new `send`: payouts take no idempotency key, so a new one can pay twice.

**`-w/--wait`** (also on `submit` and `resend`) keeps polling the payout instead, on the same loop as the payment waits: the result is the payout once `confirmed`, and a `failed` one exits `1` with its `error_code`/`error_detail` (for `submission_timeout` and `dropped`, which are not final, the message names `report-hash`). A payout is `confirmed` only at the chain's finality, so the wait can run past the first receipt. `--timeout` follows the [payment actions' convention](#payee--action-commands): unset, 10× the chain's measured p90 settlement kept within `5m`–`15m`. A wait that runs out exits `11` — the transfer may still be in flight: check it with `payouts get <id>`, never send it again. Progress goes to stderr (every ~10s off a terminal); `--json`, `-q` and `--agent` behave as on the payment waits.

```sh
rail0 payouts send --destination <destination_id> --amount 250.00 -p @merchant-key --yes --wait
rail0 payouts submit <payout_id> -p @merchant-key --wait --timeout 10m
```

#### `payouts prepare` / `payouts submit <payout_id>`

`prepare` builds the payout without signing and prints it — the exact `amount`/`amount_formatted` and `unsigned_transaction`. Then either `submit <id> -p …` (verify against the destination read again, confirm, sign, submit), or sign it with a wallet of your own and report the hash with `report-hash`. Only a pending, **unsigned** payout can be signed; a signed one is `resend`'s.

#### `payouts` — list (also `payouts list`), `get`, `events`

```sh
rail0 payouts --status submitted,confirmed --purpose payout
rail0 payouts list --destination <destination_id> --created-from 2026-10-01T00:00:00Z
rail0 payouts get <payout_id>
rail0 payouts events <payout_id>
```

A payout goes `pending` → `submitted` → `confirmed`, or `failed` with an `error_code`: `reverted`, `foreign_transfer`, `dropped`, `submission_timeout`, `cancelled`. One pending payout per destination: a new prepare replaces an unsigned one.

#### `payouts resend` / `cancel` / `report-hash`

```sh
rail0 payouts resend <payout_id>                  # same signed bytes again: mined once at most (--wait to follow it)
rail0 payouts cancel <payout_id>                  # an UNSIGNED pending payout; frees the destination
rail0 payouts report-hash <payout_id> 0x5c50…     # a transfer you broadcast yourself
```

`report-hash` also brings back a payout that failed `submission_timeout` or `dropped` because the transaction that went out was sped up or replaced.

---

### Operator commands (`admin`)

For a gateway **operator**: the commands that read and repair across every account.
They need a session whose account holds the operator grant (`rail0 auth login` with an
operator's key); any other session is answered `403` `forbidden`.

**Not available in [agent mode](#agent-mode---agent).** Every `rail0 admin` command
answers `unavailable_in_agent_mode` there, before anything is sent: an operator's
action is a person's, at a terminal.

| Command | What it does | Writes |
|---|---|---|
| `admin doctor` | Everything an operation needs, checked in one go, with a remedy for each problem | no |
| `admin health` | One verdict, then a named check per thing that can be wrong | no |
| `admin health --rpc` | Every active chain's RPC endpoints, probed from the gateway | no |
| `admin transactions` | Transactions across every account, or only the stuck ones | no |
| `admin sync-errors` | Why an indexer callback could not be applied | no |
| `admin sync-errors clear` | Delete the sync errors the filters select | **yes** |
| `admin trace <payment>` | Everything about one payment, whoever it belongs to | no |
| `admin accounts` | Every account: search, the whole record (`get`), what it has in motion (`exposure`) | no |
| `admin accounts deactivate\|activate` | Switch an account off or back on | **yes** |
| `admin wallets --account …` | An account's wallets, and what still names an address (`usage`) | no |
| `admin wallets deactivate\|activate` | Switch any wallet off or back on | **yes** |
| `admin onboardings` | Invites and sign-ups, with how their last email went | no |
| `admin onboardings invite\|correct\|resend\|cancel` | Invite a merchant and follow the request to its claim | **yes** |
| `admin webhooks` | Every account's webhook subscriptions, with circuit and last attempt | no |
| `admin webhooks reset-circuit <webhook>` | Close a subscription's circuit breaker, on any account | **yes** |
| `admin deliveries` | Webhook deliveries across accounts, by payment or subscription | no |
| `admin audit` | The operator audit log: every operator write | no |
| `admin disputes` | Every dispute across accounts, open and closed | no |
| `admin operators` | Who holds the operator role | no |
| `admin operators grant\|revoke <account>` | Give or remove the operator role | **yes** |
| `admin payouts` | Every account's payouts and payout destinations (`get`, `events`, `destinations`) | no |
| `admin config [group]` | The configuration the gateway is running with | no |
| `admin catalog` | What a reload of the chain catalogue would change; `chains`, `tokens`, `contracts` | no |
| `admin catalog reload` | Rebuild the catalogue snapshot from the database | **yes** |
| `admin write-mode [on\|off]` | See, open or close the hour in which the operator may write | — |

#### Write mode

An operator session **reads**. A write is refused `403` `write_mode_required` until
write mode is on: a second token for the same session, valid one hour by default and
never longer than the session. Switching it on asks for no signature, and both switches
are recorded in the gateway's operator audit log.

```sh
rail0 admin write-mode        # is it on, and until when
rail0 admin write-mode on     # → {"active": true, "expires_at": "…", "expires_in": "1h 0m"}
rail0 admin write-mode off    # revoke it now
```

- **It is a state of the session, not of one command.** While it is on, every command
  this CLI runs against that gateway carries the write-mode token, so the operator's
  writes outside `rail0 admin` work too: `account update --account …`,
  `payments redrive`, a wallet switched off or back on.
- **It ends** when the hour is up, with `write-mode off`, with `auth logout` and with a
  new `auth login` (each revokes the token on the gateway, not only here).
- **The token** is stored beside the session's (same directory, `0600`) and is never
  printed. Agent mode never carries it: with write mode on in a terminal, an agent on
  the same machine still gets `write_mode_required` for an operator's write.

#### `admin doctor`

```sh
rail0 admin doctor                                 # with the session's wallet
rail0 admin doctor --details                       # with the figures behind every check
rail0 admin doctor -p @merchant-key --chain arc    # with this key's wallet
```

One command for "why does it not work": configuration, gateway, session, the gateway's own diagnostics, its view of the chains, the signing key (with `-p`), the chain's public RPC endpoints from this machine, the wallet's registration, and its gas balance. Each problem comes with what to do about it. A check that cannot be made because an earlier one failed is marked as skipped.

A check that is not `ok` shows the figures behind it (how many sync callbacks were not applied and since when, which endpoint fails) and the command that lists them. `--details` shows the figures of every check: each of the gateway's diagnostics, latency and last block of the endpoints, the tokens the wallet accepts, the exact balance. It makes no extra request. Endpoints are named by host only, since a URL can carry an API key.

It only reads: nothing is signed, sent or changed, and the key is used only to work out its address. A session that is not an operator's is refused, like in every `admin` command; with no usable session it still runs the checks that need none. `--json` gives `{"status":…,"checks":[{"name","status","message","remedy"}]}`; with `--details` each check also has `"details":[{"name","status","message"}]`. **Exit code:** `1` when a check failed, `0` otherwise, warnings included.

#### `admin health`

```sh
rail0 admin health            # the operator diagnostics
rail0 admin health --rpc      # can the gateway reach the chains
rail0 admin health --pretty
```

The diagnostics are a verdict (`ok`, `degraded`, `error`) and a check per standing
failure condition: the worker fleet, the indexer's intake, broadcasts that are not
landing, open webhook circuits, sync callbacks that could not be applied, balance
divergences. Each check carries its figures and a `describes` sentence saying what they
mean. `--rpc` reports, per chain, each endpoint's status, head block and latency as
seen from the gateway's own process.

**The exit code follows the verdict:** `0` when it is `ok`, `1` otherwise, after the
report is printed, with the failing checks named on stderr. So it works as a check:

```sh
rail0 admin health --json > /tmp/health.json || notify "gateway: $(jq -r .status /tmp/health.json)"
```

#### `admin transactions`

```sh
rail0 admin transactions --stuck any                  # what needs attention
rail0 admin transactions --hash 0xed7c607d…           # the one an explorer link names
rail0 admin transactions --account 019e748b-… --status failed --chain arc
rail0 admin transactions --operation refund --sort -created_at --pretty
```

| Flag | Meaning |
|---|---|
| `--stuck` | `unbroadcast` (signed, never sent), `unconfirmed` (sent, never confirmed) or `any` |
| `--status` | One or more of `pending`, `submitting`, `submitted`, `confirmed`, `failed` |
| `--operation` | `authorize`, `capture`, `charge`, `void`, `release`, `refund`, … |
| `--chain` | A slug or a chain id |
| `--account` | Payments whose payee is one of this account's wallets |
| `--hash` | The transaction with this hash |
| `--sort`, `--page`, `--per-page` | As on every list |

Each row carries the payment it belongs to (`payment`: ids, chain, parties, amount) and
`error_reason` when it failed. A stuck broadcast is re-sent with
`rail0 payments redrive <payment> <transaction>`, in write mode.

#### `admin sync-errors`

The gateway's ledger of indexer callbacks it could not apply: on-chain events the
gateway's mirror never recorded. It is never pruned by itself.

```sh
rail0 admin sync-errors
rail0 admin sync-errors --reason payment_mismatch --pretty
rail0 admin sync-errors --payment 0xrail0Id…
rail0 admin sync-errors clear --reason not_found      # asks first, with the count
rail0 admin sync-errors clear --payment 0xrail0Id… --yes
```

`--reason` is one of `not_found`, `external_operation`, `chain_mismatch`,
`payment_mismatch`, `operation_mismatch`, `unapplicable`, `balance_divergence`,
`impossible_balances`; `--outcome` is `confirmed` or `failed`; `--tx-hash` and
`--payment` (a UUID or a `rail0_id`) narrow to one transaction or payment.

`clear` deletes exactly the rows the same filters list. It counts them first and asks
(`--yes` skips the question), cannot be undone, needs [write mode](#write-mode) and is
audited with its filters and the number of rows removed. **At least one filter is
required.** `--all` empties the whole ledger instead, and that includes the
`balance_divergence` rows whose count `admin health` reports: to drop a backlog and
keep those, filter by `--reason`.

#### `admin trace`

"What happened to this payment", in one command, whoever the payment belongs to.

```sh
rail0 admin trace 0xrail0Id…
rail0 admin trace 019e748b-… --timeline --pretty
```

The result has a section per kind: `payment` (with its transactions), `sync_errors`,
`deliveries` (webhook deliveries across every subscription, each with the subscription
and its account, without the request body), `disputes`, `actions` (what operators did
to it) and `totals`, which says how many of each exist.

`--timeline` prints the same facts as one chronological list instead:

```
  AT                   KIND         EVENT              STATUS     AMOUNT  CODE  DETAIL
  ───────────────────  ───────────  ─────────────────  ─────────  ──────  ────  ───────────
  2026-10-22 14:28:15  payment      created                          2.5
  2026-10-22 14:30:21  transaction  authorize          confirmed                0x563d…9b02
  2026-10-22 14:37:06  transaction  capture            confirmed       1        0xf8e0…b029
  2026-10-22 14:37:10  delivery     payments.captured  failed               500  Shop
  2026-10-23 09:00:00  dispute      opened             open                     not_received
```

#### `admin accounts`

```sh
rail0 admin accounts                              # every account, by name
rail0 admin accounts --search acme --pretty
rail0 admin accounts --search 0x2D2B…             # whose wallet is this
rail0 admin accounts --status deactivated
rail0 admin accounts --operator true              # who holds the operator grant
rail0 admin accounts get 019e748b-…               # the whole record: active, status, admin
rail0 admin accounts exposure 019e748b-…          # what it still has in motion
```

`--search` takes whatever is at hand: a part of the name or of the email, a wallet
address or its beginning, or the account's id.

`exposure` is what a deactivation would leave half-way, counted on the payments the
account is the payee of: `in_flight` (created or signed, not yet on chain), `in_escrow`
(buyer funds the contract holds, not yet captured), `disputed` (open disputes), the money
of those per chain and token (`by_token`), and the `payouts` still moving. None of it is
lost by a deactivation: escrow always returns to the buyer by void or release, and the
wallet is the merchant's.

```sh
rail0 admin accounts deactivate 019e748b-…        # reads the exposure, shows it, asks
rail0 admin accounts deactivate 019e748b-… --yes --acknowledge-exposure
rail0 admin accounts activate 019e748b-…
```

A deactivated account can start no new payment and write no payout; its sessions keep
reading, and it can still capture, refund and release what it has. Both need
[write mode](#write-mode) and are audited.

- **An account with something in motion needs an acknowledgement.** At a terminal the
  question shows the figures, and answering yes is the acknowledgement. Where no
  question is asked (`--yes`, a script) the command stops with
  `exposure_not_acknowledged` unless `--acknowledge-exposure` is passed too: `--yes`
  alone never switches off an account that has something in motion.
- The gateway refuses your own account (`422` `self_deactivate`: another operator has
  to) and the account holding the last active operator grant (`422` `last_admin`).
- An account already deactivated is reported as such and nothing is written.

#### `admin wallets`

`rail0 wallets` is the merchant's: its own account, and writes only on the wallet it
signed in with. These are the same reads and the same switch on **any** account, named
with `--account`.

```sh
rail0 admin wallets --account 019e748b-…                       # with deactivated_by on the ones that are off
rail0 admin wallets usage 0x2D2B… --account 019e748b-…         # payments as payee and payer, transactions sent
rail0 admin wallets deactivate 0x2D2B… --account 019e748b-…    # shows the usage, asks
rail0 admin wallets activate 0x2D2B… --account 019e748b-…
```

A wallet is its id, its `0x` address or an `@alias`. `--account` is always required and
never defaults to the operator's own account.

**An operator's switch-off is the definitive revocation**, for a leaked or lost key: the
wallet's own session cannot switch it back on (`403` `wallet_deactivated_by_operator`),
where it could after switching itself off. Only `admin wallets activate` lifts it. The
wallet stops being offered to buyers and its webhooks stop; its payments still settle.
The account's only active wallet is refused (`422` `last_active_wallet`). Both switches
need [write mode](#write-mode) and are audited.

#### `admin onboardings`

How a merchant's account comes to exist: the operator invites (or the merchant signs
up), the gateway emails a link, and the merchant **claims** the request by signing with
the wallet it names. Only then is there an account, with the request's id.

```sh
rail0 admin onboardings                           # open and expired: still waiting for something
rail0 admin onboardings --send-failed true        # whose email did not go out
rail0 admin onboardings --status completed --origin signup --pretty
```

| Flag | Meaning |
|---|---|
| `--status` | One or more of `open`, `expired`, `completed` (default: `open,expired`) |
| `--origin` | `operator` (an invite) or `signup` (self-service) |
| `--send-failed` | `true`: the last email failed (`last_send_error` says why); `false`: the others |
| `--sort`, `--page`, `--per-page` | As on every list |

Each row carries its `conflicts`: the name, email or address an account already holds,
or that another request not yet completed also names.

```sh
rail0 admin onboardings invite --name "Acme Store" --email ops@acme.example --address 0x2D2B…
rail0 admin onboardings correct 019f0c11-… --email right@acme.example
rail0 admin onboardings resend 019f0c11-…         # the invite again, or a reminder for a sign-up
rail0 admin onboardings cancel 019f0c11-…         # asks first
```

- **The address is the merchant's own wallet**, given by the merchant: the claim must be
  signed by it. An operator never makes a wallet for a merchant.
- **No answer carries the link.** It exists only in the email; the answer says which mail
  was queued and to whom, and the list shows later whether it went out. Every new link
  makes the previous one stop working.
- `invite` repeated for an open request with the same email and address sends a new link
  for that request. `correct` renews an expired request and sends nothing to the address
  it replaced. `resend` is also how a failed send is retried.
- A name, email or address an account already holds is refused (`409`
  `account_name_taken`, `account_email_taken`, `account_wallet_taken`), and an email the
  environment may not write to (`422` `email_domain_not_allowed`).
- A completed request is history (`422` `onboarding_completed`): correct its account with
  `account update --account`, stop it with `admin accounts deactivate`.
- All four writes need [write mode](#write-mode) and are audited.

#### `admin webhooks` and `admin deliveries`

`rail0 webhooks` is the merchant's: its own subscriptions, one at a time. These are every
account's, for the question an operator is asked: "my webhook stopped arriving".

```sh
rail0 admin webhooks --circuit open               # subscriptions that are receiving nothing
rail0 admin webhooks --account 019e748b-… --pretty
rail0 admin webhooks --topic payments.captured --sort -circuit_failure_count
```

Each row carries the account that owns the subscription, whether it is active, its circuit
state and failure count, and when and how its newest delivery attempt went
(`last_attempt_at`, `last_attempt_status`). The open circuits come first. **No signing key
is shown**: the gateway returns a shared secret once, to the subscription's owner.

```sh
rail0 admin deliveries --status failed --since 2026-11-26T00:00:00Z   # everything not landing
rail0 admin deliveries --payment 0xrail0Id…                           # what was this merchant told
rail0 admin deliveries --webhook 01a0f3c2-… --status failed --response-code 500
```

| Flag | Meaning |
|---|---|
| `--payment` | A payment's UUID or its `rail0_id` |
| `--webhook` | One subscription |
| `--status` | `delivered` or `failed` |
| `--topic` | An event topic, e.g. `payments.captured` |
| `--response-code` | The receiver's exact HTTP status: tells its crashes (`500`) from its refusals (`401`, `429`) |
| `--since`, `--until` | ISO-8601 times; the gateway keeps 15 days of attempts |
| `--payload` | Include each delivery's event body (left out by default: several kilobytes a row) |
| `--sort`, `--page`, `--per-page` | As on every list |

Each delivery carries the subscription it went to and that subscription's account.

```sh
rail0 admin webhooks reset-circuit 01a0f3c2-…
```

A circuit opens after 10 consecutive failed events and never closes by itself. The reset
closes it and re-enables the subscription, whoever it belongs to: the same write as the
merchant's `webhooks reset-circuit`. It re-arms delivery to an endpoint the operator does
not control, so read `admin deliveries --webhook … --status failed` first: a receiver that
still fails only spends another 10 events reopening it. Events that fired while the
circuit was open were not delivered, and the reset does not send them. It needs
[write mode](#write-mode) and is audited with the callback URL.

#### `admin audit`

Every write an operator made: who, on whose account, on what, and the detail the gateway
recorded with it. Read-only.

```sh
rail0 admin audit                                  # the latest operator writes
rail0 admin audit --target 019e748b-…              # everything done to one account
rail0 admin audit --actor 019f8a3d-… --from 2026-11-26T00:00:00Z
rail0 admin audit --action account.deactivate --pretty
```

| Flag | Meaning |
|---|---|
| `--action` | One kind of action: `account.update\|activate\|deactivate`, `onboarding.create\|update\|send\|delete`, `wallet.update\|deactivate\|reactivate`, `administrator.grant\|revoke`, `webhook.reset_circuit`, `transaction.redrive`, `catalog.reload`, `sync_errors.clear`, `write_mode.enable\|disable` |
| `--actor` | The operator's account id |
| `--target` | The account the action landed on |
| `--resource-type` | `account`, `wallet`, `onboarding`, `webhook`, … |
| `--payment` | The payment a redrive names: its **UUID** (not its `rail0_id`) |
| `--from`, `--to` | ISO-8601 times |
| `--sort`, `--page`, `--per-page` | As on every list |

`detail` is what makes a row useful: the fields an operator changed and the values they
replaced, the exposure acknowledged when an account was switched off, the filters and the
count of a sync-error clear. A merchant's own writes are not operator actions and are not
in this log. The action names are completed by the shell and checked by the gateway, so a
gateway newer than the CLI can still be filtered by an action added since.
`rail0 admin trace <payment>` shows one payment's operator actions from either of its ids.

#### `admin disputes`

`rail0 disputes` lists the disputes on one wallet's payments. This is every account's, for
the platform-wide question: what is being contested, since when, where, and why.

```sh
rail0 admin disputes --status open
rail0 admin disputes --status open --chain arc --pretty
rail0 admin disputes --reason not_received --from 2026-11-01T00:00:00Z
rail0 admin disputes --payment 0xrail0Id…
```

| Flag | Meaning |
|---|---|
| `--status` | `open` or `closed` |
| `--payment` | A payment's UUID or its `rail0_id` |
| `--chain` | A slug or a chain id |
| `--reason` | A code a payer can open a dispute with (`rail0 disputes reasons`) |
| `--from`, `--to` | ISO-8601 times, on when the dispute was opened |
| `--sort` | `opened_at` or `closed_at` (newest first by default) |
| `--page`, `--per-page` | As on every list |

Each row carries the payment it is about (`payment`: ids, chain, payer, payee, amount) and
both reasons with their code and description. Read-only: a dispute is opened and closed by
the payer, on chain, and a full refund closes it.

#### `admin operators`

The operator role is what opens every command of this group. It is a grant beside the
account: who vouched for it, why, and optionally until when.

```sh
rail0 admin operators                             # every grant, expired ones included
rail0 admin operators grant 019e748b-… --note "on call this week" --expires 7d
rail0 admin operators grant 019e748b-… --note "platform team"
rail0 admin operators revoke 019e748b-…
```

- **`grant`** gives the role to an account: from its next request it reads every account,
  payment and webhook, and with write mode it writes to them, this role included. `--note`
  says why and is kept with the grant and in the audit log. `--expires` time-boxes it: a
  duration from now (`7d`, `12h`) or an ISO-8601 time; past it the grant opens nothing and
  stays listed as history. Without `--expires` it lasts until revoked.
- **`revoke`** removes it, by the **account's** id. The gateway refuses your own grant
  (`422` `self_revoke`: stepping down is another operator's act) and the last active
  operator (`422` `last_admin`).
- Both read the account and **ask first, naming it** (`--yes` skips the question), need
  [write mode](#write-mode), and are audited (`rail0 admin audit --action
  administrator.grant`). Your own account is recorded as the one who granted.
- An account that already holds a grant, expired or not, is refused (`409`): revoke it
  first to change its note or expiry.
- Like the rest of the group, neither runs in agent mode: the role is given and taken by a
  person at a terminal.

#### `admin payouts`

Every account's payouts and payout destinations. **Read-only**: the gateway is
non-custodial and every payout write is the destination wallet's own (`rail0 payouts`), so
an operator can look, not act.

```sh
rail0 admin payouts --status failed --pretty
rail0 admin payouts --account 019e748b-… --created-from 2026-11-01T00:00:00Z
rail0 admin payouts get 01a3f0c2-…                  # the whole record but its signed payload
rail0 admin payouts events 01a3f0c2-…               # its audit trail
rail0 admin payouts destinations --status unverified
rail0 admin payouts destinations get 01a3e9b1-…
rail0 admin payouts destinations events 01a3e9b1-…
```

The list takes `--account`, `--wallet`, `--destination`, `--chain`, `--status` (several),
`--purpose` (`payout` or `proof`), `--created-from` / `--created-to`; the destinations
`--account`, `--wallet`, `--chain`, `--status` (`unverified`, `verified`, `disabled`).
A failed payout carries `error_code` and `error_reason`; a destination says who
registered it (`created_by`) and who confirmed it (`verified_by`).

With the payouts feature off on the gateway these routes do not exist: every command
answers `404`, and the hint says so. `rail0 admin config payouts` tells whether it is on.

#### `admin config`

The configuration the gateway process is **running with**: every window, threshold, limit
and feature flag, one setting a row. It answers "which configuration is this environment
on" without opening the platform's secrets page.

```sh
rail0 admin config --pretty
rail0 admin config payouts               # one group: is the payouts feature on here
rail0 admin config --overridden          # what this environment changed from the defaults
```

| Field | Meaning |
|---|---|
| `group` | `build`, `payments`, `recovery`, `retention`, `webhooks`, `payouts`, `settlement`, `rate_limit`, `siwe`, `session`, `fees`, `rpc`, `onboarding`, `email` |
| `setting` | Its name within the group |
| `value` | What the gateway is using now |
| `env` | The environment variable that sets it; empty for a constant of the code |
| `source` | Where the value comes from, in the gateway's word: `constant` (the code, nothing sets it), `default` (the code's value, its variable unset), `override` (its variable is set). `null` from a gateway that does not say |
| `overridden` | Whether that variable is set in this process: a default and an override that coincide read differently |
| `description` | What it controls and its unit, in the gateway's own words |

Read-only by nature: the values come from the environment when the process starts, and a
deploy is the only way to change one. No secret is among them.

#### `admin catalog`

The gateway reads its chain configuration once, at start, into memory. After a change in
the database (a chain activated, a token retired, an RPC endpoint corrected) the running
process serves what it read until it is restarted or reloaded.

```sh
rail0 admin catalog                      # is the snapshot stale, and what would change
rail0 admin catalog reload               # apply it: reads the diff, asks, reloads
rail0 admin catalog chains --pretty      # every chain, the ones not in service included
rail0 admin catalog tokens --pretty      # every token, with its EIP-712 domain
rail0 admin catalog contracts --pretty   # every deployment that is not archived
```

- **The diff** says `stale` and `pending`, and lists per kind the rows `added`, `removed`
  and `changed`, a changed row with its fields as `from` → `to`.
- **`reload`** makes what the database holds what the process serves: a chain switched on
  starts taking payments. It needs [write mode](#write-mode), asks first saying how many
  changes are pending (`--yes` skips the question) and is audited with what it applied.
- **One process.** Both the diff and the reload are about the process that answered the
  request. Where several serve (web machines, a worker) each has its own snapshot: a
  restart is what reaches them all.
- **`chains`, `tokens`, `contracts`** are whole rows, with what `rail0 chains` and
  `rail0 tokens` leave out: what is configured and not in service. A token or a contract
  names its chain by the catalogue's own reference; the command adds `chain_id` and
  `chain_slug`.
- A keyed RPC endpoint is shown as its template, with a `{RAIL0_RPC_KEY_<NAME>}`
  placeholder: the key is in the gateway's environment, never in the answer.

---

### Help, as text or as data (`help`)

```sh
rail0 help                           # what the CLI does and its commands
rail0 help payments                  # one group
rail0 help payments capture          # one command (the same as: rail0 payments capture --help)
```

`help` has two readers. A person gets the text above. A program — an AI agent above all —
gets the same facts as data, so that a command and its flags need not be read out of
prose: with `--agent` inside the envelope, with `--json` as plain JSON.

```sh
rail0 --agent help                   # the index: every command, its arguments and flag names
rail0 --agent help payments          # the index of one group
rail0 --agent help payments capture  # one command in full: each flag's type, default, meaning
rail0 help payments create --json | jq -r '.flags[].name'
```

The index of the whole CLI also lists the global flags, the environment variables, the
exit codes and the CLI's own error codes. One command in full says, besides its flags,
whether it signs (`signs`), needs `--yes` (`needs_yes`), can wait for the chain
(`can_wait`) or is refused in agent mode. The text rides along as `help`. All of it is
read from the command tree, so it cannot name a flag that does not exist, and it is
local: no gateway call, no session. `rail0 help <not a command>` is a usage error.

## Full flow examples

Worked versions of the three shapes, using the address book and keychain names
from [Your first payment](#your-first-payment) — `@buyer`/`@merchant` are
addresses, `@buyer-key`/`@merchant-key` are keys. Substitute raw `0x…` values
anywhere if you have not saved them.

All three use `--wait`, so each command returns only once the chain has confirmed
it and exits non-zero if it did not. That is what makes these safe to paste into a
script: without it a command succeeds the moment the transaction is *broadcast*,
and the next line runs against a payment that has not moved yet.

### Authorize-and-capture

The escrow flow: funds are held, then released to the merchant — possibly in
parts, possibly never.

```sh
export RAIL0_BASE_URL=https://api.rail0.xyz

# The MERCHANT logs in, so the stored session (used by 'payments get') is theirs.
# The signing commands below sign in as their own -p key either way.
rail0 auth login -p @merchant-key

# 1. Buyer creates the payment and signs the EIP-3009 authorization locally
RAIL0_ID=$(rail0 payments create \
  -F @buyer -T @merchant -t USDC -a 1.00 -c arc \
  -p @buyer-key -q)

# 2. Merchant authorizes — funds move into escrow
rail0 payments authorize "$RAIL0_ID" -p @merchant-key --wait

# 3. Merchant captures — funds move to the merchant
rail0 payments capture "$RAIL0_ID" -a 1.00 -p @merchant-key --wait

rail0 payments get "$RAIL0_ID" --pretty
```

To capture in parts, call `capture` more than once with smaller amounts; the rest
stays available until `authorizationExpiry`. `--wait` matters more here than
anywhere else — `capturableAmount` is the last *confirmed* balance, so without it
you would pick the second amount from a stale number.

---

### Charge (one-shot)

No escrow: funds go straight from buyer to merchant. Note the `-C` at create —
the mode is fixed when the payment is created, not when it is submitted.

```sh
RAIL0_ID=$(rail0 payments create \
  -F @buyer -T @merchant -t USDC -a 1.00 -c arc -C \
  -p @buyer-key -q)

rail0 payments charge "$RAIL0_ID" -p @merchant-key --wait
```

---

### Refund

Sends captured funds back to the buyer. The **merchant** signs, because the money
is now in the merchant's wallet — this is the mirror of the buyer's signature at
create, and needs no allowance either.

```sh
rail0 payments refund "$RAIL0_ID" -a 1.00 -p @merchant-key --wait
```

Before anything is captured there is nothing to refund — use `void` to drop the
hold instead, or `release` once the authorization window has closed.

---

## Output modes

Every command prints the gateway response with all fields the gateway returns.

**Terminal (default, also `--pretty`):** the view for reading: a table for a list, a short summary for one payment or transaction, key-value rows for any other record. Colour marks statuses, addresses and hashes.

**Plain JSON (`--json`, or any pipe or redirect):** strict, valid indented JSON with every field and no ANSI colour, suitable for `jq` and shell pipelines. Nothing changes for a script: the readable view is drawn on a terminal only.

**Colorized JSON (`rail0 config set output color`, or `RAIL0_OUTPUT=color`):** every field on a terminal, as indented, coloured, JSON-*like* output (object keys are printed unquoted). It was the terminal default up to 1.13; piped, it is plain JSON.

In the readable view:

- **A list shows the columns worth scanning, not every field.** Payments: id, status, amount (in token units), token (by symbol), payer and payee (shortened, `0x2D2B…57D5`), created, chain, description. Transactions, a payment's history, disputes, wallets, webhooks, delivery attempts and chains have their own; any other list gets one column per field, minus the fields holding nested objects. Timestamps are UTC, to the minute.

  ```
    ID                                    STATUS              AMOUNT  TOKEN  PAYER        PAYEE        CREATED
    ────────────────────────────────────  ──────────────────  ──────  ─────  ───────────  ───────────  ────────────────
    01a16403-398f-7f15-a8e5-8a9b78900e1a  partially_captured     2.5  USDC   0xe3DD…94c4  0x2D2B…57D5  2026-10-22 14:28
    01a16316-39ee-749b-ae23-7e7ad0460946  signed                   1  USDC   0xe3DD…94c4  0x2D2B…57D5  2026-10-22 10:09

    not shown: chain, description — --json has every field
    page 1 of 35, 70 in all — next: --page 2
  ```

- **The table fits the terminal.** Free text (a description, a URL) is cut first, ending in `…`; if that is not enough, columns are dropped from the right, least important first, and a line under the table names them. A wider terminal shows more.
- **Nothing is lost.** The columns exist in this view only: `--json`, `--quiet`, a pipe and agent mode print every field of every row, as before. The full value of a shortened address or hash is in the record's own view (`payments get <id>`) and in `--json`. The token and chain columns read the gateway's catalogues, at most one request each per command, and only when the table is drawn.
- **One payment** (`payments get`, and the result of `create`, `sign` and every `--wait`) is a summary: status, amounts with the token's symbol, what can still be captured and refunded, the deadlines as dates, the last operation with its page on the block explorer.

  ```
    payment         0x5869991a…            (printed whole)
    status          captured
    amount          1 USDC
    capturable      0 USDC
    refundable      1 USDC
    chain           Arc Testnet (5042002)
    capture until   2027-01-04 10:00 UTC (6 days)
    last operation  capture, confirmed
    explorer        https://testnet.arcscan.app/tx/0x…
  ```

- **Any other record** is a row per field, the values aligned on the longest name.

```sh
# Extract the rail0_id of a freshly created payment
RAIL0_ID=$(rail0 payments create -F @buyer -T @merchant -t USDC -a 10.50 -c arc -p @buyer-key --json | jq -r .rail0_id)

# Check payment status in a script
STATUS=$(rail0 payments get <rail0Id> --json | jq -r .status)
```

### Agent mode (`--agent`)

For a program driving the CLI — an AI agent above all. Turn it on with `--agent` on each
call, or once with `RAIL0_AGENT=1` in the agent's environment.

- **stdout: exactly one line of JSON per command.** On success
  `{"ok":true,"data":…}`, where `data` is what `--json` prints (`null` for a command
  with no body). On failure:

  ```json
  {"ok":false,
   "error":{"code":"not_capturable","message":"request rejected (HTTP 422): …",
            "exit_code":7,"http_status":422,"hint":"the payment must be 'authorized' …",
            "retryable":false,"in_flight":false},
   "next_steps":["…"]}
  ```

  `code` is the gateway's machine code when the gateway answered, else one of the CLI's:
  `usage_error`, `missing_private_key`, `invalid_chain`, `flag_conflict`,
  `confirmation_required`, `minimum_required`, `minimum_conflict`, `label_required`,
  `unavailable_in_agent_mode`, `interactive_only`, `not_logged_in`, `session_expired`,
  `account_required`, `write_mode_required`, `operator_session`, `exposure_not_acknowledged`, `aborted`, `wait_timeout`, `outcome_unknown`, `network_error`,
  `cli_error` (`rail0 --agent help` prints this list, with the exit codes).
  A mistake in the call (a flag or an argument that is wrong, missing or in conflict,
  a key that is not a key) is `usage_error`, exit `2`: fix the call. No usable stored
  session is `not_logged_in` or `session_expired`, exit `3`, with the sign-in as
  `next_steps`. `cli_error`, exit `1`, is what is left: a failure that is not the
  caller's to fix by changing the command.
  `retryable` is true only when the identical command is safe to run again: a 429 (see
  `retry_after_s`), a gateway code saying nothing was submitted, or a `network_error` in
  which the gateway was never reached (the host did not resolve, the connection was
  refused). A `network_error` that is a timeout stays `false`: the request may have
  arrived, so repeat a fund-moving command only with its `--idempotency-key`. `in_flight`
  true means an on-chain operation may still be running: run `next_steps`, do not repeat it.
  `outcome_unknown` (exit `11`) is a signed operation whose answer was lost; for a payment
  operation `idempotency_key` is the key a re-run must carry, as in the second `next_steps`.
  `reason` carries the gateway's sub-cause when there is one. A failure that comes with a
  report (`health` with the database down) carries it as `data` beside `error`.
- **stderr: JSON Lines events only**, e.g. `{"event":"signed_in","address":"0x…","stored":true,"message":"Signed in as 0x…"}`,
  `{"event":"progress","message":"waiting… 30s elapsed of 10m0s"}`,
  `{"event":"transaction_hash","operation":"capture","transaction_hash":"0x…","explorer_url":"https://…"}`,
  `{"event":"chain_check","transaction_hash":"0x…","on_chain":"succeeded","block":123}` (`not_included`, `succeeded` or `reverted`),
  `{"event":"dispute_reason","kind":"open","reason":null}`. `--debug` traces are JSON too.
- **Lists say where they stand.** A list command adds `"page"` beside `"data"`:
  `{"ok":true,"data":[…],"page":{"page":1,"per_page":25,"total":70,"total_pages":3,"has_more":true,"next_page":2}}`.
  `has_more` says rows exist beyond this page, and `next_page` is the `--page` value that
  fetches them (absent on the last page). `data` is the array it always was. With
  `payments list --all` the page is `{"total":70,"has_more":false}`. `--json` still prints
  the array alone; on a terminal a note under the list says when it goes on.
- **Help is data.** `--help`, `help <command>` and a group run bare answer in the
  envelope, never as bare text: `rail0 --agent help` is the index of every command with
  its arguments and flag names, plus the global flags, the environment variables, the
  exit codes and the CLI's own error codes; `rail0 --agent help payments` is the index
  of one group; `rail0 --agent help payments capture` is one command in full — each flag
  with its type, default and meaning, whether it is required, and whether the command
  signs (`signs`), asks for consent (`needs_yes`), can wait for the chain (`can_wait`)
  or is refused in agent mode. The text a person reads is there too, as `help`. See
  [help, as text or as data](#help-as-text-or-as-data-help).
- **Never a prompt, a spinner, colour or an update offer.** A value a terminal would
  ask for is a usage error naming the flag. Commands that move funds or delete things
  still need `--yes`: agent mode is not consent.
- **Never a read from stdin.** A signing command run with no key answers
  `missing_private_key` at once (give it with `-p @name` or `RAIL0_PRIVATE_KEY`). Outside
  agent mode a key may be piped in; here that read would wait on a stdin the agent's
  harness leaves open and silent.
- **A wrong call is an envelope too.** An unknown command is a `usage_error` envelope
  with the suggestions in its message, wherever `--agent` sits on the line.
- **Not available:** `keys generate` and `keys add` (the private key would pass through
  the agent's context — create and save it in a terminal and give the agent only its
  `@name`), `token` and `auth login --token` (the session token is a credential too:
  the CLI sends it by itself, and `auth status` says who is signed in and until when),
  `init`, and every [`rail0 admin` command](#operator-commands-admin): an operator's
  action is a person's. The write-mode token is never carried in agent mode either, so
  an operator's write through any other command is refused `write_mode_required`.
- **Never with an operator's session.** With an operator's session the gateway widens
  the ordinary commands too (`payments list --scope all`, `payments get` on anyone's
  payment, `account get --account`, `wallets --account`), so agent mode refuses the
  session itself, with `operator_session` (exit `4`):
  - a session **stored** by a person who signed in as an operator is not carried: what
    needs no session still works (`health`, `chains`, `tokens`, `payment-methods`,
    `help`), anything else answers `operator_session`;
  - a session **opened on the spot**, by `auth login` or by a command signing in with
    its `-p` key, is revoked at once when the gateway says it is an operator's, and is
    never stored. A session a person stored before is left as it was.

  The way out is a key whose account is not an operator's (`rail0 auth login -p @key`),
  or a person at a terminal. `auth status` says `"operator": true` for such a session,
  and in agent mode `"usable_in_agent_mode": false`. The CLI knows what the gateway
  answered at sign-in: a session stored by a CLI older than this rule, one pasted with
  `auth login --token`, and a role granted after the sign-in read as not an operator's
  until the next sign-in, at most the 24 hours a session lasts.
- Cannot be combined with `--quiet` or `--pretty` (exit `2`); `--json` is implied.

```sh
export RAIL0_AGENT=1
rail0 payments get "$ID" | jq -e '.ok' >/dev/null || echo "failed"
rail0 payments capture "$ID" -a 10 -p @merchant-key --yes --wait   # exit 11 = still in flight
```

## Releasing

A release is an approved pull request: merging it is what builds and publishes the
binaries. Never push a `v*` tag by hand.

**Pull requests do not target `main` one by one: they go into a milestone.** The next
release has a GitHub milestone ("Next release") and a branch, `release/milestone`, cut from `main`. Change pull requests target `release/milestone` and carry the milestone; CI runs on
them, and the developer merges into the branch only what is meant to ship. One pull
request, `release/milestone` → `main`, carries the release, so a single approval covers the
whole milestone. Run `bin/release-prepare` on `release/milestone` (clean, pushed, containing
`origin/main` but for the merges of its earlier releases, its pull request into `main`
open): the pull requests merged into the
branch decide the version and fill the notes, together with anything merged on `main`
since the last tag. The release pull request is merged with a merge commit and
`release/milestone` is kept (never deleted: that would close the pull requests targeting
it). The release's merge commit lands on `main` only, and the milestone carries on
without it: `bin/release-prepare` accepts a `main` ahead of the milestone by the merges of
its own earlier releases, and refuses anything else `main` holds (merge `main` in first).

**The release pull request says what it releases.** Two things, both checked or written
by `bin/release-prepare`:

- **A summary, written by its author** at the top of the description: a few lines saying
  what the release brings, what is new and what does not change. The script writes its
  own block (notes, version, how the release happens) below it, between
  `<!-- release:start -->` markers, and keeps everything above on every re-run, so the
  summary is written once and updated when more is merged. It is the first thing shown in
  the pull request, in the message of its merge commit and in every preview. Without one
  (an empty description, only a comment, or a placeholder) a real run **refuses** before
  it commits or pushes anything; `--dry-run` warns and lists what the release contains,
  which is what to write the summary from.
- **A title written by the script**:
  `Release vX.Y.Z: <the first pull request that decided the version> and N more`. It is
  rewritten on every run, so it follows what is merged.

1. `bin/release-prepare`, on an up-to-date, clean `main`. It computes the version from the titles of the pull requests merged since the last tag
   (Conventional Commits): a breaking change — `!` after the type, as in `feat(api)!:`, or a
   `BREAKING CHANGE:` footer — makes it a major, any `feat` a minor, anything else a patch,
   and it refuses when nothing merged. `bin/release-prepare minor` (or `patch`, `major`,
   `X.Y.Z`) sets it by hand instead. The release PR says which pull requests decided it.
   It then bumps `VERSION`, writes the release notes from the pull
   requests merged since the last tag, and opens `chore(release): vX.Y.Z`. If `go.mod`
   requires an older rail0-go than the latest tag (or a pseudo-version) it says so and
   offers the bump. Whenever the rail0-go that `go.mod` requires differs from the last
   tag's — that bump, or a pull request that moved it without naming rail0-go in its title
   — the release notes get `- **deps:** rail0-go vX.Y.Z (was vA.B.C)` first under
   *Changed*. `--dry-run`
   prints all of it and writes nothing.

   **Or on a feature branch**, to release a change in the same review: run it on a clean
   branch that is pushed, contains `origin/main` and has an open pull request into `main`.
   The bump is committed and pushed on that branch (`chore(release): vX.Y.Z`), the pull
   request's own title counts toward the version, gets a line in the notes and gains a
   ` (release vX.Y.Z)` suffix, and the
   notes go into its description between `<!-- release:start -->` markers — the text above
   them is kept. Re-run it after new commits or a merge of `main`: it refreshes the version
   and the notes instead of bumping twice. One approval then covers the change and its
   release. The `New release version` check ([`.github/workflows/release-version.yml`](.github/workflows/release-version.yml))
   stays red on the pull request until it carries a version greater than the latest
   `vX.Y.Z` tag, so a release pull request cannot look ready without its version. A draft
   is not checked: open the pull request as a draft, run `bin/release-prepare`, then mark
   it ready, and the check runs once, on the version it then carries.
2. Review the pull request (edit the notes in its body if needed), approve and merge it.
   The approval must come from a reviewer **who neither opened the pull request nor wrote
   any of its changes** (its commits, co-authored commits, and the pull requests merged
   into the milestone), on its final commit: release.yml checks it before publishing anything and stops otherwise —
   an admin merge that bypassed the review, a direct push to `main` or a resume of an
   unapproved release publishes nothing.
3. `.github/workflows/release.yml` runs on that push to `main`: CI again on the release
   commit (with the rail0-go tag `go.mod` requires), the tag `vX.Y.Z` = `VERSION`,
   GoReleaser (binaries, archives, `checksums.txt`, notes from the pull request) into a
   draft release, published once complete, then a Slack message.

A merge that does not change `VERSION` releases nothing. If a run stops halfway, Actions →
release → Run workflow (on `main`) resumes it: the tag and GoReleaser's draft are reused.

One-time settings (repository admins):

- environment `release` (Settings → Environments), deployment limited to `main`;
- a tag ruleset on `v*`: block updates and deletions, restrict creation to GitHub Actions
  and admins;
- branch protection on `main`: required `ci` check, "Include administrators";
- the Slack channel: `release.yml` posts through the `PIPELINE_SLACK_CHANNEL_WEBHOOK_URL`
  secret, named in one place (the `announce` job).

## License

MIT — see [LICENSE](LICENSE).
