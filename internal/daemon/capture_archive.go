package daemon

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/compozy/compozy/internal/profiling"
)

type captureBuffer struct {
	data  bytes.Buffer
	limit int64
}

var _ io.Writer = (*captureBuffer)(nil)

func (b *captureBuffer) Write(p []byte) (int, error) {
	if int64(len(p)) > b.limit-int64(b.data.Len()) {
		return 0, errors.New("daemon: archive exceeds the capture limit")
	}
	return b.data.Write(p)
}

func (p *capturePolicy) capture(ctx context.Context, reason string) error {
	at := time.Now()
	var snapshot bytes.Buffer
	if err := profiling.Snapshot(ctx, p.recorder, &snapshot); err != nil {
		return fmt.Errorf("daemon: read the flight recorder: %w", err)
	}
	// Start CPU sampling before compressing the trace. Compression must not distort the profile.
	buf := captureBuffer{limit: p.cfg.MaxBytes}
	archive := zip.NewWriter(&buf)
	err := p.writeProfiles(ctx, archive, &snapshot)
	if err := errors.Join(err, archive.Close(), ctx.Err()); err != nil {
		return fmt.Errorf("daemon: build the capture archive: %w", err)
	}
	if err := p.archives.Save(at, reason, buf.data.Bytes()); err != nil {
		return fmt.Errorf("daemon: save the capture archive: %w", err)
	}
	return nil
}

func (p *capturePolicy) writeProfiles(ctx context.Context, archive *zip.Writer, snapshot io.Reader) error {
	for _, kind := range []string{"cpu", "heap"} {
		if kind == "heap" && !p.cfg.Heap {
			continue
		}
		dst, err := captureEntry(archive, kind+".pprof", zip.Store)
		if err != nil {
			return err
		}
		if err := profiling.Capture(ctx, dst, kind, p.cfg.Seconds); err != nil {
			return fmt.Errorf("%s profile: %w", kind, err)
		}
	}
	dst, err := captureEntry(archive, "execution.trace", zip.Deflate)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, snapshot); err != nil {
		return fmt.Errorf("execution trace: %w", err)
	}
	return nil
}

func captureEntry(archive *zip.Writer, name string, method uint16) (io.Writer, error) {
	header := zip.FileHeader{Name: name, Method: method}
	header.SetMode(0o600)
	dst, err := archive.CreateHeader(&header)
	if err != nil {
		return nil, fmt.Errorf("archive entry %s: %w", name, err)
	}
	return dst, nil
}
