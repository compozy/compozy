package browser

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

type consoleFrame struct {
	FunctionName, URL        string
	LineNumber, ColumnNumber int
}
type consoleStack struct{ CallFrames []consoleFrame }
type exceptionDetails struct {
	Text, URL                string
	LineNumber, ColumnNumber int
	Exception                struct {
		ClassName, Description string
		Value                  json.RawMessage
	}
	StackTrace consoleStack
}

func limitBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return strings.Clone(s[:n])
}

func (ex *exceptionDetails) text() string {
	if ex.Exception.Description != "" {
		first, _, _ := strings.Cut(ex.Exception.Description, "\n    at ")
		return first
	}
	if len(ex.Exception.Value) > 0 {
		return consoleArgument(ex.Exception.Value, "")
	}
	return ex.Text
}
func (ex *exceptionDetails) message(values *RedactedValues) string {
	location := fmt.Sprintf(" at line %d, column %d", ex.LineNumber+1, ex.ColumnNumber+1)
	return limitBytes(values.Scrub(ex.text()), 1024-len(location)) + location
}
func consoleArgument(value json.RawMessage, description string) string {
	if len(value) == 0 {
		return description
	}
	var s string
	if err := json.Unmarshal(value, &s); err != nil {
		return string(value)
	}
	return s
}
func (s consoleStack) apply(e *LogEntry) {
	var stack strings.Builder
	for i, f := range s.CallFrames[:min(len(s.CallFrames), 10)] {
		if i == 0 && e.URL == "" {
			e.URL = f.URL
			e.Line = f.LineNumber + 1
			e.Column = f.ColumnNumber + 1
		}
		if i > 0 {
			stack.WriteByte('\n')
		}
		fmt.Fprintf(&stack, "at %s (%s:%d:%d)", f.FunctionName, f.URL, f.LineNumber+1, f.ColumnNumber+1)
	}
	e.Stack = stack.String()
}

func (t *liveTab) consoleEvent(event CDPEvent) error {
	var p struct {
		Type      string
		Timestamp float64
		Args      []struct {
			Value       json.RawMessage
			Description string
		}
		StackTrace       consoleStack
		ExceptionDetails exceptionDetails
		Entry            struct {
			Level, Source, Category, Text, URL string
			NetworkRequestID                   string
			Timestamp                          float64
			LineNumber                         *int
			StackTrace                         consoleStack
		}
	}
	if err := json.Unmarshal(event.Params, &p); err != nil {
		return err
	}
	e := LogEntry{Kind: logConsole, Level: eventError}
	switch event.Method {
	case "Runtime.consoleAPICalled":
		e.Level = p.Type
		parts := make([]string, 0, len(p.Args))
		for _, arg := range p.Args {
			parts = append(parts, consoleArgument(arg.Value, arg.Description))
		}
		e.Text = strings.Join(parts, " ")
		p.StackTrace.apply(&e)
	case "Runtime.exceptionThrown":
		ex := p.ExceptionDetails
		e.Source = "exception"
		if strings.Contains(ex.Text, "(in promise)") {
			e.Source = "rejection"
		}
		e.Text = ex.text()
		e.URL, e.Line, e.Column = ex.URL, ex.LineNumber+1, ex.ColumnNumber+1
		ex.StackTrace.apply(&e)
	case "Log.entryAdded":
		entry := p.Entry
		p.Timestamp = entry.Timestamp
		// Blink tags both the policy error and the failed resource as CORS.
		// The request ID identifies the failure already recorded by the Network domain.
		if entry.Category == "cors" && (entry.Source != logNetwork || entry.NetworkRequestID == "") {
			entry.Source = "security"
		}
		if entry.Level != eventError || entry.Source == logNetwork {
			return nil
		}
		switch entry.Source {
		case "security", "javascript", "deprecation":
			e.Source = entry.Source
		default:
			e.Source = "other"
		}
		e.Text, e.URL = entry.Text, entry.URL
		if entry.LineNumber != nil {
			e.Line = *entry.LineNumber + 1
		}
		entry.StackTrace.apply(&e)
	}
	added, err := t.logs.appendEntry(e, p.Timestamp)
	if added && e.Level == eventError {
		t.observe("console_error", "", 0)
	}
	return err
}
