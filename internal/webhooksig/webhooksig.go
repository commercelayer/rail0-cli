// Package webhooksig checks the signature of a webhook delivery the way a receiver must:
// HMAC-SHA256, in hex, over "<timestamp>.<raw body>" with the webhook's shared secret. It
// is local arithmetic, no request is made.
//
// A failed HMAC does not say which input is wrong, so Check also tries the ways a body is
// usually altered between the wire and a file. When one of them verifies, the secret is
// proven right and the body is the culprit.
package webhooksig

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

// Sign is the signature the gateway puts on a delivery.
func Sign(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "."))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// Match is which signature of the delivery the secret verifies.
type Match string

const (
	Current  Match = "current"  // X-Rail0-Signature
	Previous Match = "previous" // X-Rail0-Signature-Previous: the secret was rotated since
	None     Match = "none"
)

// Result is what Check found.
type Result struct {
	Match Match
	// BodyChange says how the body differs from the one that was signed, when undoing that
	// change verifies. Match is then None: a receiver given this body rejects it.
	BodyChange string
}

// Check verifies body against the signature and, when given, the previous one.
func Check(secret, timestamp string, body []byte, signature, previous string) Result {
	if m := match(secret, timestamp, body, signature, previous); m != None {
		return Result{Match: m}
	}
	for _, v := range variants(body) {
		if !bytes.Equal(v.body, body) && match(secret, timestamp, v.body, signature, previous) != None {
			return Result{Match: None, BodyChange: v.change}
		}
	}
	return Result{Match: None}
}

func match(secret, timestamp string, body []byte, signature, previous string) Match {
	want := []byte(Sign(secret, timestamp, body))
	if equal(want, signature) {
		return Current
	}
	if previous != "" && equal(want, previous) {
		return Previous
	}
	return None
}

func equal(want []byte, got string) bool {
	return hmac.Equal(want, []byte(strings.ToLower(strings.TrimSpace(got))))
}

type variant struct {
	change string
	body   []byte
}

// variants undoes the usual changes, the smallest first.
func variants(body []byte) []variant {
	out := []variant{
		{"a line break was added at the end", bytes.TrimRight(body, "\r\n")},
		{"its line breaks were changed to CRLF", bytes.ReplaceAll(body, []byte("\r\n"), []byte("\n"))},
		{"a byte-order mark was added at the start", bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))},
	}
	var compact bytes.Buffer
	if json.Compact(&compact, body) == nil {
		out = append(out, variant{"it was parsed and written again with other spacing", compact.Bytes()})
	}
	return out
}
