package cmd

// Regressions from the v1.13.0 review: one test per finding, driven through the command
// or the helper that was wrong.

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	rail0 "github.com/commercelayer/rail0-go"
	"github.com/rail0/cli/internal/config"
	"github.com/zalando/go-keyring"
)

// A create that got a payment and lost the signature's answer names the payment and how to
// finish it; one whose own answer was lost names the key to repeat it with. Neither is
// `retryable`: the identical command would sign a second payment.
func TestCreateFailuresNameWhatToResume(t *testing.T) {
	cut := errors.New("unexpected EOF")
	rate := &rail0.APIError{Status: 429, Code: "rate_limited"}
	p := &rail0.Payment{ID: "pay-1", Rail0Id: "0xabc"}
	for _, tc := range []struct {
		name string
		err  error
		exit int
		says []string
	}{
		{"create, answer lost", createOutcomeError("k-1", cut), 1, []string{"--idempotency-key k-1", "may have been created"}},
		{"create, 502", createOutcomeError("k-1", &rail0.APIError{Status: 502, Code: "rpc_unavailable"}), 8, []string{"--idempotency-key k-1"}},
		{"sign, answer lost", signOutcomeError(p, "k-1", cut), 1, []string{"rail0 payments sign 0xabc", "may or may not be signed", "k-1"}},
		{"sign, rate limited", signOutcomeError(p, "k-1", rate), ExitCodeRateLimited, []string{"rail0 payments sign 0xabc", "not signed"}},
	} {
		msg := humanizeError(tc.err).Error()
		for _, want := range tc.says {
			if !strings.Contains(msg, want) {
				t.Errorf("%s: message lacks %q: %s", tc.name, want, msg)
			}
		}
		if got := exitCode(tc.err); got != tc.exit {
			t.Errorf("%s: exit %d, want %d", tc.name, got, tc.exit)
		}
		e := agentErrorPayload(paymentsCreateCmd, tc.err, exitCode(tc.err))["error"].(map[string]any)
		if e["retryable"] != false || e["idempotency_key"] != "k-1" {
			t.Errorf("%s: agent error = %v", tc.name, e)
		}
	}
	refused := &rail0.APIError{Status: 422}
	if got := createOutcomeError("k-1", refused); got != error(refused) {
		t.Errorf("a refused create was reworded: %v", got)
	}
}

// The same through the command: the payment and the key the run minted are in the error.
func TestCreateWhoseSignatureFailsNamesThePayment(t *testing.T) {
	g := newCreateGateway(t)
	g.signStatus = http.StatusBadGateway
	var err error
	_ = captureStdout(t, func() { err = paymentsCreateCmd.RunE(paymentsCreateCmd, nil) })
	if err == nil || !strings.Contains(err.Error(), "rail0 payments sign "+lcRail0ID) || !strings.Contains(err.Error(), "cli-") {
		t.Errorf("err = %v, want the payment and the key", err)
	}

	g = newCreateGateway(t)
	g.status = http.StatusBadGateway
	_ = captureStdout(t, func() { err = paymentsCreateCmd.RunE(paymentsCreateCmd, nil) })
	if err == nil || !strings.Contains(err.Error(), "--idempotency-key cli-") {
		t.Errorf("err = %v, want the key to repeat the create with", err)
	}
}

func TestListFiltersResolveAliasesAndRefuseNonAddresses(t *testing.T) {
	isolate(t)
	isolateTokenStore(t)
	var query string
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		query = r.URL.RawQuery
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	t.Setenv("RAIL0_BASE_URL", srv.URL)
	addr := "0x" + strings.Repeat("ab", 20)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Aliases = map[string]string{"buyer": addr}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	reset := func() { paymentsListPayer, paymentsListPayee, paymentsListToken = "", "", "" }
	t.Cleanup(reset)
	run := func() (err error) {
		_ = captureStdout(t, func() { err = paymentsListCmd.RunE(paymentsListCmd, nil) })
		return err
	}

	paymentsListPayer, paymentsListPayee = "@buyer", "@buyer"
	if err := run(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "payer="+addr) || !strings.Contains(query, "payee="+addr) {
		t.Errorf("query = %q, want both aliases resolved", query)
	}
	calls = 0
	for flag, dst := range map[string]*string{"payer": &paymentsListPayer, "payee": &paymentsListPayee, "token": &paymentsListToken} {
		for _, bad := range []string{"@nobody", "USDC"} {
			reset()
			*dst = bad
			if err := run(); err == nil || exitCode(err) != ExitCodeUsage {
				t.Errorf("--%s %s: err = %v, want a usage error", flag, bad, err)
			}
		}
	}
	if calls != 0 {
		t.Errorf("%d requests went out for refused filters", calls)
	}
}

// One failing catalogue read per rendering, not one per row.
func TestAFailingTokenCatalogueIsAskedOnceForAllRows(t *testing.T) {
	isolate(t)
	isolateTokenStore(t)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	t.Setenv("RAIL0_BASE_URL", srv.URL)
	oldAll := tokenCatalogAll
	tokenCatalogAll, rowTokenCatalogErr = nil, nil
	t.Cleanup(func() { tokenCatalogAll, rowTokenCatalogErr = oldAll, nil })

	for range 5 {
		if s := tokenSymbol(context.Background(), 1, "0xabc"); s != "" {
			t.Errorf("symbol = %q", s)
		}
		if _, ok := paymentDecimals(context.Background(), &rail0.Payment{ChainID: 1, Token: "0xabc"}); ok {
			t.Error("decimals known without a catalogue")
		}
	}
	if calls != 1 {
		t.Errorf("GET /tokens sent %d times, want once", calls)
	}
	// What cannot do without the scale still asks again.
	if _, ok := tokenDecimals(context.Background(), 1, "0xabc"); ok || calls != 2 {
		t.Errorf("tokenDecimals: ok = %v after %d calls, want a fresh attempt", ok, calls)
	}
}

