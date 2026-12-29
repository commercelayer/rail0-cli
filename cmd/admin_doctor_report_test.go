package cmd

import (
	"context"
	"encoding/json"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

// plain is the report without its colours.
func plain(r *doctorReport, all bool) string {
	return regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(formatDoctor(r, all), "")
}

// troubledGateway has two failing diagnostics and one of its two RPC endpoints down.
func troubledGateway(t *testing.T) *operatorGateway {
	g := healthyGateway(t)
	ok := g.respond
	g.respond = func(r *http.Request) (int, any) {
		switch r.URL.Path {
		case "/admin/health":
			return 200, map[string]any{"status": "degraded", "checks": map[string]any{
				"sync_callbacks": map[string]any{"status": "degraded", "describes": "a long explanation", "unapplied": 3,
					"latest_at": time.Now().Add(-125 * time.Minute).UTC().Format(time.RFC3339)},
				"brand_new": map[string]any{"status": "error", "waiting": 1200000, "note": "red\x1b[31m"},
				"workers":   map[string]any{"status": "ok", "fleet": map[string]any{"processes": 1, "status": "ok"}, "since": nil},
			}}
		case "/admin/rpc_health":
			return 200, map[string]any{"status": "degraded", "chains": []any{map[string]any{
				"name": "Seven", "chain_id": 7, "status": "degraded", "endpoints": []any{
					map[string]any{"url": "https://good.example/secret-key", "status": "ok", "ok": true, "latency_ms": 45, "head": 99},
					map[string]any{"url": "https://bad.example/secret-key", "status": "error", "error": "Timeout: https://bad.example/secret-key"},
				}}}}
		}
		return ok(r)
	}
	doctorCatalog(t, doctorNode(t, "0xde0b6b3a7640000"), "http://127.0.0.1:1/secret-key")
	return g
}

func TestDoctorShowsTheFiguresOfWhatIsWrong(t *testing.T) {
	troubledGateway(t)
	r, err := runDoctor(context.Background(), "", 7)
	if err != nil {
		t.Fatal(err)
	}
	brief, full := plain(r, false), plain(r, true)
	for _, want := range []string{
		"2 of 3 checks not ok", "unapplied 3", "(2h 5m ago)", "waiting 1200000",
		"for the rows: 'rail0 admin sync-errors'",
		"bad.example", "1 of 2 public endpoints work from here", "no answer", "3 to look at, 5 ok, 1 skipped",
	} {
		if !strings.Contains(brief, want) {
			t.Errorf("the report lacks %q:\n%s", want, brief)
		}
	}
	for _, extra := range []string{"processes 1", "good.example", "45 ms, block 99"} {
		if strings.Contains(brief, extra) || !strings.Contains(full, extra) {
			t.Errorf("%q belongs to --details only:\n%s", extra, full)
		}
	}
	for _, never := range []string{"secret-key", "a long explanation", "\x1b"} {
		if strings.Contains(full, never) {
			t.Errorf("the report has %q:\n%s", never, full)
		}
	}
}

func TestDoctorDetailsInJSONOnlyWhenAsked(t *testing.T) {
	troubledGateway(t)
	run := func(args ...string) string {
		t.Helper()
		out, err := runE(t, adminDoctorCmd, args...)
		if err == nil || exitCode(err) != 1 {
			t.Fatalf("err %v: a failed check exits 1", err)
		}
		if strings.Contains(out, "secret-key") {
			t.Errorf("the report has an endpoint's key: %s", out)
		}
		return out
	}
	doctorChainID = 7
	t.Cleanup(func() { doctorChainID, doctorDetails, doctorKey = 0, false, "" })
	doctorKey = "@no-such-key"

	var before map[string]any
	if err := json.Unmarshal([]byte(run()), &before); err != nil {
		t.Fatal(err)
	}
	for _, c := range before["checks"].([]any) {
		if _, has := c.(map[string]any)["details"]; has {
			t.Errorf("details without --details: %v", c)
		}
	}
	doctorDetails = true
	if out := run(); !strings.Contains(out, `"details"`) || !strings.Contains(out, "unapplied 3") {
		t.Errorf("no details with --details: %s", out)
	}
}

func TestDoctorReportWithTheGatewayDown(t *testing.T) {
	g := healthyGateway(t)
	g.respond = func(*http.Request) (int, any) { return 503, map[string]any{"status": "error", "db": "down"} }
	r, err := runDoctor(context.Background(), "", 7)
	if err != nil {
		t.Fatal(err)
	}
	out := plain(r, true)
	for _, c := range r.Checks {
		if !strings.Contains(out, " "+c.Name+" ") {
			t.Errorf("%s is missing:\n%s", c.Name, out)
		}
	}
	if !strings.Contains(out, "✗ 1 failed") {
		t.Errorf("no total:\n%s", out)
	}
}

func TestShortAmount(t *testing.T) {
	for wei, want := range map[string]string{
		"0": "0", "1": "less than 0.000001", "51234567890123456": "0.051234",
		"1000000000000000000": "1", "279919999999999999999": "279.91",
	} {
		n, _ := new(big.Int).SetString(wei, 10)
		if got := shortAmount(n, 18); got != want {
			t.Errorf("%s = %q, want %q", wei, got, want)
		}
	}
}
