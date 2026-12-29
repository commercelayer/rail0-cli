package cmd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	rail0 "github.com/commercelayer/rail0-go"
	"github.com/rail0/cli/internal/state"
	"github.com/rail0/cli/internal/ui"
)

const testTxHash = "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// seedChains fills the per-process chain catalogue without a request.
func seedChains(t *testing.T, chains ...rail0.Blockchain) {
	t.Helper()
	old, oldErr := chainCatalogList, chainCatalogErr
	chainCatalogOnce.Do(func() {})
	chainCatalogList, chainCatalogErr = chains, nil
	t.Cleanup(func() { chainCatalogList, chainCatalogErr = old, oldErr })
}

func field(rec *ui.Record, name string) string {
	for _, f := range rec.Fields {
		if f.Name == name {
			return f.Value
		}
	}
	return ""
}

func TestExplorerTxURL(t *testing.T) {
	for _, tc := range []struct{ explorer, hash, want string }{
		{"https://scan.example/", testTxHash, "https://scan.example/tx/" + testTxHash},
		{"https://scan.example", "", ""},
		{"https://scan.example", "0x12/../evil", ""},
		{"", testTxHash, ""},
		{"file:///etc", testTxHash, ""},
	} {
		if got := explorerTxURL(&rail0.Blockchain{ExplorerURL: tc.explorer}, tc.hash); got != tc.want {
			t.Errorf("explorerTxURL(%q, %q) = %q, want %q", tc.explorer, tc.hash, got, tc.want)
		}
	}
	if got := explorerTxURL(nil, testTxHash); got != "" {
		t.Errorf("unknown chain = %q", got)
	}
}

