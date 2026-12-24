package sessiondb

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"sync"

	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/klauspost/compress/zstd"
)

// Blob encodings are persisted.
const (
	blobRaw = iota
	blobZstd
	// blobBase64 stores the bytes that a canonical base64 literal represents.
	blobBase64
)

const (
	// maxContentLiteralBytes is the SQLite limit for one value. A larger size is damage.
	maxContentLiteralBytes = 1_000_000_000

	blobEncoderWindow      = 1 << 20
	blobEncoderConcurrency = 2
	blobDecoderConcurrency = 4
)

var errContentBlobDamaged = errors.New("store: content blob is damaged")

// All session databases share the coders. Both permit concurrent use.
var (
	blobEncoder = sync.OnceValues(func() (*zstd.Encoder, error) {
		return zstd.NewWriter(nil,
			zstd.WithEncoderLevel(zstd.SpeedFastest),
			zstd.WithEncoderConcurrency(blobEncoderConcurrency),
			zstd.WithWindowSize(blobEncoderWindow),
			zstd.WithLowerEncoderMem(true),
			// The blob hash already covers the content.
			zstd.WithEncoderCRC(false),
		)
	})
	blobDecoder = sync.OnceValues(func() (*zstd.Decoder, error) {
		return zstd.NewReader(nil,
			zstd.WithDecoderConcurrency(blobDecoderConcurrency),
			zstd.WithDecoderLowmem(true),
			zstd.WithDecodeAllCapLimit(true),
		)
	})
)

func encodeContentBlob(hash contentHash, literal string) (sqlcgen.InsertContentBlobParams, error) {
	encoder, err := blobEncoder()
	if err != nil {
		return sqlcgen.InsertContentBlobParams{}, fmt.Errorf("store: create content blob encoder: %w", err)
	}
	blob := sqlcgen.InsertContentBlobParams{Hash: hash[:], Encoding: blobRaw, Size: int64(len(literal))}
	source := []byte(literal)
	compressed := encoder.EncodeAll(source, nil)
	decoded, isBase64 := decodeCanonicalBase64(literal)
	switch {
	case isBase64 && len(decoded) <= len(compressed):
		blob.Encoding, blob.Data = blobBase64, decoded
	case len(compressed) <= len(source)-len(source)/10:
		blob.Encoding, blob.Data = blobZstd, compressed
	default:
		blob.Data = source
	}
	return blob, nil
}

// decodeCanonicalBase64 accepts a literal only if encoding its bytes again gives the same text.
func decodeCanonicalBase64(literal string) ([]byte, bool) {
	if len(literal)%4 != 0 {
		return nil, false
	}
	decoded, err := base64.StdEncoding.Strict().DecodeString(literal)
	if err != nil || base64.StdEncoding.EncodeToString(decoded) != literal {
		return nil, false
	}
	return decoded, true
}

func decodeContentBlob(blob sqlcgen.ContentBlob) (string, error) {
	if blob.Size < 0 || blob.Size > maxContentLiteralBytes {
		return "", fmt.Errorf("%w: invalid size %d", errContentBlobDamaged, blob.Size)
	}
	literal := blob.Data
	switch blob.Encoding {
	case blobRaw:
	case blobZstd:
		decoder, err := blobDecoder()
		if err != nil {
			return "", fmt.Errorf("store: create content blob decoder: %w", err)
		}
		if literal, err = decoder.DecodeAll(blob.Data, make([]byte, 0, blob.Size)); err != nil {
			return "", fmt.Errorf("%w: %w", errContentBlobDamaged, err)
		}
	case blobBase64:
		literal = base64.StdEncoding.AppendEncode(nil, blob.Data)
	default:
		return "", fmt.Errorf("%w: unknown encoding %d", errContentBlobDamaged, blob.Encoding)
	}
	if hash := sha256.Sum256(literal); int64(len(literal)) != blob.Size || !bytes.Equal(hash[:], blob.Hash) {
		return "", fmt.Errorf("%w: content does not match its hash", errContentBlobDamaged)
	}
	return string(literal), nil
}