func TestAgentHealthOfADownGatewayIsOneFailureWithTheReport(t *testing.T) {
	isolate(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"status":"error","db":"error"}`))
	}))
	defer srv.Close()
	t.Setenv("RAIL0_BASE_URL", srv.URL)
	t.Setenv("RAIL0_AGENT", "1")
	if !agentMode() {
		t.Fatal("agent mode is not on")
	}
	var err error
	out := captureStdout(t, func() { err = healthCmd.RunE(healthCmd, nil) })
	if out != "" {
		t.Errorf("a success line was printed before the failure: %s", out)
	}
	if exitCode(err) != 8 {
		t.Fatalf("err = %v, exit %d, want 8", err, exitCode(err))
	}
	b, _ := json.Marshal(agentErrorPayload(healthCmd, err, 8))
	if !strings.Contains(string(b), `"data":{`) || !strings.Contains(string(b), `"db":"error"`) {
		t.Errorf("the report is missing: %s", b)
	}
}

func TestDeactivatedAccountHintAllowsCapture(t *testing.T) {
	works, blocked, _ := strings.Cut(hintFor("account_deactivated", ""), ";")
	if !strings.Contains(works, "capture") || strings.Contains(blocked, "capture") {
		t.Errorf("works = %q, blocked = %q", works, blocked)
	}
}

// A session that cannot be written must not stop the command it was opened for.
func TestEnsureSessionGoesOnWhenTheSessionCannotBeSaved(t *testing.T) {
	isolateTokenStore(t)
	g, srv := newFakeGateway(t)
	t.Setenv("RAIL0_BASE_URL", srv.URL)
	// A file where the cache directory should be: nothing can be created under it.
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", blocker)
	t.Setenv("XDG_CACHE_HOME", blocker)

	client, ctx := newClient(), context.Background()
	if err := ensureSession(ctx, client, testKeyHex, addressForTestKey(t)); err != nil {
		t.Fatalf("ensureSession: %v", err)
	}
	if _, err := client.Payments.Get(ctx, "p_1"); err != nil {
		t.Fatal(err)
	}
	if got := g.authFor("/payments/p_1"); got != "Bearer "+g.jwt {
		t.Errorf("Authorization = %q, want the new session", got)
	}
}

// A keychain that cannot be read says nothing about what it holds: stop, whatever the
// command.
func TestKeysStopWhenTheKeychainCannotBeRead(t *testing.T) {
	isolate(t)
	locked := errors.New("User canceled the operation.")
	keyring.MockInitWithError(locked)
	t.Cleanup(keyring.MockInit)
	if err := keysAddCmd.RunE(keysAddCmd, []string{"payer"}); !errors.Is(err, locked) || !strings.Contains(err.Error(), "nothing was saved") {
		t.Errorf("keys add: %v", err)
	}
	if err := keysRemoveCmd.RunE(keysRemoveCmd, []string{"payer"}); !errors.Is(err, locked) {
		t.Errorf("keys rm: %v, want the keychain's error rather than an unknown key", err)
	}
}

func TestLocalFileErrorsAreNotNetworkErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want int
	}{
		{"unreadable file", &fs.PathError{Op: "open", Path: "config.yaml", Err: syscall.EACCES}, 1},
		{"failed rename", &os.LinkError{Op: "rename", Err: syscall.ENOSPC}, 1},
		{"socket error", &net.OpError{Op: "read", Err: os.NewSyscallError("read", syscall.ECONNRESET)}, 9},
	} {
		if got := exitCode(tc.err); got != tc.want {
			t.Errorf("%s: exit %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestWebhookUpdateRefusesBlankAndEmptyChanges(t *testing.T) {
	flags := []string{"name", "callback-url", "topic"}
	reset := func() {
		webhooksUpdateName, webhooksUpdateURL, webhooksUpdateTopics = "", "", nil
		for _, f := range flags {
			webhooksUpdateCmd.Flags().Lookup(f).Changed = false
		}
	}
	t.Cleanup(reset)
	if _, err := webhookUpdateRequest(webhooksUpdateCmd); err == nil || exitCode(err) != ExitCodeUsage {
		t.Errorf("no flag: %v, want a usage error", err)
	}
	for _, f := range flags {
		for _, blank := range []string{"", " "} {
			reset()
			if err := webhooksUpdateCmd.Flags().Set(f, blank); err != nil {
				t.Fatal(err)
			}
			if _, err := webhookUpdateRequest(webhooksUpdateCmd); err == nil || !strings.Contains(err.Error(), "--"+f) {
				t.Errorf("--%s %q: %v, want it refused by name", f, blank, err)
			}
		}
	}
	reset()
	_ = webhooksUpdateCmd.Flags().Set("topic", "payments.captured,payments.voided")
	req, err := webhookUpdateRequest(webhooksUpdateCmd)
	if err != nil || len(req.Topics) != 2 || req.Name != "" {
		t.Errorf("req = %+v, err = %v", req, err)
	}
}
