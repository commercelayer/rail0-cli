package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/x/term"
	rail0 "github.com/commercelayer/rail0-go"
	"github.com/rail0/cli/internal/ui"
	"github.com/spf13/cobra"
)

// Agent mode (--agent, or RAIL0_AGENT=1): the CLI as a tool for a program — an AI agent
// first of all — rather than for a person at a terminal.
//
//   - stdout: exactly one JSON object per command, on one line. {"ok":true,"data":…} on
//     success (data is what --json prints), {"ok":false,"error":{…},"next_steps":[…]} on
//     failure (agentErrorPayload).
//   - stderr: JSON Lines events only ({"event":"signed_in",…}, {"event":"progress",…}).
//   - never a prompt, a spinner or colour: a value that a terminal would have asked for
//     is a usage error naming the flag, and destructive commands still need --yes.
//   - the exit code is the same one a script gets (exitCode), and is repeated in the
//     envelope as error.exit_code.
//
// It cannot be combined with --quiet or --pretty: both replace the one shape an agent
// parses. Commands that only make sense with a person in front of them (init, keys
// generate) refuse to run.
var agentFlag bool

// agentMode reports whether agent mode is on, by flag or by environment. The variable
// exists so an agent's harness can set it once instead of adding the flag to every call.
func agentMode() bool {
	if agentFlag || agentInArgs(os.Args[1:]) {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("RAIL0_AGENT"))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// agentInArgs reports whether --agent is on the command line, read from the raw
// arguments. cobra sets agentFlag only once it has found the command and parsed its
// flags, so a call it rejects before that — an unknown command, above all — used to run
// with the flag unseen: the error went to stderr as text and stdout stayed empty, in the
// one mode that promises a JSON line whatever happens. Everything after "--" is an
// argument, never a flag.
func agentInArgs(args []string) bool {
	for _, arg := range args {
		switch arg {
		case "--":
			return false
		case "--agent", "--agent=true", "--agent=1":
			return true
		}
	}
	return false
}

// interactive reports whether the CLI may ask the user something: stdin is a terminal
// and agent mode is off. An agent may well run the CLI inside a pseudo-terminal, so the
// terminal test alone would let a prompt block it; every prompt goes through this.
func interactive() bool {
	return !agentMode() && term.IsTerminal(os.Stdin.Fd())
}

// usageError is a mistake in how the command was called — an unknown flag, a missing
// argument, a missing --yes, a command that agent mode does not offer — as opposed to a
// failure of the operation. It exits ExitCodeUsage, and Code is its machine code in the
// agent envelope.
type usageError struct {
	Code string
	Msg  string
}

func (e *usageError) Error() string { return e.Msg }

func newUsageError(code, format string, args ...any) error {
	return &usageError{Code: code, Msg: fmt.Sprintf(format, args...)}
}

// usagef is the usage error of a value the caller passed wrong or left out: a flag, an
// argument, a combination. The same message a plain error would carry, with the class
// that makes it exit ExitCodeUsage ("fix the call") instead of 1 ("the operation
// failed"), which is what a script or an agent branches on.
func usagef(format string, args ...any) error {
	return newUsageError("usage_error", format, args...)
}

// usageWrap is usagef for a wrapped cause — a library's parse error under a prefix
// naming the flag. The cause stays reachable through errors.Is/As.
func usageWrap(err error, format string, args ...any) error {
	return &wrappedUsageError{usageError{Code: "usage_error", Msg: fmt.Sprintf(format, args...)}, err}
}

type wrappedUsageError struct {
	usageError
	cause error
}

func (e *wrappedUsageError) Unwrap() error { return e.cause }

// As lets errors.As find the usageError inside, so isUsageError and agentErrorCode
// treat a wrapped usage error like a plain one.
func (e *wrappedUsageError) As(target any) bool {
	if t, ok := target.(**usageError); ok {
		*t = &e.usageError
		return true
	}
	return false
}

// missingKeyError is the usage error of a signing command run with no key at all, where
// nobody can be asked for one. It names every way to give it.
func missingKeyError() error {
	return newUsageError("missing_private_key",
		"no signing key: pass --private-key (-p / --pk), set RAIL0_PRIVATE_KEY, or save one with 'rail0 keys add' and pass it as @name")
}

// sessionError is a command that needs a stored session and found none it can use: not
// signed in, an expired or malformed token. It is the local twin of the gateway's 401 —
// the same exit code (3) and the same next step — where it used to be a plain error
// (exit 1, cli_error) that a caller could not tell from an internal failure.
type sessionError struct {
	Code string
	Msg  string
	// Exit is the exit code: 3 (not signed in) unless set — 4 for a session that is
	// valid but belongs to a wallet with no account, the gateway's 403 account_required.
	Exit int
}

func (e *sessionError) Error() string { return e.Msg }

func newSessionError(code, msg string) error { return &sessionError{Code: code, Msg: msg, Exit: 3} }

// agentHelp is help in agent mode: one JSON line like every other call —
// {"ok":true,"data":{"command":"rail0 payments capture","help":"…","flags":[…],…}}. It
// used to be printed as text, the one output of agent mode a caller could not parse. The
// data is helpData: the text a person reads, and the same facts as fields.
func agentHelp(cmd *cobra.Command) error {
	return ui.PrintEnvelope(helpData(cmd))
}

// nextStepError carries what to run next — and whether the operation may still be
// running — alongside an error, for the agent envelope's next_steps and
// error.in_flight. It wraps the original error, so errors.Is/As and the exit code are
// unchanged.
type nextStepError struct {
	err      error
	steps    []string
	inFlight bool
	// idempotencyKey is the key a safe re-run must carry, when there is one.
	idempotencyKey string
}

func (e *nextStepError) Error() string { return e.err.Error() }
func (e *nextStepError) Unwrap() error { return e.err }

// reportError is a failure whose answer is a report worth reading, such as the health of a
// gateway that is down. Agent mode prints one line whatever happens, so the report goes in
// that line, as "data" beside "error"; the other modes print it before failing.
type reportError struct {
	err    error
	report any
}

func (e *reportError) Error() string { return e.err.Error() }
func (e *reportError) Unwrap() error { return e.err }

// cobraUsagePrefixes are the starts of the errors cobra and pflag return for a malformed
// command line. They are plain errors, not types, so they are recognised by text; flag
// errors are also wrapped as usageError by the root's FlagErrorFunc.
var cobraUsagePrefixes = []string{
	"unknown command",
	"unknown flag",
	"unknown shorthand flag",
	"flag needs an argument",
	"invalid argument",
	"bad flag syntax",
	"accepts ",
	"requires at least",
	"requires at most",
	"received ",
	"required flag(s)",
	"if any flags in the group",
	"none of the others can be",
	"at least one of the flags",
}

func isUsageError(err error) bool {
	var ue *usageError
	if errors.As(err, &ue) {
		return true
	}
	msg := err.Error()
	for _, p := range cobraUsagePrefixes {
		if strings.HasPrefix(msg, p) {
			return true
		}
	}
	return false
}

// markUsageErrors makes every command's argument-count check return a usageError, so a
// wrong number of arguments exits ExitCodeUsage whatever validator the command uses.
// Applied at Execute, like rejectUnknownSubcommands, so a command added later is covered.
func markUsageErrors(cmd *cobra.Command) {
	for _, sub := range cmd.Commands() {
		markUsageErrors(sub)
	}
	if cmd.Args == nil {
		return
	}
	check := cmd.Args
	cmd.Args = func(c *cobra.Command, args []string) error {
		if err := check(c, args); err != nil {
			return &usageError{Code: "usage_error", Msg: fmt.Sprintf("%v\n\nRun '%s --help' for usage", err, c.CommandPath())}
		}
		return nil
	}
}

// agentErrorPayload is the agent-mode failure envelope, minus the "ok":false that
// ui.FatalAgent adds:
//
//	{"error":{"code","message","exit_code","http_status"?,"reason"?,"hint"?,
//	          "retry_after_s"?,"retryable","in_flight","idempotency_key"?},"data"?:…,"next_steps"?:[…]}
//
// code is the gateway's machine code when the gateway answered, else one of this CLI's:
// usage_error (or the usageError's own code), aborted, wait_timeout, outcome_unknown, network_error,
// cli_error. message is the same text a person would read. retryable is true only where
// running the identical command again is the right move: a 429, a gateway code that
// says nothing was submitted, or a gateway that was never reached (neverReachedGateway).
// in_flight says an on-chain operation may still be running: the caller must check it
// (next_steps) instead of repeating it.
func agentErrorPayload(cmd *cobra.Command, err error, code int) map[string]any {
	e := map[string]any{
		"code":      agentErrorCode(err, code),
		"message":   humanizeErrorFor(cmd, err).Error(),
		"exit_code": code,
		"retryable": code == ExitCodeRateLimited || neverReachedGateway(err),
		"in_flight": errors.Is(err, ErrWaitGaveUp),
	}
	var apiErr *rail0.APIError
	if errors.As(err, &apiErr) {
		if apiErr.Status != 0 {
			e["http_status"] = apiErr.Status
		}
		if r := strings.TrimSpace(apiErr.Reason); r != "" {
			e["reason"] = r
		}
		if h := hintFor(apiErr.Code, apiErr.Reason); h != "" {
			e["hint"] = h
		}
		if apiErr.RetryAfter > 0 {
			e["retry_after_s"] = int(apiErr.RetryAfter.Seconds())
		}
		switch apiErr.Code {
		case "rpc_unavailable", "queue_unavailable":
			// Both mean the gateway submitted nothing, so the same command is safe again.
			e["retryable"] = true
		}
	}
	out := map[string]any{"error": e}
	var re *reportError
	if errors.As(err, &re) {
		out["data"] = re.report
	}
	var steps []string
	var ns *nextStepError
	if errors.As(err, &ns) {
		steps = append(steps, ns.steps...)
		if ns.inFlight {
			// Never both: what may be running must not be repeated as is, whatever the
			// gateway's code says about requests in general.
			e["in_flight"], e["retryable"] = true, false
		}
		if ns.idempotencyKey != "" {
			// The identical command would run under another key: not the one to repeat.
			e["idempotency_key"], e["retryable"] = ns.idempotencyKey, false
		}
	}
	if code == 3 {
		steps = append(steps, "rail0 auth login -p <key>")
	}
	if len(steps) > 0 {
		out["next_steps"] = steps
	}
	return out
}

// agentErrorCode is error.code in the agent envelope: see agentErrorPayload.
func agentErrorCode(err error, code int) string {
	var ue *usageError
	if errors.As(err, &ue) && ue.Code != "" {
		return ue.Code
	}
	var se *sessionError
	if errors.As(err, &se) && se.Code != "" {
		return se.Code
	}
	// Before the gateway's code: that names why the answer was lost, not what the caller
	// must do about it (http_status and hint still carry it).
	if errors.Is(err, ErrOutcomeUnknown) {
		return "outcome_unknown"
	}
	var apiErr *rail0.APIError
	if errors.As(err, &apiErr) && apiErr.Code != "" && apiErr.Code != rail0.CodeUnknownError {
		return apiErr.Code
	}
	switch {
	case code == ExitCodeUsage:
		return "usage_error"
	case errors.Is(err, ErrAborted):
		return "aborted"
	case errors.Is(err, ErrWaitGaveUp):
		return "wait_timeout"
	case code == 9:
		return "network_error"
	case apiErr != nil && apiErr.Status != 0:
		return fmt.Sprintf("http_%d", apiErr.Status)
	}
	return "cli_error"
}

// refuseInAgentMode is the guard for a command that needs a person: it returns a
// usageError naming what to do instead, or nil outside agent mode.
func refuseInAgentMode(cmd *cobra.Command, instead string) error {
	if !agentMode() {
		return nil
	}
	return newUsageError("unavailable_in_agent_mode", "'%s' is not available in agent mode: %s", cmd.CommandPath(), instead)
}

// printLine prints a command's one-line, human-only result — text on stdout — or, in
// agent mode, data as the success envelope. For the few commands (version, config path,
// update) whose result was never JSON: the line stays exactly as it was everywhere else.
func printLine(text string, data map[string]any) error {
	if agentMode() {
		return ui.RunAPI(func() (any, error) { return data, nil })
	}
	fmt.Println(text)
	return nil
}
