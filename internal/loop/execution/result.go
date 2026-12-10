package execution

import (
	"encoding/base64"
	"fmt"
)

const (
	// DefaultResultPageBytes is the default exact-byte page size for execution results.
	DefaultResultPageBytes int64 = 64 * 1024
	// MaxResultPageBytes is the largest execution-result page exposed by one read.
	MaxResultPageBytes int64 = 64 * 1024
)

// ResultPage is one exact bounded byte page from a Loop execution result.
// Exact byte slicing preserves arbitrary UTF-8 code points across base64 page boundaries.
type ResultPage struct {
	DataBase64 string `json:"data_base64"`
	Offset     int64  `json:"offset"`
	NextOffset int64  `json:"next_offset"`
	EOF        bool   `json:"eof"`
	TotalBytes int64  `json:"total_bytes"`
}

// PageResult returns one exact byte page for a validated inline or external execution result.
func PageResult(payload []byte, offset, limit int64) (ResultPage, error) {
	total := int64(len(payload))
	if offset < 0 {
		return ResultPage{}, fmt.Errorf("%w: offset must be greater than or equal to zero", ErrInvalidRange)
	}
	if limit < 0 || limit > MaxResultPageBytes {
		return ResultPage{}, fmt.Errorf("%w: limit must be between 1 and %d", ErrInvalidRange, MaxResultPageBytes)
	}
	if offset > total {
		return ResultPage{}, fmt.Errorf("%w: offset %d exceeds total bytes %d", ErrInvalidRange, offset, total)
	}
	if limit == 0 {
		limit = DefaultResultPageBytes
	}
	end := offset + min(limit, total-offset)
	return ResultPage{
		DataBase64: base64.StdEncoding.EncodeToString(payload[offset:end]),
		Offset:     offset,
		NextOffset: end,
		EOF:        end == total,
		TotalBytes: total,
	}, nil
}
