package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"

	"charm.land/huh/v2"
	rail0 "github.com/commercelayer/rail0-go"
	"github.com/ethereum/go-ethereum/common"
	"github.com/rail0/cli/internal/token"
	"github.com/rail0/cli/internal/ui"
	"github.com/spf13/cobra"
)

var authCmd = &cobra.Command{
	Use:   "auth",
	Short: "Authenticate with the RAIL0 gateway using SIWE",
	Long: `Sign in to the gateway with an Ethereum wallet, using SIWE (EIP-4361).

Signing in proves you hold a key — it does not require a gateway account. ANY
wallet can log in; an account is what unlocks the merchant surface (wallets,
analytics, webhooks, disputes).

Who actually needs this:

  buyers      no. 'payments create' signs in on its own with the payer key,
              so paying needs nothing but a key.
  merchants   yes. The action commands (authorize, capture, refund, …) and
              every account view read the session.

The session is a JWT cached per gateway under the OS cache dir, so changing the
gateway changes session with it rather than logging you out. The token is never
written to the config file. 'auth status' prints who you are and when it
expires; 'rail0 token' prints the token itself.`,
	Example: `  rail0 auth login -p @merchant-key
  rail0 auth status
  rail0 auth logout
  rail0 auth revoke --token-file ./leaked.jwt`,
}

// ── auth login ────────────────────────────────────────────────────────────────

var (
	loginPrivateKey string
	loginShowToken  bool
)

var authLoginCmd = &cobra.Command{
	Use:   "login",
	Short: "Sign in with your Ethereum wallet (SIWE)",
	Long: `Authenticates with the RAIL0 gateway using Sign-In with Ethereum (EIP-4361).

  1. Fetches a single-use nonce from the API
  2. Builds a SIWE message and signs it with your private key
  3. Verifies the signature and stores the JWT token

Any wallet can sign in — a gateway account is NOT required. Signing proves
control of the address, which is enough to read your own address-scoped
resources (e.g. 'payments list' shows every payment where you are payer or
payee). A gateway account only unlocks merchant-scoped features.

The token is saved under ~/.cache/rail0/tokens/, one file per gateway (its name
is a digest of the base URL), and used automatically by all commands that
require authentication (e.g. 'payments list') — that file is the only place the
session is read from. The exact path is printed on success and by 'rail0 auth
status'. On success the command prints the session (address, expiry) but NOT the
raw token — pass --token (-t) to also print the token itself, or run 'rail0
token' later. Neither is available in agent mode: the token is a credential and
would land in the agent's context.

The signing key is resolved like every other signing command: pass -p as a raw
0x-prefixed hex key, as @name for a key saved in the OS keychain ('rail0 keys
add'), or omit it to fall back to the RAIL0_PRIVATE_KEY environment variable.`,
	Example: `  rail0 auth login -p @merchant-key   # or -p 0xYourPrivateKey…
  rail0 auth login -p @payee -t  # also print the token + its expiry`,
	RunE: func(cmd *cobra.Command, args []string) error {
		// --token prints the session token, which agent mode keeps out of the agent's
		// context (see 'rail0 token'). Refused before anything is signed, so the call
		// is fixed rather than half done.
		if loginShowToken && agentMode() {
			return newUsageError("unavailable_in_agent_mode",
				"--token is not available in agent mode: it would print the session token into the agent's context — "+
					"sign in without it; 'rail0 auth status' says who is signed in and until when")
		}
		ctx := context.Background()
		client := newClient()

		// Resolve the key the same way the signing commands do, so `auth login`
		// accepts a raw 0x hex key, a keychain `@name` (rail0 keys add), or the
		// RAIL0_PRIVATE_KEY env var — one consistent key-source model everywhere.
		keyHex, err := signingKeyOrPrompt(loginPrivateKey)
		if err != nil {
			return err
		}
		privKey, err := rail0.HexToPrivateKey(keyHex)
		if err != nil {
			return usageWrap(err, "invalid private key: %v", err)
		}

		// Derive the SIWE domain from the SAME resolved base URL the client calls
		// (flag > env > config > default) — not the raw --base-url flag. Otherwise
		// a base URL set via `config set base-url` is ignored here and the SIWE
		// message is signed for the wrong domain, which the gateway rejects.
		host := siweHost(resolveBaseURL())

		authResp, err := client.Auth.Login(ctx, privKey, host)
		if err != nil {
			return err
		}
		if strings.TrimSpace(authResp.Token) == "" {
			return errNoSessionToken
		}
		// An operator's key in agent mode: the session is revoked and not stored, and
		// the session already stored, if any, is left as it was.
		if authResp.Admin && agentMode() {
			return refuseOperatorSignIn(ctx, client)
		}

		// A new session starts reading: a write-mode token left by the previous one is
		// revoked and removed, whoever that session belonged to.
		endWriteMode(resolveBaseURL())
		tokenPath, saveErr := token.SaveAndReport(resolveBaseURL(), authResp.Token)
		if saveErr != nil {
			// Reports the failure and how to recover, but NEVER the token itself —
			// see tokenSaveFailureNotice for why that matters. (#64)
			ui.Notice("warning", map[string]any{"what": "token_not_saved"}, tokenSaveFailureNotice(saveErr))
		} else {
			rememberSessionRole(resolveBaseURL(), authResp.Token, authResp.Admin)
			ui.Notice("token_saved", map[string]any{"path": tokenPath}, fmt.Sprintf("Token saved to %s", tokenPath))
		}

		// Print the session summary; include the raw token only with --token (which
		// agent mode refused above).
		summary := loginSummary(authResp, loginShowToken)
		return ui.RunAPI(func() (any, error) { return summary, nil })
	},
}

