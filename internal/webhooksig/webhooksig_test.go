package webhooksig

import (
	"strings"
	"testing"
)

const (
	secret = "whsec_test"
	ts     = "1770000000"
	body   = `{"id":"ev-1","topic":"payments.captured"}`
	// printf '%s' '1770000000.{"id":"ev-1","topic":"payments.captured"}' | openssl dgst -sha256 -hmac whsec_test
	known = "60d357c0a2eb552a40816ce6ef2b0036be817a3e85286b46198bd0ff3793d3d1"
)

func TestSignMatchesOpenSSL(t *testing.T) {
	if got := Sign(secret, ts, []byte(body)); got != known {
		t.Errorf("Sign = %s, want %s", got, known)
	}
}

func TestCheck(t *testing.T) {
	old := Sign("whsec_old", ts, []byte(body))
	for name, tc := range map[string]struct {
		secret, body, previous string
		match                  Match
		change                 string
	}{
		"right":                  {secret, body, "", Current, ""},
		"secret before rotation": {"whsec_old", body, old, Previous, ""},
		"another secret":         {"nope", body, old, None, ""},
		"trailing newline":       {secret, body + "\n", "", None, "line break"},
		"pretty printed":         {secret, "{\n  \"id\": \"ev-1\",\n  \"topic\": \"payments.captured\"\n}", "", None, "parsed and written again"},
		"another body":           {secret, `{"id":"ev-2"}`, "", None, ""},
	} {
		got := Check(tc.secret, ts, []byte(tc.body), strings.ToUpper(known), tc.previous)
		if got.Match != tc.match || !strings.Contains(got.BodyChange, tc.change) || (tc.change == "") != (got.BodyChange == "") {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
