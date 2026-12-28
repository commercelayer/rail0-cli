package cmd

import (
	"strings"

	"github.com/rail0/cli/internal/state"
	"github.com/rail0/cli/internal/ui"
	"github.com/spf13/cobra"
)

// lastPaymentRef stands for the last payment created from this machine on the current
// gateway, wherever a command takes a payment's id.
const lastPaymentRef = "@last"

// takesPayment reports whether a command's first argument is a payment, from its usage
// line ("capture <rail0Id>"): the one place every such command already says it.
func takesPayment(cmd *cobra.Command) bool {
	_, rest, _ := strings.Cut(cmd.Use, " ")
	return strings.HasPrefix(rest, "<rail0Id") || strings.HasPrefix(rest, "[rail0Id")
}

// resolveLastPayment replaces @last with the real id in args, IN PLACE: cobra hands the
// same slice to the command, so every command that takes a payment gets it from here. The
// id is printed first, whole, before any confirmation: @last can name a payment created
// from another window.
//
// An agent is refused. It read the id in the answer to its own create, and @last could be
// the payment of whoever else uses the machine.
func resolveLastPayment(cmd *cobra.Command, args []string) error {
	if len(args) == 0 || strings.TrimSpace(args[0]) != lastPaymentRef || !takesPayment(cmd) {
		return nil
	}
	if agentMode() {
		return newUsageError("unavailable_in_agent_mode",
			"%s is not available in agent mode: pass the payment's id, which 'payments create' returned", lastPaymentRef)
	}
	id := state.LastPayment(resolveBaseURL())
	if !paymentIDPattern.MatchString(id) {
		return usagef("no payment has been created from this machine on %s yet — pass its id ('rail0 payments list' shows them)",
			resolveBaseURL())
	}
	ui.Notice("last_payment", map[string]any{"rail0_id": id}, lastPaymentRef+" is payment "+id)
	args[0] = id
	return nil
}

// rememberPayment makes id what @last means. A failure is not reported: the payment was
// created, and only the shortcut is lost.
func rememberPayment(id string) { _ = state.SaveLastPayment(resolveBaseURL(), id) }