// errNoSessionToken is a sign-in answered without a token: not a session, and never a
// reason to touch the one already stored.
var errNoSessionToken = errors.New("sign-in failed: the gateway answered without a session token")

// tokenSaveFailureNotice is what `auth login` prints when the session could not be
// persisted. Extracted so the one property that matters here is testable: the raw
// JWT must NOT appear in it.
//
// It used to print `Set RAIL0_TOKEN=<jwt>`, which contradicted the command's own
// contract — the help text and loginSummary both withhold the token unless --token is
// passed — and put a live bearer credential into terminal scrollback, CI logs and any
// `2>` redirect. The trigger is mundane (a read-only filesystem, a sandboxed HOME), so
// it was not an exotic path. --token stays the single place the value is printed,
// because there the user asked for it. (#64)
func tokenSaveFailureNotice(saveErr error) string {
	return fmt.Sprintf(
		"warning: could not save token to disk: %v\n"+
			"The session is valid but was not persisted, so the next command will not be authenticated.\n"+
			"Fix the cache directory and sign in again — the token file is the only place a\n"+
			"session is read from, so there is no variable to fall back to.\n",
		saveErr,
	)
}

// siweHost derives the SIWE domain from a base URL: the bare host WITHOUT the
// scheme or port, so "https://api.rail0.xyz/" -> "api.rail0.xyz" and
// "http://localhost:9292" -> "localhost". The gateway's expected SIWE domain is
// host-only (Policy.siwe_domain defaults to "localhost" in dev, "api.rail0.xyz"
// in production), and rail0-admin signs host-only too — so keeping the port here
// would make the gateway reject the message with "SIWE domain mismatch".
func siweHost(baseURL string) string {
	if u, err := url.Parse(baseURL); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	// Fallback for a scheme-less base URL: drop scheme/trailing slash, then port.
	s := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(baseURL, "https://"), "http://"), "/")
	if h, _, found := strings.Cut(s, ":"); found {
		return h
	}
	return s
}

// ── auth status ───────────────────────────────────────────────────────────────

var authStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show the current authentication status",
	Long: `Report whether this gateway has a usable session, and where it is stored.

Sessions are per gateway, in a file named after a digest of the base URL, so
'token_path' is the only way to know which file backs the current session —
useful when several environments are in play, or to remove one by hand.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		t := token.Load(resolveBaseURL())
		if t == "" {
			return notLoggedIn("Not logged in. " + loginHint)
		}
		claims, err := parseJWTClaims(t)
		if err != nil {
			return notLoggedIn("Token invalid or expired. " + loginHint)
		}
		expiresAt, expiresIn := tokenExpiry(claims)
		return ui.RunAPI(func() (any, error) {
			status := map[string]any{
				"address":    checksumAddress(claims["sub"]),
				"account_id": claims["account_id"],
				"expires_at": expiresAt,
				"expires_in": expiresIn,
				"token_path": token.Path(resolveBaseURL()),
			}
			// Said only when it is one, as the gateway answered at sign-in: an agent
			// reads here why its commands are refused with operator_session.
			if token.IsOperator(resolveBaseURL()) {
				status["operator"] = true
				if agentMode() {
					status["usable_in_agent_mode"] = false
				}
			}
			return status, nil
		})
	},
}

// checksumAddress renders a session's address the way 'auth login' prints it: in the
// EIP-55 mixed case. The token carries it in lower case, so 'auth status' showed the
// same wallet spelled differently from the command that had just signed it in, and a
// caller comparing the two as text saw two addresses. A value that is not an address is
// returned as it is.
func checksumAddress(v any) any {
	s, ok := v.(string)
	if !ok || !common.IsHexAddress(s) {
		return v
	}
	return common.HexToAddress(s).Hex()
}

// ── auth logout ───────────────────────────────────────────────────────────────

var authLogoutCmd = &cobra.Command{
	Use:   "logout",
	Short: "End the session: revoke the token on the gateway and remove it locally",
	Long: `End the current session.

The token is revoked on the gateway — its jti goes into the denylist, so the JWT
stops being accepted BEFORE it expires — and then removed from this machine.

Removing the local copy alone is not a logout: the JWT stays valid for the rest
of its lifetime, so anyone holding another copy keeps the session. The local file
is removed even when the revocation cannot be performed (an unreachable gateway
is a normal reason to log out), and the outcome says which of the two happened.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		baseURL := resolveBaseURL()
		revoked := revokeCurrentSession()
		// Exit 0 even when the revocation failed, on purpose: the local credential IS
		// gone, which is what the command was asked to do. The warning (stderr) is
		// what the operator acts on; the result carries the same verdict for a
		// script.
		if revoked.Had && !revoked.Revoked {
			ui.Notice("warning", map[string]any{"what": "token_not_revoked", "why": revoked.Why},
				fmt.Sprintf("warning: the token was NOT revoked — %s", revoked.Why))
		}
		// A result rather than fmt.Println: plain text on stdout broke --json and -q
		// callers, and was the one command whose outcome a script could not read.
		return ui.RunAPI(func() (any, error) { return logoutResult(baseURL, revoked), nil })
	},
}

// sessionRevocation records what happened to the session `auth logout` ended, so
// the command can report it instead of exiting silently.
type sessionRevocation struct {
	// Had is false when there was no stored session — the common case, and the
	// reason the whole block must stay quiet rather than warn.
	Had bool
	// Revoked is true only when the gateway confirmed the denylist entry.
	Revoked bool
	// Why explains a Had-but-not-Revoked outcome (expired, unreachable, refused).
	Why string
}

// revokeCurrentSession ends the session on the CURRENT gateway and removes the
// local token, best-effort.
//
// Best-effort on purpose: logging out of a gateway that is DOWN is a normal thing
// to want, and refusing because it will not answer would be the wrong trade. So
// the local token is deleted either way — leaving a copy behind after asking to
// log out is worse than an unrevoked one — and the outcome is reported so the
// operator knows whether the old JWT is dead or merely abandoned.
func revokeCurrentSession() sessionRevocation {
	return revokeSession(resolveBaseURL())
}

