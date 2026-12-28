package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	rail0 "github.com/commercelayer/rail0-go"
	"github.com/rail0/cli/internal/ui"
)

// 'events list --follow': the feed as it happens, like tail -f. It polls the same cursor
// the plain list does, so it misses nothing and repeats nothing while it runs.

// eventsFollowInterval is the pause after a page that was the last one. An event is
// readable about two seconds after it happens, so asking much more often buys nothing.
const eventsFollowInterval = 5 * time.Second

// eventsFollowMaxPause bounds the pause after repeated failures.
const eventsFollowMaxPause = time.Minute

// eventsFollowMargin starts the feed slightly in the past, so a clock a little ahead of
// the gateway's does not hide the first events.
const eventsFollowMargin = 5 * time.Second

type listEvents func(ctx context.Context, p ...rail0.ListEventsParams) (*rail0.PaginatedResponse[rail0.Event], error)

// followEvents prints events until ctx ends, and returns the id of the last one printed.
// An interruption is not an error. A read that fails for a passing reason (no answer, a
// 5xx, a 429) is reported and tried again, more and more slowly; any other failure ends it.
func followEvents(ctx context.Context, list listEvents, params rail0.ListEventsParams, interval time.Duration,
	emit func(rail0.Event) error,
) (last string, err error) {
	last = params.After
	pause := interval
	for {
		resp, err := list(ctx, params)
		switch {
		case ctx.Err() != nil:
			return last, nil
		case err != nil:
			if !transientPollError(err) {
				return last, err
			}
			pause = min(pause*2, eventsFollowMaxPause)
			var apiErr *rail0.APIError
			if errors.As(err, &apiErr) && apiErr.Status == http.StatusTooManyRequests {
				pause = max(pause, apiErr.RetryAfter)
			}
			fmt.Fprintf(os.Stderr, "could not read the events (%v) — trying again in %s\n", err, pause)
		default:
			pause = interval
			for _, ev := range resp.Data {
				if err := emit(ev); err != nil {
					return last, err
				}
				last = ev.ID
			}
			if len(resp.Data) > 0 {
				// From here the cursor alone says where the feed is.
				params.After, params.Since = last, ""
				if resp.Meta.NextCursor != "" {
					continue // more are waiting: ask at once
				}
			}
		}
		select {
		case <-ctx.Done():
			return last, nil
		case <-time.After(pause):
		}
	}
}

// runEventsFollow is the command: what to start from, how to print, how to stop.
func runEventsFollow(params rail0.ListEventsParams) error {
	if params.After == "" && params.Since == "" {
		params.Since = time.Now().Add(-eventsFollowMargin).UTC().Format(time.RFC3339)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if !ui.IsQuiet() {
		fmt.Fprintln(os.Stderr, "Following events — Ctrl-C to stop")
	}
	last, err := followEvents(ctx, newReadClient().Events.List, params, eventsFollowInterval, printEvent)
	if last != "" && !ui.IsQuiet() {
		fmt.Fprintf(os.Stderr, "\nTo go on from here: rail0 events list --follow --after %s\n", last)
	}
	return err
}

// printEvent prints one event on one line: the id under --quiet, the whole event as JSON
// off a terminal or with --json, and for a person the columns of the plain list.
func printEvent(ev rail0.Event) error {
	switch {
	case ui.IsQuiet():
		fmt.Println(ev.ID)
		return nil
	case ui.IsMachineOutput():
		return ui.PrintJSONLine(ev)
	}
	about := ""
	for _, subject := range []any{ev.Payment, ev.Payout, ev.PayoutDestination} {
		if m, ok := subject.(map[string]any); ok {
			about = str(m, "id")
			break
		}
	}
	fmt.Printf("%s  %-36s  %-28s  %s\n", ui.ShortTimeSeconds(ev.EmittedAt), ev.ID, ev.Topic, about)
	return nil
}
