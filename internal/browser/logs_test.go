package browser

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestLogBuffers(t *testing.T) {
	t.Parallel()
	t.Run("Should limit error bursts by document and retain only the newest errors", func(t *testing.T) {
		t.Parallel()
		l := NewLogBuffers("tab", nil)
		e := LogEntry{Kind: logConsole, Level: eventError, Text: "error", Timestamp: time.Now()}
		requireOK(t, l.Append(e))
		requireOK(t, l.Append(e))
		l.newDocument()
		requireOK(t, l.Append(e))
		for range 5000 {
			e.Timestamp = e.Timestamp.Add(time.Second)
			requireOK(t, l.Append(e))
		}
		result, err := l.Read(LogsRequest{Limit: 200})
		requireOK(t, err)
		if len(result.Entries) != 200 || result.NextAfterSeq != 5002 || result.Entries[0].Seq != 4803 {
			t.Fatal(result.NextAfterSeq)
		}
	})
	t.Run("Should keep nearby warnings and errors one second apart but ignore their replays", func(t *testing.T) {
		t.Parallel()
		logs := NewLogBuffers("tab", nil)
		for _, tc := range []struct {
			level string
			gap   float64
		}{
			{"warning", 100},
			{eventError, 1000},
		} {
			entry := LogEntry{Kind: logConsole, Level: tc.level, Text: "message"}
			for i, stamp := range []float64{1, 1 + tc.gap, 1} {
				added, err := logs.appendEntry(entry, stamp)
				requireOK(t, err)
				if added != (i < 2) {
					t.Fatal(tc.level, stamp, added)
				}
			}
		}
	})
	t.Run("Should match CDP warnings and resume before the next matching entry", func(t *testing.T) {
		t.Parallel()
		l := NewLogBuffers("tab", nil)
		req := LogsRequest{Kind: logConsole, Level: "warn", Limit: 100}
		for range 99 {
			requireOK(t, l.Append(LogEntry{Kind: logConsole, Level: "warning"}))
		}
		page, err := l.Read(req)
		requireOK(t, err)
		if len(page.Entries) != 99 || page.HasMore || page.NextAfterSeq != 99 {
			t.Fatal(page)
		}
		requireOK(t, l.Append(LogEntry{Kind: logConsole, Level: "warning"}))
		requireOK(t, l.Append(LogEntry{Kind: logConsole, Level: "log"}))
		page, err = l.Read(req)
		requireOK(t, err)
		if len(page.Entries) != 100 || page.HasMore || page.NextAfterSeq != 101 {
			t.Fatal(page)
		}
		requireOK(t, l.Append(LogEntry{Kind: logConsole, Level: "warning"}))
		req.Level = "warning"
		page, err = l.Read(req)
		requireOK(t, err)
		if len(page.Entries) != 100 || !page.HasMore || page.NextAfterSeq != 100 {
			t.Fatal(page)
		}
		req.AfterSeq = page.NextAfterSeq
		page, err = l.Read(req)
		requireOK(t, err)
		if len(page.Entries) != 1 || page.Entries[0].Seq != 102 {
			t.Fatal(page)
		}
	})
	t.Run("Should merge both rings in order and resume exclusively after wrap", func(t *testing.T) {
		t.Parallel()
		l := NewLogBuffers("tab", nil)
		for range 205 {
			requireOK(t, l.Append(LogEntry{Kind: "console", Level: "warn"}))
			requireOK(t, l.Append(LogEntry{Kind: "network", Failed: true}))
		}
		req := LogsRequest{Limit: 43}
		next := uint64(11)
		for range 11 {
			page, err := l.Read(req)
			requireOK(t, err)
			if page.DroppedBeforeSeq != 11 {
				t.Fatal(page.DroppedBeforeSeq)
			}
			for _, e := range page.Entries {
				if e.Seq != next {
					t.Fatalf("seq = %d, want %d", e.Seq, next)
				}
				next++
			}
			req.AfterSeq = page.NextAfterSeq
		}
		if next != 411 || req.AfterSeq != 410 {
			t.Fatal(next, req)
		}
		page, err := l.Read(LogsRequest{FailedOnly: true, Limit: 2, AfterSeq: 11})
		requireOK(t, err)
		if len(page.Entries) != 2 || page.NextAfterSeq != 14 {
			t.Fatal(page)
		}
		page, err = l.Read(LogsRequest{Level: "error", AfterSeq: 14})
		requireOK(t, err)
		if len(page.Entries) != 0 || page.NextAfterSeq != 410 {
			t.Fatal(page)
		}
	})
	t.Run("Should redact URL and console credentials including late Vault registrations", func(t *testing.T) {
		t.Parallel()
		v := &RedactedValues{}
		l := NewLogBuffers("tab", v)
		requireOK(
			t,
			l.Append(
				LogEntry{Kind: "console", Text: "Bearer private top+secret password=pw " + strings.Repeat("界", 2200)},
			),
		)
		requireOK(
			t,
			l.Append(
				LogEntry{
					Kind:      "network",
					URL:       "https://me:pwd@example.org/?access_token=private&key=abcd",
					ErrorText: "data:text/plain,masked",
				},
			),
		)
		v.Register("top secret")
		page, err := l.Read(LogsRequest{})
		requireOK(t, err)
		if len(page.Entries) != 2 || utf8.RuneCountInString(page.Entries[0].Text) != 2000 {
			t.Fatal("console cap")
		}
		all := page.Entries[0].Text + page.Entries[1].URL + page.Entries[1].ErrorText
		for _, s := range []string{"top+secret", "private", "pw", "abcd", "masked"} {
			if strings.Contains(all, s) {
				t.Fatal("unmasked value")
			}
		}
	})
}
