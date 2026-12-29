package cmd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	rail0 "github.com/commercelayer/rail0-go"
	"github.com/rail0/cli/internal/token"
)

// doctorNode is a JSON-RPC node that serves chain 7 and answers one balance for everyone.
func doctorNode(t *testing.T, balance string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		result := `"0x7"`
		if req.Method == "eth_getBalance" {
			result = `"` + balance + `"`
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":` + string(req.ID) + `,"result":` + result + `}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func doctorCatalog(t *testing.T, urls ...string) {
	t.Helper()
	old, oldErr := chainCatalogList, chainCatalogErr
	chainCatalogOnce.Do(func() {})
	chainCatalogErr = nil
	chainCatalogList = []rail0.Blockchain{{ChainID: 7, Name: "Seven", Slug: "seven", NativeSymbol: "SVN", PublicRPCURLs: urls}}
	t.Cleanup(func() { chainCatalogList, chainCatalogErr = old, oldErr })
}

func statuses(r *doctorReport) map[string]string {
	out := map[string]string{}
	for _, c := range r.Checks {
		out[c.Name] = c.Status
		if (c.Status == checkError || c.Status == checkWarning) && c.Remedy == "" {
			out[c.Name] += " without a remedy"
		}
	}
	return out
}

func healthyGateway(t *testing.T) *operatorGateway {
	g := newOperatorGateway(t)
	t.Setenv("RAIL0_PRIVATE_KEY", "")
	g.respond = func(r *http.Request) (int, any) {
		switch r.URL.Path {
		case "/health":
			return 200, map[string]any{"status": "ok", "api_version": "1.3.0"}
		case "/admin/health", "/admin/rpc_health":
			return 200, map[string]any{"status": "ok"}
		}
		if strings.Contains(r.URL.Path, "payment_methods") {
			return 200, []any{map[string]any{"address": "0x1", "active": true, "tokens": []any{map[string]any{}}}}
		}
		return 0, nil
	}
	return g
}

func TestDoctorAllGood(t *testing.T) {
	healthyGateway(t)
	doctorCatalog(t, doctorNode(t, "0xde0b6b3a7640000"))
	r, err := runDoctor(context.Background(), "", 7)
	if err != nil || r.Status != checkOK {
		t.Fatalf("%+v, %v", r, err)
	}
	for name, status := range statuses(r) {
		if want := map[bool]string{true: checkSkipped, false: checkOK}[name == "key"]; status != want {
			t.Errorf("%s = %s, want %s", name, status, want)
		}
	}
}

func TestDoctorNamesEachProblem(t *testing.T) {
	g := healthyGateway(t)
	ok := g.respond
	g.respond = func(r *http.Request) (int, any) {
		switch {
		case r.URL.Path == "/admin/health":
			return 200, map[string]any{"status": "degraded", "checks": map[string]any{"queue": map[string]any{"status": "degraded"}}}
		case strings.Contains(r.URL.Path, "payment_methods"):
			return 200, []any{}
		}
		return ok(r)
	}
	doctorCatalog(t, doctorNode(t, "0x0"), "http://127.0.0.1:1/secret-key")
	r, err := runDoctor(context.Background(), "@no-such-key", 7)
	if err != nil {
		t.Fatal(err)
	}
	got := statuses(r)
	for name, want := range map[string]string{
		"gateway": checkOK, "session": checkOK, "diagnostics": checkWarning, "key": checkError,
		"wallet": checkWarning, "rpc": checkWarning, "gas": checkWarning,
	} {
		if got[name] != want {
			t.Errorf("%s = %q, want %q", name, got[name], want)
		}
	}
	b, _ := json.Marshal(r)
	if r.Status != checkError || strings.Contains(string(b), "secret-key") {
		t.Errorf("status %s, report %s", r.Status, b)
	}
}

// A session that is not an operator's gets no report at all; a missing one is a finding.
func TestDoctorIsForOperators(t *testing.T) {
	g := healthyGateway(t)
	doctorCatalog(t, doctorNode(t, "0x1"))
	ok := g.respond
	g.respond = func(r *http.Request) (int, any) {
		if strings.HasPrefix(r.URL.Path, "/admin/") {
			return 403, map[string]any{"error": "forbidden"}
		}
		return ok(r)
	}
	if out, err := runE(t, adminDoctorCmd); err == nil || exitCode(err) != 4 || out != "" {
		t.Errorf("out %q, err %v: want a refusal and no report", out, err)
	}

	if err := token.Delete(resolveBaseURL()); err != nil {
		t.Fatal(err)
	}
	before := len(g.requests())
	r, err := runDoctor(context.Background(), "", 7)
	if err != nil {
		t.Fatal(err)
	}
	if got := statuses(r); got["session"] != checkError || got["diagnostics"] != checkSkipped || got["rpc"] != checkOK {
		t.Errorf("%v", got)
	}
	for _, req := range g.requests()[before:] {
		if strings.HasPrefix(req.path, "/admin") || req.method != http.MethodGet {
			t.Errorf("sent %s %s", req.method, req.path)
		}
	}
}

func TestDoctorGatewayDown(t *testing.T) {
	g := healthyGateway(t)
	g.respond = func(*http.Request) (int, any) { return 503, map[string]any{"status": "error", "db": "down"} }
	r, err := runDoctor(context.Background(), "", 7)
	if err != nil {
		t.Fatal(err)
	}
	if got := statuses(r); got["gateway"] != checkError || got["rpc"] != checkSkipped || got["session"] != checkWarning {
		t.Errorf("%v", got)
	}
}
