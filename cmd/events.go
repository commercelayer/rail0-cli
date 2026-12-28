package cmd

import (
	"context"

	rail0 "github.com/commercelayer/rail0-go"
	"github.com/rail0/cli/internal/ui"
	"github.com/spf13/cobra"
)

// The account's event feed (GET /events): the webhook events, to be polled instead of
// received. Cursor-paged and uncounted, so it takes --after rather than --page.

var (
	eventsAfter   string
	eventsSince   string
	eventsTopics  []string
	eventsPerPage int
	eventsFollow  bool
)

var eventsCmd = &cobra.Command{
	Use:   "events",
	Short: "Read the account's events: what the webhooks announce, as a list to poll",
	Long: `Read the events of the signed-in account: the same events, with the same ids and
bodies, that a webhook delivers, whether or not a webhook subscribes to them.

For an integration with no public endpoint, or to read what a webhook missed.`,
}

var eventsListCmd = &cobra.Command{
	Use:   "list",
	Short: "List the account's events, oldest first, after the last one seen",
	Long: `List the events of the signed-in account, OLDEST FIRST, one page at a time.

To poll, keep the id of the last event you handled and pass it as --after. When a page
is not the last, ask again at once with the id it ends on; when it is, ask again later
with the same --after. An event keeps its id in every webhook delivery of it, so a
receiver that uses both can deduplicate.

Without --after the list starts from the oldest event kept, or from --since. Events are
kept 30 days and appear about two seconds after they happen.

--follow keeps running and prints each event as it happens, one per line, until Ctrl-C.
It starts from now unless --after or --since says otherwise, and on the way out prints the
--after that goes on from there. Piped or with --json each line is one event as JSON. Not
in agent mode, where a command prints one result and ends: poll with --after.

Requires a login ('rail0 auth login') by a wallet that belongs to an account.`,
	Example: `  rail0 events list --since 2026-12-01T00:00:00Z --pretty
  rail0 events list --after 01a0f3c2-…                      # what came after it
  rail0 events list --topic payments.captured,payments.refunded --per-page 100
  rail0 events list --follow                                # as they happen
  rail0 events list --follow --json | jq -r .topic`,
	Args: cobra.NoArgs,
	RunE: func(_ *cobra.Command, _ []string) error {
		if eventsFollow {
			if agentMode() {
				return newUsageError("unavailable_in_agent_mode",
					"--follow never ends, so it is not available in agent mode: poll with 'rail0 events list --after <id>'")
			}
			return runEventsFollow(rail0.ListEventsParams{
				After: eventsAfter, Since: eventsSince, Topics: eventsTopics, PerPage: eventsPerPage,
			})
		}
		return ui.RunAPI(func() (any, error) {
			resp, err := newReadClient().Events.List(context.Background(), rail0.ListEventsParams{
				After: eventsAfter, Since: eventsSince, Topics: eventsTopics, PerPage: eventsPerPage,
			})
			if err != nil {
				return nil, err
			}
			return ui.Paged{Items: table(resp.Data, eventColumns), Page: ui.PageInfo{
				Uncounted: true, HasMore: resp.Meta.NextCursor != "", NextCursor: resp.Meta.NextCursor,
			}}, nil
		})
	},
}

func init() {
	f := eventsListCmd.Flags()
	f.StringVar(&eventsAfter, "after", "", "Id of the last event already handled: the page starts right after it")
	f.StringVar(&eventsSince, "since", "", "Only events recorded at/after this ISO-8601 time (for a first call)")
	f.StringSliceVarP(&eventsTopics, "topic", "t", nil, "Only these event topics; repeat or separate with commas")
	f.IntVar(&eventsPerPage, "per-page", 0, "Events per page (at most 100)")
	f.BoolVarP(&eventsFollow, "follow", "f", false, "Keep running and print each event as it happens, until Ctrl-C")
	_ = eventsListCmd.RegisterFlagCompletionFunc("topic", fixedListCompletions(webhookTopics...))

	eventsCmd.AddCommand(eventsListCmd)
}
