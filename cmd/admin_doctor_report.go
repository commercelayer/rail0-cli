package cmd

import (
	"encoding/json"
	"fmt"
	"math/big"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	rail0 "github.com/commercelayer/rail0-go"
	"github.com/rail0/cli/internal/ui"
)

// What 'rail0 admin doctor' shows for its checks: the figures under each one, all taken
// from answers the checks already have, and the report a person reads.

// doctorDetail is one line under a check. Status is empty for a plain fact.
type doctorDetail struct {
	Name    string `json:"name"`
	Status  string `json:"status,omitempty"`
	Message string `json:"message"`
}

func (d doctorDetail) wrong() bool { return d.Status == checkWarning || d.Status == checkError }

// describe gives the check just added its details and, for the terminal, a text shorter
// than its message ("" keeps the message).
func (r *doctorReport) describe(text string, details ...doctorDetail) {
	c := &r.Checks[len(r.Checks)-1]
	c.text, c.Details = text, details
}

// withoutDetails is the report as it is without --details, for a program.
func (r *doctorReport) withoutDetails() *doctorReport {
	out := *r
	out.Checks = make([]doctorCheck, len(r.Checks))
	for i, c := range r.Checks {
		c.Details = nil
		out.Checks[i] = c
	}
	return &out
}

func detailStatus(status string) string {
	switch status {
	case "ok":
		return checkOK
	case "error":
		return checkError
	}
	return checkWarning
}

