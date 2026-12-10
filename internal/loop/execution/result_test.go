package execution

import (
	"bytes"
	"encoding/base64"
	"errors"
	"testing"
)

func TestPageResult(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve arbitrary UTF-8 code points across exact-byte page boundaries", func(t *testing.T) {
		t.Parallel()

		payload := []byte(`{"text":"café 🚀 日本語 — résumé"}`)
		var reassembled bytes.Buffer
		var offset int64
		pages := 0
		for {
			page, err := PageResult(payload, offset, 5)
			if err != nil {
				t.Fatalf("PageResult(offset=%d) error = %v", offset, err)
			}
			chunk, err := base64.StdEncoding.DecodeString(page.DataBase64)
			if err != nil {
				t.Fatalf("DecodeString(offset=%d) error = %v", offset, err)
			}
			reassembled.Write(chunk)
			pages++
			if page.TotalBytes != int64(len(payload)) {
				t.Fatalf("TotalBytes = %d, want %d", page.TotalBytes, len(payload))
			}
			offset = page.NextOffset
			if page.EOF {
				break
			}
		}
		if pages < 4 {
			t.Fatalf("pages = %d, want multiple split pages across multibyte UTF-8", pages)
		}
		if !bytes.Equal(reassembled.Bytes(), payload) {
			t.Fatalf("reassembled = %q, want %q", reassembled.String(), string(payload))
		}
	})

	t.Run("Should return an empty EOF page at the exact end offset", func(t *testing.T) {
		t.Parallel()

		payload := []byte(`{"ok":true}`)
		page, err := PageResult(payload, int64(len(payload)), 0)
		if err != nil {
			t.Fatalf("PageResult(eof) error = %v", err)
		}
		if !page.EOF || page.DataBase64 != "" || page.NextOffset != int64(len(payload)) {
			t.Fatalf("PageResult(eof) = %#v, want empty EOF page", page)
		}
	})

	t.Run("Should reject out-of-range offsets and limits", func(t *testing.T) {
		t.Parallel()

		payload := []byte(`{"ok":true}`)
		cases := []struct {
			name   string
			offset int64
			limit  int64
		}{
			{name: "negative offset", offset: -1, limit: 10},
			{name: "negative limit", offset: 0, limit: -1},
			{name: "limit above max", offset: 0, limit: MaxResultPageBytes + 1},
			{name: "offset past EOF", offset: int64(len(payload)) + 1, limit: 10},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				if _, err := PageResult(payload, tc.offset, tc.limit); !errors.Is(err, ErrInvalidRange) {
					t.Fatalf("PageResult(%d, %d) error = %v, want ErrInvalidRange", tc.offset, tc.limit, err)
				}
			})
		}
	})
}
