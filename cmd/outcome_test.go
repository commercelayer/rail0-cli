package cmd

// A submit whose answer is lost, and the re-run that follows: the money moves once.
// The fake keeps the rules the gateway applies: a keyed prepare returns the first row
// under that key, an un-keyed or new-keyed one opens another; a second payout prepare is
// refused only while a signed payout is pending.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	rail0 "github.com/commercelayer/rail0-go"
	"github.com/rail0/cli/internal/token"
)

// newRun forgets the key of the previous run, as a new process would.
func newRun(t *testing.T) {
	t.Helper()
	generatedIdempotencyKey = ""
	t.Cleanup(func() { generatedIdempotencyKey = "" })
}

// lossyPayments is a gateway holding captures and refunds; loseAnswer makes the next
// submit take effect and then cut the connection.
type lossyPayments struct {
	rows       []map[string]any // one per opened transaction
	broadcasts int
	loseAnswer string // "": answer; "cut": after the headers; "502": a proxy's error
}

func newLossyPayments(t *testing.T) *lossyPayments {
	t.Helper()
	isolate(t)
	isolateTokenStore(t)
	newRun(t)
	t.Setenv("RAIL0_PRIVATE_KEY", "")
	signer := addressForTestKey(t)
	g := &lossyPayments{}
	base := "/payments/" + lcRail0ID
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		op := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, base+"/"), "/prepare")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == base:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "pay-1", "rail0_id": lcRail0ID, "status": "captured", "chain_id": lcChainID,
				"token": lcToken, "decimals": 6, "amount": "100000000", "rail0_contract": lcCreateContract,
				"payer": "0x9999999999999999999999999999999999999999", "payee": signer,
			})
		case strings.HasSuffix(r.URL.Path, "/prepare"):
			key := r.Header.Get("Idempotency-Key")
			for _, row := range g.rows {
				if key != "" && row["key"] == key {
					_ = json.NewEncoder(w).Encode(row)
					return
				}
			}
			row := map[string]any{"id": "tx-" + string(rune('1'+len(g.rows))), "operation": op, "status": "pending",
				"key": key, "unsigned_transaction": unsignedFor(t, op, "30000000")}
			g.rows = append(g.rows, row)
			_ = json.NewEncoder(w).Encode(row)
		default: // submit
			g.broadcasts++
			row := g.rows[len(g.rows)-1]
			row["status"] = "submitted"
			lose := g.loseAnswer
			g.loseAnswer = ""
			switch lose {
			case "cut":
				w.Header().Set("Content-Length", "500")
				w.WriteHeader(http.StatusAccepted)
				w.(http.Flusher).Flush()
				panic(http.ErrAbortHandler)
			case "502":
				w.WriteHeader(http.StatusBadGateway)
			default:
				w.WriteHeader(http.StatusAccepted)
				_ = json.NewEncoder(w).Encode(row)
			}
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("RAIL0_BASE_URL", srv.URL)
	if err := saveTokenForTest(makeJWT(t, map[string]any{"sub": signer, "exp": time.Now().Add(time.Hour).Unix()})); err != nil {
		t.Fatal(err)
	}
	seedDecimals(t, lcChainID, lcToken, 6)
	assumeYes, captureAmount, capturePrivateKey = true, "30", testKeyHex
	t.Cleanup(func() { assumeYes, captureAmount, capturePrivateKey, idempotencyKey = false, "", "", "" })
	return g
}

func runCapture(t *testing.T) (out string, err error) {
	t.Helper()
	out = captureStdout(t, func() { err = paymentsCaptureCmd.RunE(paymentsCaptureCmd, []string{lcRail0ID}) })
	return out, err
}

