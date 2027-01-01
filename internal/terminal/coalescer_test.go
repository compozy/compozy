package terminal

// Suite: terminal output coalescer.
// Invariant: bulk output is bounded by size/time while latency-sensitive echo bypasses batching.
// Boundary IN: filtered process reads. Boundary OUT: ordered ring append chunks.

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/redact"
)

func TestOutputCoalescerContract(t *testing.T) {
	t.Parallel()
	t.Log("[UT-032] output coalescing keeps bulk throughput bounded without delaying small echoes")

	t.Run("Should flush a small write into an empty coalescer immediately", func(t *testing.T) {
		t.Parallel()
		flushed := make(chan []byte, 1)
		coalescer := newOutputCoalescer(func(output []byte) { flushed <- append([]byte(nil), output...) })
		coalescer.Push([]byte("prompt> "))
		select {
		case got := <-flushed:
			if string(got) != "prompt> " {
				t.Fatalf("flush = %q", got)
			}
		case <-time.After(time.Millisecond):
			t.Fatal("small echo did not bypass coalescing")
		}
	})

	t.Run("Should flush bulk output at eight KiB", func(t *testing.T) {
		t.Parallel()
		flushed := make(chan []byte, 1)
		coalescer := newOutputCoalescer(func(output []byte) { flushed <- append([]byte(nil), output...) })
		input := bytes.Repeat([]byte("x"), outputCoalesceBytes)
		coalescer.Push(input)
		select {
		case got := <-flushed:
			if !bytes.Equal(got, input) {
				t.Fatalf("size flush bytes = %d, want %d", len(got), len(input))
			}
		case <-time.After(20 * time.Millisecond):
			t.Fatal("size threshold did not flush")
		}
	})

	t.Run("Should keep pending output before a whole batch and flush each byte once", func(t *testing.T) {
		t.Parallel()
		var batches [][]byte
		coalescer := newOutputCoalescer(func(output []byte) { batches = append(batches, bytes.Clone(output)) })
		prefix := bytes.Repeat([]byte("a"), outputEchoBypass)
		bulk := bytes.Repeat([]byte("b"), outputReadBytes)
		coalescer.Push(prefix)
		coalescer.Push(bulk)
		coalescer.Push(bulk)
		coalescer.Flush()
		if len(batches) != 2 || !bytes.Equal(batches[0], append(prefix, bulk...)) || !bytes.Equal(batches[1], bulk) {
			t.Fatalf("unexpected output order or batch count, got %d batches", len(batches))
		}
	})

	t.Run("Should flush buffered bulk output after five milliseconds", func(t *testing.T) {
		t.Parallel()
		flushed := make(chan []byte, 1)
		coalescer := newOutputCoalescer(func(output []byte) { flushed <- append([]byte(nil), output...) })
		input := bytes.Repeat([]byte("x"), outputEchoBypass)
		started := time.Now()
		coalescer.Push(input)
		select {
		case <-coalescer.Ready():
			coalescer.Flush()
		case <-time.After(50 * time.Millisecond):
			t.Fatal("timer threshold did not become ready")
		}
		got := <-flushed
		elapsed := time.Since(started)
		if !bytes.Equal(got, input) || elapsed < outputCoalesceDelay {
			t.Fatalf("timer flush bytes=%d elapsed=%s", len(got), elapsed)
		}
	})
}

