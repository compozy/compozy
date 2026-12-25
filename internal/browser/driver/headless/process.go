package headless

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
	"github.com/compozy/compozy/internal/procutil"
)

type pipes struct {
	io.ReadCloser
	io.WriteCloser
}

var _ cdp.PipeTransport = (*pipes)(nil)

func (p *pipes) Close() error { return errors.Join(p.WriteCloser.Close(), p.ReadCloser.Close()) }

type process struct {
	density        int
	densityWarning sync.Once
	client         *cdp.Client
	cmd            *exec.Cmd
	done           <-chan error
	exited         <-chan struct{}
	temp           string
	refs           int
	idle           time.Time
	cookies        sync.Mutex
	pages          pageClaims
	workers        sync.WaitGroup
}

// exitGrace is the time that Chromium has to end after its debugging pipe closes.
const exitGrace = 2 * time.Second

// stop lets Chromium end on its own first. The closed pipe starts a clean exit, which writes the last cookie changes
// to the profile. A signal goes to the whole process group, and it can end the network process before that write. An
// imported login that moved to memory would then stay in the cookie file.
func (p *process) stop() error {
	err := p.client.Close()
	timer := time.NewTimer(exitGrace)
	defer timer.Stop()
	select {
	case <-p.exited:
	case <-timer.C:
	}
	err = errors.Join(err, procutil.StopParentOwnedCommand(p.cmd, p.done))
	p.workers.Wait()
	if p.temp != "" {
		err = errors.Join(err, os.RemoveAll(p.temp))
	}
	return err
}

// Keep only startup diagnostics. Renderer logs can contain private page data.
type startupLog struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	stopped bool
}

func (l *startupLog) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.stopped {
		l.buf.Write(b[:min(len(b), 32768-l.buf.Len())])
	}
	return len(b), nil
}

func (l *startupLog) finish() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stopped = true
	defer l.buf.Reset()
	return l.buf.String()
}

func startPipe(cmd *exec.Cmd) (*process, error) {
	chromeIn, writer, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	reader, chromeOut, err := os.Pipe()
	if err != nil {
		return nil, errors.Join(err, chromeIn.Close(), writer.Close())
	}
	parent := &pipes{reader, writer}
	err = configurePipe(cmd, chromeIn, chromeOut)
	var done <-chan error
	if err == nil {
		done, err = procutil.StartParentOwnedCommand(cmd)
	}
	err = errors.Join(err, chromeIn.Close(), chromeOut.Close())
	if err != nil {
		err = errors.Join(err, parent.Close())
		if done != nil {
			err = errors.Join(err, procutil.StopParentOwnedCommand(cmd, done))
		}
		return nil, err
	}
	// CDP can disconnect before Chromium releases its profile. Share the exit
	// signal with the leases and preserve the wait result for process.stop.
	exited := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		err := <-done
		close(exited)
		result <- err
		close(result)
	}()
	return &process{client: cdp.New(parent), cmd: cmd, done: result, exited: exited}, nil
}

func (cfg Config) launch(ctx context.Context, path, dir string, disableSandbox bool, density int) (*process, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if err := CleanSingletonLock(dir); err != nil {
		return nil, err
	}
	args := []string{
		"--remote-debugging-pipe", "--user-data-dir=" + dir, "--no-first-run",
		"--disable-background-networking", "--disable-default-apps", "--no-startup-window",
		// Headless Shell shares one renderer between sites by default. A profile can hold sign-ins.
		"--site-per-process",
	}
	if density != 1 {
		density = 2
	}
	args = append(args, "--force-device-scale-factor="+strconv.Itoa(density))
	if disableSandbox {
		args = append(args, "--no-sandbox")
	}
	var log startupLog
	// The pool owns the process after startup. Closing the first tab must not stop other tabs.
	cmd := exec.CommandContext(context.WithoutCancel(ctx), path, args...)
	cmd.Stderr = &log
	cmd.Env = procutil.FilteredDaemonEnv(nil)
	cmd.WaitDelay = time.Second
	proc, err := startPipe(cmd)
	if err != nil {
		return nil, err
	}
	proc.density = density
	boot, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := proc.watchPages(context.WithoutCancel(ctx)); err != nil {
		return nil, errors.Join(err, proc.stop())
	}
	// Pause new top-level pages, including popups. Each page attaches its own frames.
	params := map[string]any{
		"autoAttach": true, "waitForDebuggerOnStart": true, "flatten": true,
		"filter": []map[string]string{{"type": targetPage}},
	}
	if err := proc.client.Call(boot, "", 0, "Target.setAutoAttach", params, nil); err != nil {
		stopErr := proc.stop()
		uid := os.Getuid()
		if disableSandbox {
			uid = -1
		}
		return nil, errors.Join(ClassifyHostFailure(runtime.GOOS, runtime.GOARCH, uid, log.finish()), err, stopErr)
	}
	log.finish()
	return proc, nil
}

// CleanSingletonLock removes only a local Chromium symlink with a dead owner.
func CleanSingletonLock(dir string) error {
	path := filepath.Join(dir, "SingletonLock")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return nil
	}
	owner, err := os.Readlink(path)
	if err != nil {
		return err
	}
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	suffix, local := strings.CutPrefix(owner, host+"-")
	pid, err := strconv.Atoi(suffix)
	if !local || err != nil || pid <= 0 || procutil.Alive(pid) {
		return nil
	}
	return os.Remove(path)
}