// The whole hazard: a partial capture goes out, its answer is lost, and the re-run the
// error names returns that capture instead of sending a second one.
func TestLostCaptureAnswerThenTheNamedReRunMovesTheMoneyOnce(t *testing.T) {
	for _, how := range []string{"cut", "502"} {
		t.Run(how, func(t *testing.T) {
			g := newLossyPayments(t)
			g.loseAnswer = how
			_, err := runCapture(t)
			if !errors.Is(err, ErrOutcomeUnknown) || exitCode(err) != ExitCodeInFlight {
				t.Fatalf("err = %v (exit %d), want ErrOutcomeUnknown, exit 11", err, exitCode(err))
			}
			key := generatedIdempotencyKey
			msg := humanizeError(err).Error()
			for _, want := range []string{"rail0 payments get " + lcRail0ID,
				"rail0 payments capture " + lcRail0ID + " --amount 30 --idempotency-key " + key + " -p <key>"} {
				if !strings.Contains(msg, want) {
					t.Errorf("message lacks %q:\n%s", want, msg)
				}
			}
			if strings.Contains(msg, testKeyHex) {
				t.Error("the message prints the private key")
			}

			newRun(t)
			idempotencyKey = key
			out, err := runCapture(t)
			if err != nil || !strings.Contains(out, `"tx-1"`) {
				t.Errorf("re-run = %s, %v; want the first transaction", out, err)
			}
			if g.broadcasts != 1 {
				t.Errorf("the capture was broadcast %d times, want once", g.broadcasts)
			}
		})
	}
}

// Two deliberate captures of the same amount are still two.
func TestTwoDeliberatePartialCapturesBothGoOut(t *testing.T) {
	g := newLossyPayments(t)
	for range 2 {
		newRun(t)
		if _, err := runCapture(t); err != nil {
			t.Fatal(err)
		}
	}
	if g.broadcasts != 2 {
		t.Errorf("broadcasts = %d, want 2", g.broadcasts)
	}
}