func TestDescribePayment(t *testing.T) {
	seedChains(t, rail0.Blockchain{ChainID: 5042002, Name: "Arc Testnet", ExplorerURL: "https://scan.example"})
	tokenCatalogMu.Lock()
	old := tokenCatalogAll
	tokenCatalogAll = []rail0.Token{{ChainID: 5042002, Address: "0xAbC", Symbol: "USDC", Decimals: 6}}
	tokenCatalogMu.Unlock()
	t.Cleanup(func() { tokenCatalogAll = old })

	decimals, hash := 6, rail0.Bytes32(testTxHash)
	rec := describeResult(&rail0.Payment{
		Rail0Id: lcRail0ID, Status: "partially_captured", ChainID: 5042002, Token: "0xabc", Decimals: &decimals,
		Amount: "1500000", CapturableAmount: "500000", RefundableAmount: "1000000",
		AuthorizationExpiry: time.Now().Add(49 * time.Hour).Unix(),
		Transactions: []rail0.Transaction{
			{Operation: "capture", Status: "confirmed", CreatedAt: "2026-12-28T10:05:00Z", TransactionHash: &hash},
			{Operation: "authorize", Status: "confirmed", CreatedAt: "2026-12-28T10:00:00Z"},
		},
	})
	for name, want := range map[string]string{
		"amount": "1.5 USDC", "capturable": "0.5 USDC", "refundable": "1 USDC", "chain": "Arc Testnet (5042002)",
		"last operation": "capture, confirmed", "explorer": "https://scan.example/tx/" + testTxHash,
		"disputed": "", "refund until": "",
	} {
		if got := field(rec, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if got := field(rec, "capture until"); !strings.Contains(got, " UTC (2 days)") {
		t.Errorf("capture until = %q, want a date and the time left", got)
	}
	if describeResult(map[string]any{"id": "x"}) != nil {
		t.Error("a result without a summary must keep its row per field")
	}
}

// The three answers the chain can give, and that a check is made only when due.
func TestWaitReporterAsksTheChainOnlyWhenLate(t *testing.T) {
	calls, receipt := 0, "null"
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Method != "eth_getTransactionReceipt" {
			t.Errorf("method = %s", req.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":` + string(req.ID) + `,"result":` + receipt + `}`))
	}))
	t.Cleanup(node.Close)
	p90 := 45
	seedChains(t, rail0.Blockchain{ChainID: 7, ExplorerURL: "https://scan.example", PublicRPCURLs: []string{node.URL},
		Settlement: rail0.BlockchainSettlement{P90Seconds: &p90}})
	hash := rail0.Bytes32(testTxHash)
	tx := &rail0.Transaction{Operation: "capture", Status: "submitted", TransactionHash: &hash}

	w := newWaitReporter(7)
	if w.nextCheck != 45*time.Second {
		t.Fatalf("first check after %s, want the chain's p90", w.nextCheck)
	}
	out := captureStderr(t, func() {
		w.follow(context.Background(), tx)
		w.follow(context.Background(), tx)
	})
	if calls != 0 || strings.Count(out, "https://scan.example/tx/"+testTxHash) != 1 {
		t.Fatalf("calls = %d, want none yet and the link once: %q", calls, out)
	}

	w.started = time.Now().Add(-50 * time.Second)
	out = captureStderr(t, func() {
		w.follow(context.Background(), tx)
		w.follow(context.Background(), tx) // not due again until twice as long
	})
	if calls != 1 || !strings.Contains(out, "has not included") {
		t.Fatalf("calls = %d, output %q", calls, out)
	}

	receipt = `{"status":"0x1","blockNumber":"0x10"}`
	w.started = time.Now().Add(-10 * time.Minute)
	out = captureStderr(t, func() {
		w.follow(context.Background(), tx)
		w.follow(context.Background(), tx)
	})
	if calls != 2 || !strings.Contains(out, "successful, in block 16") {
		t.Fatalf("calls = %d, output %q", calls, out)
	}

	receipt = `{"status":"0x0","blockNumber":"0x10"}`
	w = newWaitReporter(7)
	w.started = time.Now().Add(-time.Minute)
	if out = captureStderr(t, func() { w.follow(context.Background(), tx) }); !strings.Contains(out, "REVERTED in block 16") {
		t.Fatalf("output %q", out)
	}
}

func TestLastPayment(t *testing.T) {
	isolate(t)
	isolateTokenStore(t)
	t.Setenv("RAIL0_BASE_URL", "https://one.example")

	args := []string{"@last"}
	if err := resolveLastPayment(paymentsCaptureCmd, args); err == nil {
		t.Error("@last without a payment must be refused")
	}
	rememberPayment(lcRail0ID)
	out := captureStderr(t, func() {
		if err := resolveLastPayment(paymentsCaptureCmd, args); err != nil {
			t.Error(err)
		}
	})
	if args[0] != lcRail0ID || !strings.Contains(out, lcRail0ID) {
		t.Errorf("args = %v, stderr %q: want the real id in both", args, out)
	}
	if got := state.LastPayment("https://two.example"); got != "" {
		t.Errorf("another gateway sees %q", got)
	}

	// Only where the argument is a payment.
	args = []string{"@last"}
	if err := resolveLastPayment(balanceCmd, args); err != nil || args[0] != "@last" {
		t.Errorf("balance: args = %v, err %v", args, err)
	}
	t.Setenv("RAIL0_AGENT", "1")
	if err := resolveLastPayment(paymentsCaptureCmd, args); err == nil || args[0] != "@last" {
		t.Error("agent mode must refuse @last")
	}
}

func TestOpenTxPrintsTheExplorerPage(t *testing.T) {
	g := newRecordingGateway(t)
	seedChains(t, rail0.Blockchain{ChainID: 7, ExplorerURL: "https://scan.example"})
	g.respond = func(*http.Request) any {
		return map[string]any{"id": "p1", "rail0_id": lcRail0ID, "chain_id": 7, "transactions": []any{
			map[string]any{"operation": "authorize", "created_at": "2026-12-28T10:00:00Z", "transaction_hash": testTxHash},
			map[string]any{"operation": "capture", "created_at": "2026-12-28T10:05:00Z"}, // prepared, never sent
		}}
	}
	got, err := paymentTxURL(context.Background(), lcRail0ID)
	if err != nil || got != "https://scan.example/tx/"+testTxHash {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := paymentTxURL(context.Background(), ""); err == nil {
		t.Error("--tx without a payment must be refused")
	}
}
