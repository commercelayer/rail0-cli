package ui

import (
	"fmt"
	"os"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
)

// Record is the readable view of ONE result a person looks at often enough to deserve
// better than a row per field: the few facts that matter, in the order they are read,
// already in the units a person reads. Like a Table's columns it exists in that view only;
// --json, --quiet, a pipe and agent mode print the result itself.
type Record struct {
	Fields []RecordField
}

// RecordField is one line of a Record. A field with an empty Value is not printed, so the
// caller lists everything it may show and need not test each one.
type RecordField struct {
	Name  string
	Value string
	// Status paints the value like every other status in the CLI.
	Status bool
}

// describer is what SetDescriber installed.
var describer func(v any) *Record

// SetDescriber installs the function that turns a result into its Record, or returns nil
// for a result that has none (it is then printed a row per field). One hook, rather than a
// wrapper at each call: the same payment is returned by a dozen commands.
func SetDescriber(f func(v any) *Record) { describer = f }

func describe(v any) *Record {
	if describer == nil {
		return nil
	}
	return describer(v)
}

func printRecord(r *Record) {
	width := 0
	for _, f := range r.Fields {
		if f.Value != "" {
			width = max(width, lipgloss.Width(f.Name))
		}
	}
	fmt.Println()
	for _, f := range r.Fields {
		if f.Value == "" {
			continue
		}
		key := ""
		if f.Status {
			key = "status"
		}
		fmt.Printf("%s  %s\n", LabelStyle.Render("  "+pad(f.Name, width, false)), renderPlainStr(key, f.Value))
	}
	fmt.Println()
	fmt.Fprintln(os.Stderr, NullStyle.Render("  --json has every field"))
}

// printable keeps a value on its line and out of the terminal's control: a description is
// written by the other party of a payment, and an escape sequence in it would be obeyed.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

// Printable is printable for the reports a command lays out itself.
func Printable(s string) string { return printable(s) }