func TestMayHaveLanded(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"422", &rail0.APIError{Status: 422}, false},
		{"429", &rail0.APIError{Status: 429}, false},
		{"500", &rail0.APIError{Status: 500}, true},
		{"502 quoting a refused RPC connection", &rail0.APIError{Status: 502, Detail: "connection refused"}, true},
		{"cut", io.ErrUnexpectedEOF, true},
		{"refused redirect", fmt.Errorf("post: %w", rail0.ErrRedirectRefused), false},
		{"never connected", errors.New("dial tcp: connection refused"), false},
	} {
		if got := mayHaveLanded(tc.err); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Agent mode: one code for "do not repeat this", never retryable, and the key as a field.
func TestAgentPayloadOfAnUnknownOutcome(t *testing.T) {
	newRun(t)
	captureAmount = "30"
	t.Cleanup(func() { captureAmount = "" })
	err := submitOutcomeError(lcRail0ID, "capture", &rail0.APIError{Status: 502, Code: "rpc_unavailable"})
	p := agentErrorPayload(paymentsCaptureCmd, err, exitCode(err))
	e := p["error"].(map[string]any)
	if e["code"] != "outcome_unknown" || e["in_flight"] != true || e["retryable"] != false ||
		e["exit_code"] != 11 || e["http_status"] != 502 || e["idempotency_key"] != generatedIdempotencyKey {
		t.Errorf("error = %v", e)
	}
	if steps := p["next_steps"].([]string); len(steps) != 2 {
		t.Errorf("next_steps = %v", steps)
	}
}

func TestRerunCommandQuotesWhatTheCallerTyped(t *testing.T) {
	closeDisputeReason = "it's fine; ok"
	t.Cleanup(func() { closeDisputeReason = "" })
	want := `rail0 payments dispute close 0xab --reason 'it'\''s fine; ok' --idempotency-key 'order 42' -p <key>`
	if got := rerunCommand("0xab", "close_dispute", "order 42"); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// ── payouts ──────────────────────────────────────────────────────────────────

// losePayoutSubmit puts a proxy in front of the payout fake: the submit reaches it, then
// the answer is lost. after is what a later GET of the payout says; nil makes it fail.
func losePayoutSubmit(t *testing.T, g *payoutGateway, after map[string]any) {
	t.Helper()
	inner := resolveBaseURL()
	delay := payoutRecheckDelay
	payoutRecheckDelay = time.Millisecond
	t.Cleanup(func() { payoutRecheckDelay = delay })
	lost := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if lost && r.Method == http.MethodGet && r.URL.Path == "/payouts/"+poID {
			g.mu.Lock()
			g.requests = append(g.requests, "GET /payouts/"+poID)
			g.mu.Unlock()
			if after == nil {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			out := map[string]any{}
			for k, v := range g.prepared {
				out[k] = v
			}
			for k, v := range after {
				out[k] = v
			}
			_ = json.NewEncoder(w).Encode(out)
			return
		}
		req, _ := http.NewRequest(r.Method, inner+r.URL.RequestURI(), r.Body)
		req.Header = r.Header
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Errorf("proxy: %v", err)
			return
		}
		defer resp.Body.Close()
		if strings.HasSuffix(r.URL.Path, "/submit") {
			lost = true
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(srv.Close)
	tok := token.Load(inner)
	t.Setenv("RAIL0_BASE_URL", srv.URL)
	if err := saveTokenForTest(tok); err != nil {
		t.Fatal(err)
	}
}

func TestPayoutSendAfterALostSubmitAnswer(t *testing.T) {
	hash := "0x" + strings.Repeat("ab", 32)
	for _, tc := range []struct {
		name  string
		after map[string]any
		exit  int // 0: success
		says  string
		reads int
	}{
		{"it went out", map[string]any{"status": "submitted", "signed": true, "transaction_hash": hash}, 0, hash, 1},
		{"signed, not broadcast yet", map[string]any{"signed": true}, ExitCodeInFlight, "rail0 payouts resend " + poID, 1},
		{"never landed", map[string]any{}, 9, "", 1},
		{"cannot be read", nil, ExitCodeInFlight, "rail0 payouts get " + poID, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newPayoutGateway(t)
			losePayoutSubmit(t, g, tc.after)
			assumeYes, payoutSendDestination, payoutSendAmount, payoutSendKey = true, poDestID, "25", testKeyHex
			t.Cleanup(func() { assumeYes, payoutSendDestination, payoutSendAmount, payoutSendKey = false, "", "", "" })
			var err error
			out := captureStdout(t, func() { err = payoutsSendCmd.RunE(payoutsSendCmd, nil) })
			if tc.exit == 0 {
				if err != nil || !strings.Contains(out, tc.says) {
					t.Fatalf("out = %s, err = %v; want the payout that went out", out, err)
				}
			} else {
				if err == nil || exitCode(err) != tc.exit {
					t.Fatalf("err = %v (exit %d), want exit %d", err, exitCode(err), tc.exit)
				}
				if msg := humanizeError(err).Error(); !strings.Contains(msg, tc.says) {
					t.Errorf("message lacks %q: %s", tc.says, msg)
				}
			}
			if n := g.count("GET /payouts/" + poID); n != tc.reads {
				t.Errorf("payout read back %d times, want %d", n, tc.reads)
			}
			if n := g.count("POST /payouts/" + poID + "/submit"); n != 1 {
				t.Errorf("submitted %d times, want once", n)
			}
		})
	}
}

// ── sessions ─────────────────────────────────────────────────────────────────

// An answer without a token must not replace the session on disk.
func TestBlankTokenDoesNotReplaceTheSession(t *testing.T) {
	isolateTokenStore(t)
	t.Setenv("RAIL0_BASE_URL", "http://127.0.0.1:1")
	if err := saveTokenForTest("live"); err != nil {
		t.Fatal(err)
	}
	if err := token.Save(resolveBaseURL(), " "); err == nil {
		t.Error("a blank token was saved")
	}
	if got := token.Load(resolveBaseURL()); got != "live" {
		t.Errorf("session = %q, want the live one", got)
	}
}
