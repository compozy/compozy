package procutil

import (
	"context"
	"errors"
	"runtime"

	"golang.org/x/sys/windows"
)

var setThreadExecutionState = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")

// HoldIdleSleep keeps the Windows assertion on one thread for its complete lifetime.
func HoldIdleSleep(ctx context.Context) (<-chan error, func() error, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	const continuous = 0x80000000
	const systemRequired = 0x00000001
	started, done := make(chan error), make(chan error, 1)
	release := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer close(done)
		if result, _, _ := setThreadExecutionState.Call(continuous | systemRequired); result == 0 {
			started <- errors.New("Windows refused idle sleep prevention")
			runtime.UnlockOSThread()
			return
		}
		started <- nil
		<-release
		if result, _, _ := setThreadExecutionState.Call(continuous); result == 0 {
			// Retire the thread if Windows could not clear its execution state.
			done <- errors.New("Windows could not release idle sleep prevention")
			return
		}
		runtime.UnlockOSThread()
		done <- nil
	}()
	if err := <-started; err != nil {
		return nil, nil, err
	}
	return done, func() error { close(release); return <-done }, nil
}
