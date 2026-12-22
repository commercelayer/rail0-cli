package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rail0/cli/internal/ui"
)

func resetEventsFlags() {
	eventsAfter, eventsSince, eventsTopics, eventsPerPage = "", "", nil, 0
}

func TestEventsListSendsItsFilters(t *testing.T) {
	g := newRecordingGateway(t)
	t.Cleanup(resetEventsFlags)

	run(t, eventsListCmd)
	if q := g.last(t, http.MethodGet, "/events").query; len(q) != 0 {
		t.Errorf("query = %v, want none without flags", q)
	}

	eventsAfter, eventsSince = "ev-1", "2026-12-01T00:00:00Z"
	eventsTopics, eventsPerPage = []string{"payments.captured", "payments.refunded"}, 50
	run(t, eventsListCmd)
	q := g.last(t, http.MethodGet, "/events").query
	for key, want := range map[string]string{
		"after": "ev-1", "since": "2026-12-01T00:00:00Z",
		"topic": "payments.captured,payments.refunded", "per_page": "50",
	} {
		if q.Get(key) != want {
			t.Errorf("%s = %q, want %q", key, q.Get(key), want)
		}
	}
}

// An agent polls on the page: whether more is waiting and the cursor that fetches it, and
// no total, since the gateway counts none.
func TestEventsListReportsTheCursor(t *testing.T) {
	newRecordingGateway(t) // seeds the session
	cursor := "ev-2"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if cursor != "" {
			w.Header().Set("x-next-cursor", cursor)
		}
		_, _ = w.Write([]byte(`[{"id":"ev-2","topic":"payments.captured","emitted_at":"2026-12-01T00:00:00Z"}]`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("RAIL0_BASE_URL", srv.URL)
	ui.SetAgent(true)
	t.Cleanup(func() { ui.SetAgent(false) })

	page := func() map[string]any {
		var out struct {
			Data []map[string]any `json:"data"`
			Page map[string]any   `json:"page"`
		}
		text := captureStdout(t, func() {
			if err := eventsListCmd.RunE(eventsListCmd, nil); err != nil {
				t.Fatal(err)
			}
		})
		if err := json.Unmarshal([]byte(text), &out); err != nil || len(out.Data) != 1 {
			t.Fatalf("got %s (%v)", text, err)
		}
		return out.Page
	}
	if p := page(); len(p) != 2 || p["has_more"] != true || p["next_cursor"] != "ev-2" {
		t.Errorf("page = %v, want has_more and next_cursor alone", p)
	}
	cursor = ""
	if p := page(); len(p) != 1 || p["has_more"] != false {
		t.Errorf("last page = %v, want has_more false alone", p)
	}
}
