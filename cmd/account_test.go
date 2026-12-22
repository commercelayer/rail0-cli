package cmd

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	rail0 "github.com/commercelayer/rail0-go"
	"github.com/spf13/pflag"
)

func TestResolveAccountID(t *testing.T) {
	// An explicit --account wins and needs no session.
	if id, err := resolveAccountID("019e748b-acc"); err != nil || id != "019e748b-acc" {
		t.Fatalf("explicit: got %q err %v", id, err)
	}

	// No flag and no session → error, and it points at --account.
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	_, err := resolveAccountID("")
	if err == nil {
		t.Fatal("no flag + no session must error")
	}
	if !strings.Contains(err.Error(), "--account") {
		t.Errorf("error should mention --account, got: %v", err)
	}
}

func TestAccountCommandTree(t *testing.T) {
	// Bare `account` shows the profile, like `account get`; neither takes a positional.
	if accountCmd.RunE == nil {
		t.Error("account should show the profile when run bare (nil RunE)")
	}
	for _, verb := range []string{"get", "update"} {
		sub, _, err := accountCmd.Find([]string{verb})
		if err != nil || sub == nil || sub.Name() != verb {
			t.Fatalf("account %s: not found (%v)", verb, err)
		}
		if err := sub.Args(sub, []string{"x"}); err == nil {
			t.Errorf("account %s should take no positional args", verb)
		}
		// --account is persistent: the same flag on the bare command and both verbs.
		if sub.InheritedFlags().Lookup("account") == nil {
			t.Errorf("account %s: --account should be inherited from 'account'", verb)
		}
	}
	if err := accountCmd.Args(accountCmd, []string{"x"}); err == nil {
		t.Error("bare account should take no positional args")
	}
	// active is the operator's field: the owner-facing CLI must not offer it.
	if accountUpdateCmd.Flags().Lookup("active") != nil {
		t.Error("account update must not expose --active (operator-only)")
	}
	if accountCmd.GroupID != groupAccount {
		t.Errorf("account should be listed under the account help group, got %q", accountCmd.GroupID)
	}
}

// resetAccountFlags clears the package-level flag state between tests: cobra keeps
// both the values and each flag's Changed bit, and accountUpdateRequest reads Changed.
func resetAccountFlags(t *testing.T) {
	t.Helper()
	reset := func() {
		accountID, accountUpdateName, accountUpdateEmail, accountUpdatePriorityTip = "", "", "", true
		accountUpdateAuthTTL, accountUpdateRefundTTL = "", ""
		_ = accountUpdateCmd.Flags().Lookup("email-notifications").Value.(pflag.SliceValue).Replace(nil)
		for _, n := range []string{"name", "email", "priority-tip", "auth-ttl", "refund-ttl", "email-notifications"} {
			accountUpdateCmd.Flags().Lookup(n).Changed = false
		}
	}
	reset()
	t.Cleanup(reset)
}

func TestAccountGetUsesTheSessionAccount(t *testing.T) {
	g := newRecordingGateway(t)
	resetAccountFlags(t)
	g.respond = func(*http.Request) any { return map[string]any{"id": "acc-1", "name": "Acme"} }

	run(t, accountCmd) // bare
	g.last(t, http.MethodGet, "/accounts/acc-1")
	run(t, accountGetCmd)
	g.last(t, http.MethodGet, "/accounts/acc-1")
}

func TestAccountGetHonoursExplicitAccount(t *testing.T) {
	g := newRecordingGateway(t)
	resetAccountFlags(t)
	g.respond = func(*http.Request) any { return map[string]any{"id": "acc-other"} }
	accountID = "acc-other"

	run(t, accountGetCmd)
	g.last(t, http.MethodGet, "/accounts/acc-other")
}

func TestAccountUpdateSendsOnlyTheFlagsGiven(t *testing.T) {
	g := newRecordingGateway(t)
	resetAccountFlags(t)
	g.respond = func(*http.Request) any { return map[string]any{"id": "acc-1"} }

	_ = accountUpdateCmd.Flags().Set("email", " ops@acme.example ")
	run(t, accountUpdateCmd)
	body := g.last(t, http.MethodPatch, "/accounts/acc-1").body
	if body["email"] != "ops@acme.example" {
		t.Errorf("email = %v, want the trimmed value", body["email"])
	}
	if _, ok := body["name"]; ok {
		t.Errorf("name was not passed and must not be sent: %v", body)
	}
	if _, ok := body["active"]; ok {
		t.Errorf("active must never be sent: %v", body)
	}

	_ = accountUpdateCmd.Flags().Set("name", "Acme Store")
	run(t, accountUpdateCmd)
	body = g.last(t, http.MethodPatch, "/accounts/acc-1").body
	if body["name"] != "Acme Store" || body["email"] != "ops@acme.example" {
		t.Errorf("body = %v, want both fields", body)
	}
}

// --priority-tip=false is the whole point of the flag, and the one value a plain bool
// with omitempty would lose on the wire: it must be sent as false, alone, and only when
// the flag was given.
func TestAccountUpdateSendsPriorityTipFalse(t *testing.T) {
	g := newRecordingGateway(t)
	resetAccountFlags(t)
	g.respond = func(*http.Request) any { return map[string]any{"id": "acc-1", "priority_tip": false} }

	_ = accountUpdateCmd.Flags().Set("priority-tip", "false")
	run(t, accountUpdateCmd)
	body := g.last(t, http.MethodPatch, "/accounts/acc-1").body
	if v, ok := body["priority_tip"]; !ok || v != false {
		t.Errorf("priority_tip = %v (present %v), want false", v, ok)
	}
	if len(body) != 1 {
		t.Errorf("body = %v, want priority_tip alone", body)
	}

	// Not given: not sent, even though the flag's default is true.
	resetAccountFlags(t)
	_ = accountUpdateCmd.Flags().Set("name", "Acme")
	run(t, accountUpdateCmd)
	if _, ok := g.last(t, http.MethodPatch, "/accounts/acc-1").body["priority_tip"]; ok {
		t.Error("priority_tip was not passed and must not be sent")
	}
}

