package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"charm.land/huh/v2"
	"github.com/rail0/cli/internal/ui"
	"github.com/rail0/cli/internal/webhooksig"
	"github.com/spf13/cobra"
)

var (
	verifyBodyFile   string
	verifySecretFile string
	verifyTimestamp  string
	verifySignature  string
	verifyPrevious   string
	verifyAt         string
	verifyTolerance  time.Duration
)

// maxWebhookBody bounds what is read as a delivery's body.
const maxWebhookBody = 5 << 20

// webhookVerification is the report of 'webhooks verify'.
type webhookVerification struct {
	Valid bool `json:"valid"`
	// Signature is "current", "previous" (made with the secret in use before a rotation)
	// or "none".
	Signature string `json:"signature"`
	// Timestamp is "ok", "too_old", "in_future" or "not_checked" (--tolerance 0).
	Timestamp  string `json:"timestamp"`
	SignedAt   string `json:"signed_at"`
	AgeSeconds int64  `json:"age_seconds"`
	// Problems are sentences, one per thing to fix; empty for a valid delivery.
	Problems []string `json:"problems"`
}

var webhooksVerifyCmd = &cobra.Command{
	Use:   "verify",
	Short: "Check a received delivery's signature, and say what is wrong when it fails",
	Long: `Check a delivery your endpoint received, on this machine: nothing is sent anywhere and
no login is needed. Pass the body exactly as it arrived and the values of the
X-Rail0-Timestamp and X-Rail0-Signature headers.

When the check fails it says what is wrong as far as can be told:

  the body       it was changed after it was signed: a line break added, or JSON parsed
                 and written again (verify the RAW body, before parsing it)
  the date       the timestamp is outside the tolerance, 5 minutes either way unless
                 --tolerance says otherwise
  the secret     nothing else explains the mismatch, so it is most likely another
                 webhook's secret, or one that has been rotated

For a delivery saved earlier, pass the time you received it with --at: the date is
compared with now otherwise. --tolerance 0 skips the date.

The secret is read from --secret-file (a path, or - for stdin) or asked for without
showing it. It is never a flag's value, which other programs on the machine can read.

Exits 0 when the delivery is valid, 1 when it is not, after printing the report.`,
	Example: `  rail0 webhooks verify --body body.json --timestamp 1770000000 --signature 5f2c… --secret-file secret.txt
  rail0 webhooks verify --body body.json --timestamp 1770000000 --signature 5f2c… --at 2026-02-02T02:40:05Z`,
	Args: cobra.NoArgs,
	RunE: func(_ *cobra.Command, _ []string) error {
		signed, err := strconv.ParseInt(strings.TrimSpace(verifyTimestamp), 10, 64)
		if err != nil || signed <= 0 {
			return usagef("--timestamp is the X-Rail0-Timestamp header, in Unix seconds, e.g. 1770000000 (got %q)", verifyTimestamp)
		}
		if verifyTolerance < 0 {
			return usagef("--tolerance cannot be negative")
		}
		received := time.Now()
		if verifyAt != "" {
			if received, err = time.Parse(time.RFC3339, verifyAt); err != nil {
				return usagef("--at must be an ISO-8601 time, e.g. 2026-02-02T02:40:05Z (got %q)", verifyAt)
			}
		}
		if verifyBodyFile == "-" && verifySecretFile == "-" {
			return newUsageError("flag_conflict", "--body and --secret-file cannot both read stdin")
		}
		body, err := readFlagFile("--body", verifyBodyFile, maxWebhookBody)
		if err != nil {
			return err
		}
		secret, err := readWebhookSecret(verifySecretFile)
		if err != nil {
			return err
		}
		report := verifyWebhook(secret, strings.TrimSpace(verifyTimestamp), body, verifySignature, verifyPrevious,
			time.Unix(signed, 0), received, verifyTolerance)

		var invalid error
		if !report.Valid {
			invalid = errors.New("the delivery is not valid: " + strings.Join(report.Problems, "; "))
		}
		if err := ui.RunAPI(func() (any, error) {
			if invalid != nil && agentMode() {
				return nil, &reportError{err: invalid, report: report}
			}
			return report, nil
		}); err != nil {
			return err
		}
		return invalid
	},
}

