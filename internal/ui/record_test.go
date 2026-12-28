package ui

import (
	"strings"
	"testing"
)

func TestPrintPrettyUsesTheDescriber(t *testing.T) {
	SetDescriber(func(v any) *Record {
		if v != "it" {
			return nil
		}
		return &Record{Fields: []RecordField{
			{Name: "status", Value: "captured", Status: true},
			{Name: "empty"},
			{Name: "description", Value: "a\x1b]0;b\nc"},
		}}
	})
	t.Cleanup(func() { SetDescriber(nil) })

	out := captureStdout(t, func() { _ = printPretty("it", nil) })
	if !strings.Contains(out, "captured") || strings.Contains(out, "empty") {
		t.Errorf("got %q", out)
	}
	if strings.Contains(out, "\x1b]0;") || strings.Contains(out, "b\nc") {
		t.Errorf("a control character reached the terminal: %q", out)
	}
	out = captureStdout(t, func() { _ = printPretty(map[string]any{"note": "x\x1b]0;y"}, nil) })
	if strings.Contains(out, "\x1b]0;") {
		t.Errorf("a control character reached the terminal: %q", out)
	}
	if out = captureStdout(t, func() { _ = printPretty([]any{}, nil) }); !strings.Contains(out, "nothing to show") {
		t.Errorf("empty list = %q", out)
	}
}