// healthDetails is a line per check of GET /admin/health, sorted by name, with whatever
// figures it carries: read generically, like failingChecks, since the gateway adds checks
// without a release of the CLI.
func healthDetails(checks any) []doctorDetail {
	m, _ := checks.(map[string]any)
	var out []doctorDetail
	for name, v := range m {
		check, _ := v.(map[string]any)
		status, _ := check["status"].(string)
		if status == "" {
			continue
		}
		out = append(out, doctorDetail{Name: name, Status: detailStatus(status), Message: strings.Join(figures(check), ", ")})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// figures lists a health check's values as "name value". Its status and its explanation
// are left out, and so is whatever is empty.
func figures(check map[string]any) []string {
	keys := make([]string, 0, len(check))
	for k := range check {
		if k != "status" && k != "describes" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var out []string
	for _, k := range keys {
		label := strings.ReplaceAll(k, "_", " ")
		switch v := check[k].(type) {
		case nil:
		case string:
			if v != "" {
				out = append(out, label+" "+timeAgo(v))
			}
		case float64:
			out = append(out, label+" "+strconv.FormatFloat(v, 'f', -1, 64))
		case map[string]any:
			// One level down the names speak for themselves ("fleet": processes, enqueued).
			if inner := figures(v); len(inner) > 0 {
				out = append(out, strings.Join(inner, ", "))
			}
		case []any:
			if len(v) > 0 {
				b, _ := json.Marshal(v)
				out = append(out, label+" "+string(b))
			}
		default:
			out = append(out, fmt.Sprintf("%s %v", label, v))
		}
	}
	return out
}

// timeAgo renders a timestamp with how long ago it was; any other string is unchanged.
func timeAgo(s string) string {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return s
	}
	out := ui.ShortTime(s) + " UTC"
	switch d := time.Since(t); {
	case d < 0:
		return out
	case d < time.Minute:
		return out + " (just now)"
	case d >= 48*time.Hour:
		return fmt.Sprintf("%s (%dd ago)", out, int(d.Hours())/24)
	default:
		return out + " (" + humanUntil(d) + " ago)"
	}
}

// healthCommands are the commands that show what each check of the diagnostics counts.
var healthCommands = map[string]string{
	"balances":            "rail0 admin sync-errors --reason balance_divergence",
	"broadcasts":          "rail0 admin transactions --stuck unbroadcast",
	"contracts":           "rail0 admin catalog contracts",
	"external_operations": "rail0 admin sync-errors --reason external_operation",
	"indexer_intake":      "rail0 admin transactions --stuck unconfirmed",
	"payouts":             "rail0 admin payouts",
	"sync_callbacks":      "rail0 admin sync-errors",
	"webhook_queue":       "rail0 admin deliveries",
	"webhooks":            "rail0 admin webhooks --circuit open",
}

// diagnosticsRemedy names the commands for the checks that are not ok.
func diagnosticsRemedy(details []doctorDetail) string {
	remedy := "'rail0 admin health' says what each one means"
	var commands []string
	for _, d := range details {
		if command := healthCommands[d.Name]; command != "" && d.wrong() {
			commands = append(commands, "'"+command+"'")
		}
	}
	if len(commands) > 0 {
		remedy += "; for the rows: " + strings.Join(commands, ", ")
	}
	return remedy
}

// rpcHealthDetails is a line per endpoint, as the gateway sees it. Only the host is
// named: a URL can carry an API key.
func rpcHealthDetails(chains []rail0.AdminRpcHealthChain) []doctorDetail {
	var out []doctorDetail
	for _, c := range chains {
		chain := firstNonEmptyStr(c.Name, intOrEmpty(c.ChainID))
		if len(c.Endpoints) == 0 {
			if c.Status != "ok" {
				out = append(out, doctorDetail{Name: chain, Status: detailStatus(c.Status), Message: "no endpoint configured"})
			}
			continue
		}
		for _, e := range c.Endpoints {
			host := endpointHost(e.URL)
			var parts []string
			if len(chains) > 1 {
				parts = append(parts, chain)
			}
			if e.Status != "ok" {
				parts = append(parts, firstNonEmptyStr(e.Status, "not ok"))
			}
			if e.LatencyMs > 0 {
				parts = append(parts, fmt.Sprintf("%d ms", e.LatencyMs))
			}
			if e.Head > 0 {
				parts = append(parts, fmt.Sprintf("block %d", e.Head))
			}
			for _, problem := range []string{e.Error, e.TagError} {
				if problem != "" && e.URL != "" {
					parts = append(parts, strings.ReplaceAll(problem, e.URL, host))
				}
			}
			out = append(out, doctorDetail{Name: host, Status: detailStatus(e.Status), Message: strings.Join(parts, ", ")})
		}
	}
	return out
}

func endpointHost(raw string) string {
	if parsed, err := url.Parse(raw); err == nil && parsed.Host != "" {
		return parsed.Host
	}
	return "an address that is not a URL"
}

// shortAmount cuts a balance to what a person reads: two decimals, six under 1. It cuts
// and never rounds up, so it does not show more than there is.
func shortAmount(wei *big.Int, decimals int) string {
	whole, frac, _ := strings.Cut(rail0.FormatAmount(wei.String(), decimals), ".")
	places := 2
	if whole == "0" {
		places = 6
	}
	if len(frac) > places {
		frac = frac[:places]
	}
	frac = strings.TrimRight(frac, "0")
	switch {
	case frac != "":
		return whole + "." + frac
	case whole == "0" && wei.Sign() > 0:
		return "less than 0.000001"
	}
	return whole
}

// doctorGroups is the order a person reads the checks in: what the gateway is
// responsible for, then what the caller brings.
var doctorGroups = []struct {
	title  string
	checks []string
}{
	{"Gateway", []string{"gateway", "diagnostics", "gateway rpc"}},
	{"Your setup", []string{"configuration", "session", "key", "rpc", "wallet", "gas"}},
}

// formatDoctor is the report for a person. The details that are wrong are always shown,
// under their check; --details shows them all.
func formatDoctor(r *doctorReport, all bool) string {
	marks := map[string]string{
		checkOK:      ui.TrueStyle.Render("✓"),
		checkWarning: ui.NumberStyle.Render("!"),
		checkError:   ui.ErrStyle.Render("✗"),
		checkSkipped: ui.NullStyle.Render("-"),
		"":           " ",
	}
	byName := map[string]doctorCheck{}
	count := map[string]int{}
	for _, c := range r.Checks {
		byName[c.Name] = c
		count[c.Status]++
	}

	var b strings.Builder
	fmt.Fprintf(&b, "\n  %s\n", ui.Printable(strings.Join(r.subject, " · ")))
	for _, group := range doctorGroups {
		fmt.Fprintf(&b, "\n  %s\n", ui.HeaderStyle.Render(group.title))
		for _, name := range group.checks {
			c, made := byName[name]
			if !made {
				continue
			}
			fmt.Fprintf(&b, "  %s %s  %s\n", marks[c.Status], ui.LabelStyle.Render(fmt.Sprintf("%-13s", c.Name)),
				ui.Printable(firstNonEmptyStr(c.text, c.Message)))
			var shown []doctorDetail
			width := 0
			for _, d := range c.Details {
				if all || d.wrong() {
					shown = append(shown, d)
					width = max(width, len(d.Name))
				}
			}
			for _, d := range shown {
				fmt.Fprintf(&b, "      %s %s  %s\n", marks[d.Status],
					ui.LabelStyle.Render(fmt.Sprintf("%-*s", width, ui.Printable(d.Name))), ui.Printable(d.Message))
			}
			if c.Remedy != "" {
				fmt.Fprintf(&b, "      → %s\n", ui.Printable(c.Remedy))
			}
		}
	}

	var totals []string
	for _, t := range []struct{ status, text string }{
		{checkError, "%d failed"}, {checkWarning, "%d to look at"}, {checkOK, "%d ok"}, {checkSkipped, "%d skipped"},
	} {
		if n := count[t.status]; n > 0 {
			totals = append(totals, fmt.Sprintf(t.text, n))
		}
	}
	fmt.Fprintf(&b, "\n  %s %s\n\n", marks[r.Status], strings.Join(totals, ", "))
	return b.String()
}