// revokeSession is revokeCurrentSession for a named gateway — see newClientFor.
func revokeSession(baseURL string) sessionRevocation {
	stored := token.Load(baseURL)
	if stored == "" {
		return sessionRevocation{}
	}
	out := sessionRevocation{Had: true}

	// An already-expired token needs no revocation: parseJWTClaims rejects one,
	// so a nil error means the session is still live and worth killing.
	// Write mode ends with the session it belongs to: its token is revoked and removed
	// first, so it cannot outlive the sign-out on this machine. And the sign-out below
	// presents the SESSION token explicitly — a client built the usual way would carry
	// the write-mode token while it is on, and the gateway would revoke that one instead.
	endWriteMode(baseURL)

	if _, err := parseJWTClaims(stored); err != nil {
		out.Why = "the stored session had already expired"
	} else {
		res, err := clientWithToken(baseURL, stored).Auth.Logout(context.Background())
		switch {
		case err != nil:
			out.Why = fmt.Sprintf("could not reach %s to revoke it (%s)", baseURL, humanizeError(err))
		case !res.Revoked:
			// The gateway answered but could not record the revocation, so the
			// JWT is still accepted until exp. Reported, never smoothed over.
			out.Why = "the gateway could not record the revocation, so that token is valid until it expires"
		default:
			out.Revoked = true
		}
	}

	// Local copy goes regardless of the above.
	if err := token.Delete(baseURL); err != nil && out.Why == "" {
		out.Why = fmt.Sprintf("could not remove the local token: %v", err)
	}
	return out
}

// logoutResult renders what `auth logout` did: session "none" (nothing was stored),
// "revoked" (the gateway denylisted it), or "abandoned" (removed locally only, with
// the reason).
func logoutResult(baseURL string, revoked sessionRevocation) map[string]any {
	out := map[string]any{"base_url": baseURL}
	switch {
	case !revoked.Had:
		out["session"] = "none"
	case revoked.Revoked:
		out["session"] = "revoked"
	default:
		out["session"] = "abandoned"
		out["session_detail"] = revoked.Why
	}
	return out
}

// ── auth revoke-all ───────────────────────────────────────────────────────────

var revokeAllPrivateKey string

var authRevokeAllCmd = &cobra.Command{
	Use:   "revoke-all",
	Short: "End EVERY session of an address, on every machine (for a key you no longer trust)",
	Long: `Revoke every session the gateway has issued to an address — the ones on this
machine, on other machines, and any a thief is holding.

'auth logout' cannot do this: it revokes ONE token, the one stored here. This is
per ADDRESS. The gateway records a cutoff instant, and every session of the
address issued before it is refused from then on, including this machine's.

It is authorized by a fresh signature of the address's KEY, not by the session:
whoever reacts to a leaked key holds the wallet, not the stolen token. The signed
message says "Sign out of RAIL0 everywhere", so a login signature cannot be
replayed to trigger it. The key is resolved like every signing command (-p as
0x hex, @name for a keychain key, or RAIL0_PRIVATE_KEY).

Afterwards, sign in again with 'rail0 auth login'. If you suspect the key itself
leaked, this ends the sessions but does not make the key safe: move the funds
and stop using it.`,
	Example: `  rail0 auth revoke-all -p @merchant-key`,
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		keyHex, err := signingKeyOrPrompt(revokeAllPrivateKey)
		if err != nil {
			return err
		}
		address, err := addressFromKey(keyHex)
		if err != nil {
			return err
		}
		privKey, err := rail0.HexToPrivateKey(keyHex)
		if err != nil {
			return usageWrap(err, "invalid private key: %v", err)
		}
		if err := confirmDestructive(fmt.Sprintf(
			"Revoke EVERY session of %s, on every machine? You will need to sign in again.", address)); err != nil {
			return err
		}
		baseURL := resolveBaseURL()
		client := newClient()
		return ui.RunAPI(func() (any, error) {
			res, err := client.Auth.RevokeAll(context.Background(), privKey, siweHost(baseURL))
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"address":       address,
				"revoked_all":   res.RevokedAll,
				"cutoff_at":     res.CutoffAt,
				"local_session": dropRevokedLocalSession(baseURL, address),
			}, nil
		})
	},
}

