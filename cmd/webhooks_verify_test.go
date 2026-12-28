package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	rail0 "github.com/commercelayer/rail0-go"
	"github.com/rail0/cli/internal/webhooksig"
)

func TestVerifyWebhookNamesTheProblem(t *testing.T) {
	const secret, ts, body = "s3cret", "1770000000", `{"id":"ev-1"}`
	signed := time.Unix(1770000000, 0)
	sig := webhooksig.Sign(secret, ts, []byte(body))
	for name, tc := range map[string]struct {
		secret, body  string
		received      time.Time
		tolerance     time.Duration
		valid         bool
		timestamp     string
		problem       string
		problemsCount int
	}{
		"valid":        {secret, body, signed.Add(time.Second), 5 * time.Minute, true, "ok", "", 0},
		"wrong secret": {"other", body, signed, 5 * time.Minute, false, "ok", "most likely the secret", 1},
		"changed body": {secret, body + "\n", signed, 5 * time.Minute, false, "ok", "the secret is right", 1},
		"cut body":     {secret, `{"id":"ev`, signed, 5 * time.Minute, false, "ok", "not complete JSON", 1},
		"old":          {secret, body, signed.Add(time.Hour), 5 * time.Minute, false, "too_old", "too old", 1},
		"future":       {secret, body, signed.Add(-time.Hour), 5 * time.Minute, false, "in_future", "in the future", 1},
		"date skipped": {secret, body, signed.Add(time.Hour), 0, true, "not_checked", "", 0},
		"two problems": {"other", body, signed.Add(time.Hour), 5 * time.Minute, false, "too_old", "most likely the secret", 2},
	} {
		r := verifyWebhook(tc.secret, ts, []byte(tc.body), sig, "", signed, tc.received, tc.tolerance)
		if r.Valid != tc.valid || r.Timestamp != tc.timestamp || len(r.Problems) != tc.problemsCount ||
			!strings.Contains(strings.Join(r.Problems, " "), tc.problem) {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

func TestWebhooksVerifyCommand(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	verifyBodyFile, verifySecretFile = write("body", `{"id":"ev-1"}`), write("secret", "s3cret\n")
	verifyTimestamp, verifyAt = "1770000000", "2026-02-02T02:40:05Z"
	verifySignature, verifyTolerance = webhooksig.Sign("s3cret", "1770000000", []byte(`{"id":"ev-1"}`)), 5*time.Minute
	t.Cleanup(func() {
		verifyBodyFile, verifySecretFile, verifyTimestamp, verifySignature, verifyAt = "", "", "", "", ""
	})

	out := captureStdout(t, func() {
		if err := webhooksVerifyCmd.RunE(webhooksVerifyCmd, nil); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(out, `"valid": true`) || strings.Contains(out, "s3cret") {
		t.Errorf("got %s", out)
	}

	verifySignature = strings.Repeat("0", 64)
	out = captureStdout(t, func() {
		if err := webhooksVerifyCmd.RunE(webhooksVerifyCmd, nil); err == nil || exitCode(err) != 1 {
			t.Errorf("err = %v, want exit 1", err)
		}
	})
	if !strings.Contains(out, `"valid": false`) {
		t.Errorf("the report must be printed on failure too: %s", out)
	}

	verifyTimestamp = "yesterday"
	if err := webhooksVerifyCmd.RunE(webhooksVerifyCmd, nil); err == nil || exitCode(err) != ExitCodeUsage {
		t.Errorf("err = %v, want a usage error", err)
	}
}

func TestFollowEvents(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	page := func(cursor string, ids ...string) *rail0.PaginatedResponse[rail0.Event] {
		r := &rail0.PaginatedResponse[rail0.Event]{}
		for _, id := range ids {
			r.Data = append(r.Data, rail0.Event{ID: id})
		}
		r.Meta.NextCursor = cursor
		return r
	}
	var asked []rail0.ListEventsParams
	list := func(_ context.Context, p ...rail0.ListEventsParams) (*rail0.PaginatedResponse[rail0.Event], error) {
		asked = append(asked, p...)
		switch len(asked) {
		case 1:
			return page(""), nil // nothing yet
		case 2:
			return page("2", "1", "2"), nil // more waiting
		case 3:
			return nil, &rail0.APIError{Status: 502}
		case 4:
			return page("", "3"), nil
		}
		cancel()
		return page(""), nil
	}
	var got []string
	var last string
	var err error
	_ = captureStderr(t, func() {
		last, err = followEvents(ctx, list, rail0.ListEventsParams{Since: "s", PerPage: 50}, time.Millisecond,
			func(ev rail0.Event) error { got = append(got, ev.ID); return nil })
	})
	if err != nil || last != "3" || strings.Join(got, ",") != "1,2,3" {
		t.Fatalf("last %q, events %v, err %v", last, got, err)
	}
	for i, want := range []rail0.ListEventsParams{
		{Since: "s", PerPage: 50}, {Since: "s", PerPage: 50}, {After: "2", PerPage: 50}, {After: "2", PerPage: 50}, {After: "3", PerPage: 50},
	} {
		if asked[i].After != want.After || asked[i].Since != want.Since || asked[i].PerPage != want.PerPage {
			t.Errorf("request %d = %+v, want %+v", i, asked[i], want)
		}
	}

	// A refusal is final: an ended session must not be polled forever.
	_, err = followEvents(context.Background(), func(context.Context, ...rail0.ListEventsParams) (*rail0.PaginatedResponse[rail0.Event], error) {
		return nil, &rail0.APIError{Status: 401}
	}, rail0.ListEventsParams{}, time.Millisecond, func(rail0.Event) error { return nil })
	if err == nil {
		t.Error("a 401 must end the follow")
	}
}