// A window flag is sent as whole seconds, 'default' as null, and only when given.
func TestAccountUpdateSendsPaymentWindows(t *testing.T) {
	g := newRecordingGateway(t)
	resetAccountFlags(t)
	g.respond = func(*http.Request) any { return map[string]any{"id": "acc-1"} }

	_ = accountUpdateCmd.Flags().Set("auth-ttl", "36h")
	_ = accountUpdateCmd.Flags().Set("refund-ttl", "default")
	run(t, accountUpdateCmd)
	body := g.last(t, http.MethodPatch, "/accounts/acc-1").body
	if body["authorization_ttl"] != float64(129600) {
		t.Errorf("authorization_ttl = %v, want 129600", body["authorization_ttl"])
	}
	if v, ok := body["refund_ttl"]; !ok || v != nil {
		t.Errorf("refund_ttl = %v (present %v), want null", v, ok)
	}
	if len(body) != 2 {
		t.Errorf("body = %v, want the two windows alone", body)
	}

	resetAccountFlags(t)
	_ = accountUpdateCmd.Flags().Set("refund-ttl", "60d")
	run(t, accountUpdateCmd)
	body = g.last(t, http.MethodPatch, "/accounts/acc-1").body
	if body["refund_ttl"] != float64(60*86400) {
		t.Errorf("refund_ttl = %v, want 60 days", body["refund_ttl"])
	}
	if _, ok := body["authorization_ttl"]; ok {
		t.Errorf("authorization_ttl was not passed and must not be sent: %v", body)
	}
}

// The list replaces, 'none' is an empty list and 'default' is null: three different
// settings on the gateway, so each must reach the wire as itself.
func TestAccountUpdateSendsEmailNotifications(t *testing.T) {
	g := newRecordingGateway(t)
	g.respond = func(*http.Request) any { return map[string]any{"id": "acc-1"} }

	for value, want := range map[string]string{
		"payments.disputed, payments.failed": `["payments.disputed","payments.failed"]`,
		"none":                               `[]`,
		"default":                            `null`,
	} {
		resetAccountFlags(t)
		_ = accountUpdateCmd.Flags().Set("email-notifications", value)
		run(t, accountUpdateCmd)
		body := g.last(t, http.MethodPatch, "/accounts/acc-1").body
		got, sent := body["email_notifications"]
		if b, _ := json.Marshal(got); !sent || string(b) != want || len(body) != 1 {
			t.Errorf("%q: body = %v, want email_notifications %s alone", value, body, want)
		}
	}
}

// Nothing to change, or a flag passed blank, is refused before any request — the
// gateway would answer 400, and a blank value would otherwise be dropped silently by
// the SDK's omitempty.
func TestAccountUpdateRefusesLocally(t *testing.T) {
	g := newRecordingGateway(t)

	for _, tc := range []struct {
		name  string
		flags map[string]string
		want  string
	}{
		{"no flags", nil, "--email-notifications"},
		{"blank notifications", map[string]string{"email-notifications": ""}, "use 'none'"},
		{"blank topic", map[string]string{"email-notifications": "payments.failed,"}, "blank topic"},
		{"none beside a topic", map[string]string{"email-notifications": "none,payments.failed"}, "cannot be combined"},
		{"bad window", map[string]string{"refund-ttl": "a month"}, "--refund-ttl"},
		{"zero window", map[string]string{"auth-ttl": "0d"}, "above zero"},
		{"blank name", map[string]string{"name": "  "}, "--name cannot be empty"},
		{"blank email beside a name", map[string]string{"name": "Acme", "email": ""}, "--email cannot be empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetAccountFlags(t)
			for k, v := range tc.flags {
				_ = accountUpdateCmd.Flags().Set(k, v)
			}
			err := accountUpdateCmd.RunE(accountUpdateCmd, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to mention %q", err, tc.want)
			}
		})
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.reqs) != 0 {
		t.Errorf("a locally refused update must send nothing, got %v", g.reqs)
	}
}

// The gateway's 409 comes from the unique index and cannot name the field; the
// command can, and only this command gets that wording.
func TestAccountUpdateConflictNamesTheFields(t *testing.T) {
	conflict := &rail0.APIError{Status: 409, Code: "conflict", Detail: "A resource with those identifying values already exists."}

	got := humanizeErrorFor(accountUpdateCmd, conflict).Error()
	if !strings.Contains(got, "HTTP 409") || !strings.Contains(got, "name or email is already used by another account") {
		t.Errorf("account update 409 = %q", got)
	}
	if other := humanizeErrorFor(walletsCreateCmd, conflict).Error(); strings.Contains(other, "name or email") {
		t.Errorf("the account wording must not leak onto other commands: %q", other)
	}
}

// Not a payments command, so a 404 gets the neutral wording, not payer/payee advice.
func TestAccountNotFoundIsNeutral(t *testing.T) {
	got := humanizeErrorFor(accountGetCmd, &rail0.APIError{Status: 404, Code: "not_found"}).Error()
	if strings.Contains(got, "payer/payee") || !strings.Contains(got, "not visible to this session") {
		t.Errorf("account 404 = %q", got)
	}
}