// UT-008. No terminal reader may observe a complete value across output boundaries.
func TestCredentialOutput(t *testing.T) {
	t.Parallel()
	t.Run("Should mask each split of a code, UTF-8 value and reversible encoding", func(t *testing.T) {
		t.Parallel()
		for _, v := range []string{"739205", "pão-冬-?>~", "abcd", "abcde"} {
			raw := []byte(v)
			literals := []string{v, hex.EncodeToString(raw), strings.ToUpper(hex.EncodeToString(raw))}
			for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.RawURLEncoding} {
				for offset := range 3 {
					literals = append(
						literals,
						enc.EncodeToString([]byte(strings.Repeat("!", offset)+v+"?")),
						enc.EncodeToString(raw),
					)
				}
			}
			f := &credentialFilter{}
			t.Cleanup(f.close)
			if _, err := f.reserve([]credential.BoundSecret{{Value: credential.NewSecret(v)}}); err != nil {
				t.Fatal(err)
			}
			for _, literal := range literals {
				for i := 0; i <= len(literal); i++ {
					f.stream = credentialStream{}
					a, _ := f.filter([]byte(literal[:i]), false)
					b, _ := f.filter([]byte(literal[i:]), true)
					result := string(append(a, b...))
					if strings.Contains(result, literal) || !strings.Contains(result, redact.Marker) {
						t.Fatalf("missing redaction at split %d", i)
					}
				}
			}
		}
	})
	t.Run("Should reserve distinct values and release only the failed additions", func(t *testing.T) {
		t.Parallel()
		f := &credentialFilter{}
		defer f.close()
		reserve := func(i int) ([]string, error) {
			return f.reserve([]credential.BoundSecret{{Value: credential.NewSecret(fmt.Sprintf("%06d", i))}})
		}
		for i := range 31 {
			if _, err := reserve(i); err != nil {
				t.Fatal(err)
			}
		}
		added, err := reserve(31)
		if err != nil {
			t.Fatal(err)
		}
		if dup, err := reserve(31); err != nil || len(dup) != 0 {
			t.Fatal("duplicate used another slot")
		}
		if _, err := reserve(32); !errors.Is(err, credential.ErrTerminalLimit) {
			t.Fatal("accepted a 33rd value")
		}
		f.rollback(added)
		if _, err := reserve(32); err != nil {
			t.Fatal(err)
		}
		if got, _ := f.filter([]byte("000031!000032!"), true); string(got) != "000031![REDACTED]!" {
			t.Fatal("rollback removed the wrong value")
		}
	})
	for _, tc := range []struct{ name, prefix, suffix, first, want string }{
		{"Should keep a match after two released bytes", "73", "9205!", "73", "73[REDACTED]!"},
		{"Should mask a delayed prefix", "739", "205!", redact.Marker, "[REDACTED]!"},
		{"Should preserve a mismatch after a timeout", "739", "no!", redact.Marker, "[REDACTED]no!"},
		{"Should mask an incomplete prefix at EOF", "", "739", "", "[REDACTED]"},
		{"Should release two bytes at EOF", "", "73", "", "73"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				m, _, _ := newTestManager(t, DefaultSettings())
				p := newFakeProc(1001)
				item := newSession(
					t.Context(),
					m,
					p,
					Info{Mode: ModePipe},
					nil,
					testAgentActor(),
					DefaultSettings(),
					"",
					"",
					80,
					24,
					true,
				)
				defer item.cancel()
				f := &credentialFilter{}
				defer f.close()
				if _, err := f.reserve([]credential.BoundSecret{{Value: credential.NewSecret("739205")}}); err != nil {
					t.Fatal(err)
				}
				item.secrets.Store(f)
				go item.readOutput()
				if err := p.emit([]byte(tc.prefix)); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				time.Sleep(49 * time.Millisecond)
				synctest.Wait()
				if out, _ := item.ring.Snapshot(); len(out) != 0 {
					t.Fatal("prefix released early")
				}
				time.Sleep(time.Millisecond)
				synctest.Wait()
				if out, _ := item.ring.Snapshot(); string(out) != tc.first {
					t.Fatal("unexpected timeout output")
				}
				if err := p.emit([]byte(tc.suffix)); err != nil {
					t.Fatal(err)
				}
				if err := p.output.Close(); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				if out, _ := item.ring.Snapshot(); string(out) != tc.want {
					t.Fatal("unexpected final output")
				}
				if err := p.Close(); err != nil {
					t.Fatal(err)
				}
			})
		})
	}
}