// dropRevokedLocalSession deletes this machine's stored session when revoke-all
// just killed it — the cutoff covers every session of the address, this one
// included — so the next command signs in instead of collecting a 401. A session
// of a DIFFERENT address is still valid and is kept. Returns what happened, for
// the result: "removed", "kept" (another address) or "none".
func dropRevokedLocalSession(baseURL, address string) string {
	stored := token.Load(baseURL)
	if stored == "" {
		return "none"
	}
	if claims, err := parseJWTClaims(stored); err == nil {
		if sub, _ := claims["sub"].(string); !strings.EqualFold(sub, address) {
			return "kept"
		}
	}
	// This address's session, or one too broken to read: either way it no longer
	// authenticates anything. Its write-mode token goes with it.
	_ = token.DeleteWriteMode(baseURL)
	_ = token.Delete(baseURL)
	return "removed"
}

// ── auth revoke ───────────────────────────────────────────────────────────────

var revokeTokenFile string

var authRevokeCmd = &cobra.Command{
	Use:   "revoke",
	Short: "Revoke a token you hold elsewhere (a script, a backend, another machine)",
	Long: `Revoke a JWT that is NOT this machine's session: one kept by a script, a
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
gateway, the local copy is removed as well.`,
	Example: `  rail0 auth revoke
  rail0 auth revoke --token-file ./leaked.jwt
  pbpaste | rail0 auth revoke --token-file -`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		jwt, err := readTokenToRevoke(revokeTokenFile)
		if err != nil {
			return err
		}
		baseURL := resolveBaseURL()
		client := newClient()
		return ui.RunAPI(func() (any, error) {
			if err := client.Auth.Revoke(context.Background(), jwt); err != nil {
				return nil, err
			}
			return map[string]any{
				"base_url":      baseURL,
				"accepted":      true,
				"local_session": dropLocalCopyOf(baseURL, jwt),
			}, nil
		})
	},
}

// bareJWT is three base64url segments and nothing around them.
var bareJWT = regexp.MustCompile(`^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$`)

// readTokenToRevoke gets the JWT for 'auth revoke' without it ever being a
// process argument: from --token-file (a path, or "-" for stdin) or, with no
// flag, from a hidden prompt — or one line of a piped stdin. Agent mode never
// reads an unannounced stdin (a harness leaves it open and silent, and the read
// would hang), so there the flag is required.
func readTokenToRevoke(file string) (string, error) {
	var raw string
	switch {
	case file == "-":
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 64<<10))
		if err != nil {
			return "", fmt.Errorf("read token from stdin: %w", err)
		}
		raw = string(b)
	case file != "":
		b, err := os.ReadFile(file)
		if err != nil {
			return "", usageWrap(err, "cannot read --token-file: %v", err)
		}
		raw = string(b)
	case agentMode():
		return "", usagef("no token to revoke: pass --token-file <path> (or - for stdin)")
	case interactive():
		var v string
		err := huh.NewInput().Title("Token to revoke (hidden)").EchoMode(huh.EchoModePassword).Value(&v).Run()
		if errors.Is(err, huh.ErrUserAborted) {
			return "", ErrAborted
		}
		if err != nil {
			return "", err
		}
		raw = v
	default:
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return "", usagef("no token to revoke: pipe it in or pass --token-file <path>")
		}
		raw = line
	}
	jwt := strings.TrimSpace(raw)
	if scheme, rest, ok := strings.Cut(jwt, " "); ok && strings.EqualFold(scheme, "Bearer") {
		jwt = strings.TrimSpace(rest)
	}
	if jwt == "" {
		return "", usagef("no token to revoke: the input was empty")
	}
	// The gateway answers 200 to anything, so a quoted token or a JSON file holding one
	// would read as done while the real token stays valid. The input is not echoed.
	if _, err := decodeJWTClaims(jwt); err != nil || !bareJWT.MatchString(jwt) {
		return "", usagef("the input is not a bare JWT, so nothing was sent: give the token alone, without quotes or JSON around it")
	}
	return jwt, nil
}

