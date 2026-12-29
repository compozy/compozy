package daemon

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/profiling"
)

const (
	pyroscopeSeconds  = 15
	pyroscopeTimeout  = 3 * time.Second
	pyroscopeMaxBytes = 8 << 20
)

type pyroscopeClient struct {
	client  *http.Client
	port    int
	capture func(context.Context, io.Writer, int) error
}

// The CPU owner strips private profile metadata and interrupts this capture for local requests.
func newPyroscopeClient(port int) pyroscopeClient {
	return pyroscopeClient{
		port:    port,
		capture: profiling.CaptureBackgroundCPU,
		client: &http.Client{
			Timeout:       pyroscopeTimeout,
			Transport:     &http.Transport{DisableKeepAlives: true},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (s *telemetrySlot) startPyroscope(
	ctx context.Context,
	cfg compozyconfig.ObservabilityConfig,
	logger *slog.Logger,
) {
	if !cfg.Enabled || !cfg.Pyroscope.Enabled {
		return
	}
	client := newPyroscopeClient(cfg.Pyroscope.Port)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopPyroscope = client.start(ctx, logger)
}

func (c pyroscopeClient) start(ctx context.Context, logger *slog.Logger) func() {
	run, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.run(run, logger)
	}()
	return func() {
		cancel()
		<-done
	}
}

func (s *telemetrySlot) shutdownPyroscope() {
	s.mu.Lock()
	stop := s.stopPyroscope
	s.stopPyroscope = nil
	s.mu.Unlock()
	if stop != nil {
		stop()
	}
}

func (c pyroscopeClient) run(ctx context.Context, logger *slog.Logger) {
	failed := false
	for ctx.Err() == nil {
		err := c.collect(ctx)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			failed = false
			continue
		}
		delay := time.Second
		if !errors.Is(err, profiling.ErrBusy) {
			if !failed {
				logger.WarnContext(ctx, "daemon: Pyroscope could not receive a CPU profile")
				failed = true
			}
			delay = pyroscopeSeconds * time.Second
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (c pyroscopeClient) collect(ctx context.Context) error {
	var data bytes.Buffer
	start := time.Now()
	if err := c.capture(ctx, &data, pyroscopeSeconds); err != nil {
		return fmt.Errorf("daemon: capture a CPU profile: %w", err)
	}
	if data.Len() == 0 || data.Len() > pyroscopeMaxBytes {
		return errors.New("daemon: invalid CPU profile size")
	}
	params := url.Values{
		"name": {"compozy-daemon{}"}, "format": {"pprof"}, "spyName": {"gospy"},
		"from": {strconv.FormatInt(start.Unix(), 10)}, "until": {strconv.FormatInt(time.Now().Unix(), 10)},
	}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/ingest?%s", c.port, params.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &data)
	if err != nil {
		return fmt.Errorf("daemon: create the Pyroscope request: %w", err)
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("daemon: send a CPU profile: %w", err)
	}
	_, readErr := io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if err := errors.Join(readErr, resp.Body.Close()); err != nil {
		return fmt.Errorf("daemon: read the Pyroscope response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return errors.New("daemon: Pyroscope rejected a CPU profile")
	}
	return nil
}
