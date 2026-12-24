package browser

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/compozy/compozy/internal/browser/cdp"
	"github.com/compozy/compozy/internal/browser/driver/headless"
)

type headlessPage struct {
	*headless.Driver
	viewers func() []*Viewer
}

var _ PageDriver = (*headlessPage)(nil)

func (p *headlessPage) Runtime() RuntimeKind { return RuntimeHeadless }

func (p *headlessPage) SubscribeEvents(ctx context.Context) (<-chan CDPEvent, error) {
	return bridgePageEvents(ctx, p.Driver.SubscribeEvents)
}

func (p *headlessPage) SubscribeScreencast(ctx context.Context) (<-chan CDPEvent, error) {
	return p.castEvents(ctx, "")
}

// Copy the latest slot across the driver boundary without queuing older pictures.
func (p *headlessPage) castEvents(ctx context.Context, sid string) (<-chan CDPEvent, error) {
	source, err := p.SubscribeSessionScreencast(ctx, sid)
	if err != nil {
		return nil, err
	}
	out := make(chan CDPEvent, 1)
	go func() {
		defer close(out)
		for e := range source {
			e.SessionID = ""
			select {
			case <-out:
			default:
			}
			out <- CDPEvent(e)
		}
	}()
	return out, nil
}

func pageEventOrder(driver PageDriver) uint64 {
	if popup, ok := driver.(*popupPage); ok {
		driver = popup.targetDriver()
	}
	if source, ok := driver.(interface{ EventOrder() uint64 }); ok {
		return source.EventOrder()
	}
	return 0
}

func (p *popupPage) SubscribeScreencast(ctx context.Context) (<-chan CDPEvent, error) {
	if source, ok := p.targetDriver().(*headlessPage); ok {
		sid, _, err := p.session("", 0)
		if err != nil {
			return nil, err
		}
		return source.castEvents(ctx, sid)
	}
	return p.subscribe(ctx, headless.ScreencastFrameEvent)
}

func bridgePageEvents(
	ctx context.Context,
	subscribe func(context.Context) (<-chan cdp.Event, error),
) (<-chan CDPEvent, error) {
	source, err := subscribe(ctx)
	if err != nil {
		return nil, err
	}
	out := make(chan CDPEvent)
	go func() {
		defer close(out)
		for e := range source {
			select {
			case out <- CDPEvent(e):
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, nil
}

func (p *headlessPage) ExportCookies(ctx context.Context) ([]Cookie, error) {
	cookies, err := p.Driver.ExportCookies(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Cookie, len(cookies))
	for j, c := range cookies {
		out[j] = Cookie(c)
	}
	return out, nil
}

func (p *headlessPage) ImportCookies(ctx context.Context, cookies []Cookie) (CookieImportReport, error) {
	in := make([]headless.Cookie, len(cookies))
	for j, c := range cookies {
		in[j] = headless.Cookie(c)
	}
	report, err := p.Driver.ImportCookies(ctx, in)
	return CookieImportReport(report), err
}

func (p *headlessPage) FillFocusedIfMatched(
	ctx context.Context,
	id string,
	epoch uint64,
	b FocusedReceiverBinding,
	text string,
) error {
	return driverError(p.Driver.FillFocusedIfMatched(ctx, id, epoch, headless.FocusedReceiverBinding(b), text))
}

func (p *headlessPage) NotifyPointer(ctx context.Context, e PointerEvent) error {
	return p.broadcast(
		ctx,
		map[string]any{
			fieldType: "pointer",
			"x":       e.X,
			"y":       e.Y,
			"action":  e.Action,
			"owner":   e.Owner,
			"epoch":   e.Epoch,
		},
	)
}

func (p *headlessPage) SetAgentTurnActive(ctx context.Context, active bool) error {
	return p.broadcast(ctx, map[string]any{fieldType: "pointer", "active": active})
}

func (p *headlessPage) broadcast(ctx context.Context, value any) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	for _, v := range p.viewers() {
		err = errors.Join(err, v.Window().Control(raw))
	}
	return err
}

func driverError(err error) error {
	switch {
	case errors.Is(err, headless.ErrEngineInstalling):
		return failure(ErrorCodeEngineInstalling, "Chromium installation is in progress.")
	case errors.Is(err, headless.ErrProcessLimitReached):
		return failure(ErrorCodeProcessLimitReached, "Close another browser profile.")
	case errors.Is(err, headless.ErrUnsupportedPlatform):
		return failure(ErrorCodeUnsupportedPlatform, "This platform has no Chromium archive.")
	case errors.Is(err, headless.ErrHostSetupRequired):
		return failure(ErrorCodeHostSetupRequired, "Run compozy browser setup.")
	case errors.Is(err, headless.ErrReceiverChanged):
		return failure(ErrorCodeSecretOriginMismatch, "The focused element changed.")
	case errors.Is(err, cdp.ErrControlLost):
		return controlLost()
	case errors.Is(err, context.DeadlineExceeded):
		return failure(ErrorCodeTimeout, "The browser operation exceeded its deadline.")
	default:
		return err
	}
}
