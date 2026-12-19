package headless

import (
	"context"
	"encoding/json"
	"time"
)

const ScreencastFrameEvent = "Page.screencastFrame"

type ScreencastFrame struct {
	Data    string `json:"data"`
	Session int    `json:"sessionId"`
}

type screencastPage interface {
	Call(context.Context, string, uint64, string, any, any) error
}

func StartScreencast(ctx context.Context, page screencastPage) error {
	return page.Call(ctx, "", 0, "Page.startScreencast", map[string]any{"format": "jpeg", "quality": 92}, nil)
}

func StopScreencast(ctx context.Context, page screencastPage) error {
	clean, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer stop()
	return page.Call(clean, "", 0, "Page.stopScreencast", nil, nil)
}

// Acknowledge even discarded images. One slow viewer must not stall Chromium.
func AcceptScreencastFrame(ctx context.Context, page screencastPage, params json.RawMessage) (string, error) {
	var frame ScreencastFrame
	if err := json.Unmarshal(params, &frame); err != nil {
		return "", err
	}
	work, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	err := page.Call(work, "", 0, "Page.screencastFrameAck", map[string]int{"sessionId": frame.Session}, nil)
	return frame.Data, err
}