// dropLocalCopyOf removes this machine's stored session for baseURL when the
// revoked token IS that session or its write-mode token — a revoked write-mode
// token takes its session down with it on the gateway, and a revoked session
// leaves a write-mode token with nothing behind it — so the next command signs in
// instead of collecting a 401. Any other token leaves the local session alone.
// So does a write-mode token minted from this session on another machine (its `sid`).
// Returns "removed", "kept" or "none", for the result.
func dropLocalCopyOf(baseURL, jwt string) string {
	stored := token.Load(baseURL)
	writeMode := token.LoadWriteMode(baseURL)
	if stored == "" && writeMode == "" {
		return "none"
	}
	if jwt != stored && jwt != writeMode && !mintedFrom(jwt, stored) {
		return "kept"
	}
	_ = token.DeleteWriteMode(baseURL)
	_ = token.Delete(baseURL)
	return "removed"
}

// mintedFrom reports whether jwt is a write-mode token of the stored session: its `sid`
// is that session's `jti`.
func mintedFrom(jwt, session string) bool {
	claims, err := decodeJWTClaims(jwt)
	if err != nil {
		return false
	}
	stored, err := decodeJWTClaims(session)
	if err != nil {
		return false
	}
	sid, _ := claims["sid"].(string)
	return sid != "" && sid == stored["jti"]
}

// ── init ──────────────────────────────────────────────────────────────────────

func init() {
	authLoginCmd.Flags().StringVarP(&loginPrivateKey, "private-key", "p", "",
		"Signing key: 0x-prefixed hex, @name for an OS-keychain key ('rail0 keys add'), or RAIL0_PRIVATE_KEY")
	authLoginCmd.Flags().StringVar(&loginPrivateKey, "pk", "", "Alias for --private-key")
	_ = authLoginCmd.Flags().MarkHidden("pk")
	authLoginCmd.Flags().BoolVarP(&loginShowToken, "token", "t", false,
		"After signing in, also print the JWT token and its expiry to the terminal")

	authRevokeAllCmd.Flags().StringVarP(&revokeAllPrivateKey, "private-key", "p", "",
		"Key OF the address whose sessions to end: 0x hex, @name for an OS-keychain key, or RAIL0_PRIVATE_KEY")
	authRevokeAllCmd.Flags().StringVar(&revokeAllPrivateKey, "pk", "", "Alias for --private-key")
	_ = authRevokeAllCmd.Flags().MarkHidden("pk")
	addYesFlag(authRevokeAllCmd)

	authRevokeCmd.Flags().StringVar(&revokeTokenFile, "token-file", "",
		"Read the token to revoke from this file (- for stdin) instead of a hidden prompt")

	authCmd.AddCommand(authLoginCmd, authStatusCmd, authLogoutCmd, authRevokeCmd, authRevokeAllCmd)
}

// notLoggedIn is the answer of a command that reports the session when there is none:
// the hint on stderr and exit 0, as before — and in agent mode also the success envelope
// with {"logged_in":false}, since an empty stdout would read as a crash.
func notLoggedIn(hint string) error {
	ui.Notice("not_logged_in", nil, hint)
	if agentMode() {
		return ui.RunAPI(func() (any, error) { return map[string]any{"logged_in": false}, nil })
	}
	return nil
}