// verifyWebhook is the check itself, on values already read.
func verifyWebhook(secret, timestamp string, body []byte, signature, previous string,
	signed, received time.Time, tolerance time.Duration,
) *webhookVerification {
	res := webhooksig.Check(secret, timestamp, body, signature, previous)
	age := received.Sub(signed)
	r := &webhookVerification{
		Signature: string(res.Match), Timestamp: "ok", Problems: []string{},
		SignedAt: signed.UTC().Format(time.RFC3339), AgeSeconds: int64(age.Seconds()),
	}
	switch {
	case res.Match != webhooksig.None:
	case res.BodyChange != "":
		r.Problems = append(r.Problems, "the body is not the one that was signed: "+res.BodyChange+
			" (the secret is right; verify the raw body, before parsing it)")
	case !json.Valid(body):
		r.Problems = append(r.Problems, "the body is not complete JSON, so it is not the one that was signed")
	default:
		r.Problems = append(r.Problems, "the signature does not match: most likely the secret is another webhook's or has been "+
			"rotated, unless the body, the timestamp or the signature was not copied exactly")
	}
	switch {
	case tolerance == 0:
		r.Timestamp = "not_checked"
	case age > tolerance:
		r.Timestamp = "too_old"
		r.Problems = append(r.Problems, fmt.Sprintf(
			"the date is too old: signed %s before it was received, over the %s allowed (for a delivery saved earlier, pass --at)",
			age.Truncate(time.Second), tolerance))
	case age < -tolerance:
		r.Timestamp = "in_future"
		r.Problems = append(r.Problems, fmt.Sprintf(
			"the date is %s in the future, over the %s allowed: check the clock of the machine that received it",
			(-age).Truncate(time.Second), tolerance))
	}
	r.Valid = len(r.Problems) == 0
	return r
}

// readFlagFile reads the file a flag names, "-" being stdin, up to limit bytes.
func readFlagFile(flag, path string, limit int64) ([]byte, error) {
	var in io.Reader = os.Stdin
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return nil, usageWrap(err, "cannot read %s: %v", flag, err)
		}
		defer func() { _ = f.Close() }()
		in = f
	}
	b, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil {
		return nil, usageWrap(err, "cannot read %s: %v", flag, err)
	}
	if int64(len(b)) > limit {
		return nil, usagef("%s is larger than %d bytes", flag, limit)
	}
	return b, nil
}

// readWebhookSecret reads the shared secret from its file, or asks for it hidden. The
// spaces and line breaks around it are dropped: an editor adds them, a secret has none.
func readWebhookSecret(path string) (string, error) {
	var raw string
	switch {
	case path != "":
		b, err := readFlagFile("--secret-file", path, 64<<10)
		if err != nil {
			return "", err
		}
		raw = string(b)
	case interactive():
		err := huh.NewInput().Title("Shared secret (hidden)").EchoMode(huh.EchoModePassword).Value(&raw).Run()
		if errors.Is(err, huh.ErrUserAborted) {
			return "", ErrAborted
		}
		if err != nil {
			return "", err
		}
	default:
		return "", usagef("no secret: pass --secret-file <path> (or - for stdin)")
	}
	if raw = strings.TrimSpace(raw); raw == "" {
		return "", usagef("the secret is empty")
	}
	return raw, nil
}

func init() {
	f := webhooksVerifyCmd.Flags()
	f.StringVar(&verifyBodyFile, "body", "", "File holding the raw body as received (- for stdin)")
	f.StringVar(&verifyTimestamp, "timestamp", "", "The X-Rail0-Timestamp header")
	f.StringVar(&verifySignature, "signature", "", "The X-Rail0-Signature header")
	f.StringVar(&verifyPrevious, "signature-previous", "", "The X-Rail0-Signature-Previous header, sent for a while after a rotation")
	f.StringVar(&verifySecretFile, "secret-file", "", "File holding the webhook's shared secret (- for stdin); asked for when omitted")
	f.StringVar(&verifyAt, "at", "", "When the delivery was received, ISO-8601 (default: now)")
	f.DurationVar(&verifyTolerance, "tolerance", 5*time.Minute, "How far the timestamp may be from the time received; 0 skips the check")
	for _, name := range []string{"body", "timestamp", "signature"} {
		_ = webhooksVerifyCmd.MarkFlagRequired(name)
	}
	webhooksCmd.AddCommand(webhooksVerifyCmd)
}
