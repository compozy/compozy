package fileutil

import "bytes"

// UTF8ByteOrderMark is the optional signature some editors write before UTF-8 text.
const UTF8ByteOrderMark = "\uFEFF"

// TrimUTF8ByteOrderMark returns content without one leading UTF-8 byte order mark.
// The result shares memory with content.
func TrimUTF8ByteOrderMark(content []byte) []byte {
	return bytes.TrimPrefix(content, []byte(UTF8ByteOrderMark))
}
