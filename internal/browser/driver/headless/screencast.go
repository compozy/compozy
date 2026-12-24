package headless

import (
	"context"
	"encoding/json"
	"log/slog"
	"runtime"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
)

const ScreencastFrameEvent = cdp.ScreencastFrameEvent

func (d *Driver) SubscribeScreencast(ctx context.Context) (<-chan cdp.Event, error) {
	return d.SubscribeSessionScreencast(ctx, "")
}

func (d *Driver) SubscribeSessionScreencast(ctx context.Context, id string) (<-chan cdp.Event, error) {
	sid, err := d.session(id)
	if err != nil {
		return nil, err
	}
	return d.proc.client.SubscribeLatest(ctx, sid, ScreencastFrameEvent)
}

type ScreencastOptions struct{ MaxWidth, MaxHeight, Quality int }

type ScreencastMetadata struct {
	DeviceWidth  float64 `json:"deviceWidth"`
	DeviceHeight float64 `json:"deviceHeight"`
}
type ScreencastFrame struct {
	Metadata ScreencastMetadata `json:"metadata"`
	Data     string             `json:"data"`
	Session  int                `json:"sessionId"`
}

type screencastPage interface {
	Call(context.Context, string, uint64, string, any, any) error
}

func StartScreencast(ctx context.Context, page screencastPage, opts ScreencastOptions) error {
	params := map[string]any{"format": "jpeg", "quality": opts.Quality, "maxFramesInFlight": 1, "sendLastFrame": true}
	if opts.MaxWidth > 0 && opts.MaxHeight > 0 {
		params["maxWidth"] = opts.MaxWidth
		params["maxHeight"] = opts.MaxHeight
	}
	return page.Call(ctx, "", 0, "Page.startScreencast", params, nil)
}

func StopScreencast(ctx context.Context, page screencastPage) error {
	clean, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer stop()
	return page.Call(clean, "", 0, "Page.stopScreencast", nil, nil)
}

func DecodeScreencastFrame(params json.RawMessage) (ScreencastFrame, error) {
	var frame ScreencastFrame
	err := json.Unmarshal(params, &frame)
	return frame, err
}

func AckScreencastFrame(ctx context.Context, page screencastPage, session int) error {
	work, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	return page.Call(work, "", 0, "Page.screencastFrameAck", map[string]int{"sessionId": session}, nil)
}

func (d *Driver) RenderDensity() int { return d.proc.density }

// An undersized compositor surface needs a full-resolution still after motion.
func (d *Driver) DensityUnavailable(measured float64) bool {
	if measured+0.01 >= float64(d.RenderDensity()) {
		return false
	}
	d.proc.densityWarning.Do(func() {
		slog.Warn(
			"browser.density.unavailable",
			"requested",
			d.RenderDensity(),
			"measured",
			measured,
			"platform",
			runtime.GOOS,
		)
	})
	return true
}
