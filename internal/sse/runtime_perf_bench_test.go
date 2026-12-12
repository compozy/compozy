package sse

import (
	"fmt"
	"strings"
	"testing"
)

// Keep the frame stream and expected payload outside the timed decoder.
func BenchmarkRuntimeSSE(b *testing.B) {
	const frames = 128
	for _, size := range []int{192, 4 << 10, 64 << 10} {
		b.Run(fmt.Sprintf("Bytes%d", size), func(b *testing.B) {
			payload := `{"text":"` + strings.Repeat("a", size) + `"}`
			body := strings.Repeat("id: 42\nevent: message\ndata: "+payload+"\n\n", frames)
			ctx := b.Context()
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for b.Loop() {
				count := 0
				err := Decode(ctx, strings.NewReader(body), func(frame Event) error {
					if frame.ID != "42" || frame.Event != "message" || string(frame.Data) != payload {
						b.Fatal("decoded event differs from input")
					}
					count++
					return nil
				})
				if err != nil || count != frames {
					b.Fatalf("decoded %d events, want %d, error %v", count, frames, err)
				}
			}
		})
	}
}
