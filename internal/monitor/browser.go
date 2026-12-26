package monitor

import (
	"github.com/compozy/compozy/internal/retry"

	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

const KindBrowser Kind = "browser"

const (
	UntilConsoleError        = "console_error"
	UntilHTTPError           = "http_error"
	UntilURLMatch            = "url_match"
	UntilTextMatch           = "text_match"
	ReasonBrowserClosed      = "browser_closed"
	ReasonBrowserUnavailable = "browser_unavailable"
	MaxActivePerBrowser      = 4
)

// BrowserEvent carries local match input. Page text and URLs never enter a wake or durable record.
type BrowserEvent struct {
	CloseReason string
	Condition   string
	Status      int
	Value       string
}

// BrowserSource authorizes the owner, pins the scoped tab and subscribes before Create returns.
// Release must unsubscribe and remove the idle pin. Close the channel on loss of the event source.
type BrowserSource interface {
	SubscribeBrowser(ctx context.Context, spec Spec) (events <-chan BrowserEvent, release func(), err error)
}

func WithBrowserSource(source BrowserSource) Option {
	return func(s *Service) { s.browsers = source }
}

var browserID = regexp.MustCompile(`^brw_[0-9a-z]+$`)

func normalizeBrowserSpec(spec Spec) (Spec, error) {
	if spec.ProfileID == "" || !browserID.MatchString(spec.BrowserTabID) {
		return Spec{}, invalid("browser monitors require tab_id and a profile")
	}
	if spec.TerminalID != "" || spec.Branch != "" || spec.Delay != 0 {
		return Spec{}, invalid("browser monitors cannot use terminal_id, branch or delay_seconds")
	}
	if err := normalizeBrowserCondition(&spec); err != nil {
		return Spec{}, err
	}
	if spec.Timeout == 0 {
		spec.Timeout = DefaultTerminalTimeout
	}
	if spec.Timeout < time.Millisecond || spec.Timeout > MaxTerminalTimeout {
		return Spec{}, invalid("browser timeout must be between 1 millisecond and 6 hours")
	}
	spec.Timeout = spec.Timeout.Truncate(time.Millisecond)
	return spec, nil
}

func normalizeBrowserCondition(spec *Spec) error {
	if spec.StatusMin != 0 && spec.Until != UntilHTTPError {
		return invalid("status_min requires http_error")
	}
	if spec.Pattern != "" && spec.Until != UntilURLMatch && spec.Until != UntilTextMatch {
		return invalid("pattern requires url_match or text_match")
	}
	switch spec.Until {
	case UntilHTTPError:
		if spec.StatusMin == 0 {
			spec.StatusMin = 400
		}
		if spec.StatusMin < 400 || spec.StatusMin > 599 {
			return invalid("status_min must be between 400 and 599")
		}
	case UntilConsoleError:
	case UntilURLMatch, UntilTextMatch:
		if strings.TrimSpace(spec.Pattern) == "" || len([]rune(spec.Pattern)) > MaxPatternRunes {
			return invalid("browser match requires a pattern of at most 512 characters")
		}
		if _, err := regexp.Compile(spec.Pattern); err != nil {
			return invalid("pattern is not a valid regular expression")
		}
	default:
		return invalid("unknown browser monitor condition")
	}
	return nil
}

func (s *Service) subscribeBrowser(ctx context.Context, spec Spec) (Watch, func(), error) {
	if s.browsers == nil {
		return nil, nil, errors.New("monitor: browser service is unavailable")
	}
	pattern, err := regexp.Compile(spec.Pattern)
	if err != nil {
		return nil, nil, err
	}
	events, release, err := s.browsers.SubscribeBrowser(ctx, spec)
	if err != nil || events == nil || release == nil {
		if release != nil {
			release()
		}
		if err == nil {
			err = errors.New("missing event channel or release function")
		}
		return nil, nil, fmt.Errorf("monitor: subscribe to browser events: %w", err)
	}
	return func(ctx context.Context) (Outcome, error) {
		defer release()
		deadline := time.Now().UTC().Add(spec.Timeout)
		timer := time.NewTimer(min(spec.Timeout, retry.WallClockInterval))
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return Outcome{}, ctx.Err()
			case <-timer.C:
				if left := time.Until(deadline); left > 0 {
					timer.Reset(min(left, retry.WallClockInterval))
					continue
				}
				return Outcome{Reason: ReasonTimeout}, nil
			case event, ok := <-events:
				if !ok {
					return Outcome{Reason: ReasonBrowserUnavailable}, nil
				}
				if event.Condition == ReasonBrowserClosed {
					return Outcome{Reason: ReasonBrowserClosed, CloseReason: event.CloseReason}, nil
				}
				if !event.matches(&spec, pattern) {
					continue
				}
				return Outcome{Reason: ReasonMatch}, nil
			}
		}
	}, release, nil
}

func (e BrowserEvent) matches(spec *Spec, pattern *regexp.Regexp) bool {
	if e.Condition != spec.Until {
		return false
	}
	switch spec.Until {
	case UntilHTTPError:
		return e.Status >= spec.StatusMin && e.Status <= 599
	case UntilURLMatch, UntilTextMatch:
		return pattern.MatchString(e.Value)
	default:
		return true
	}
}

func (e *entry) sameBrowser(other *entry) bool {
	return e.state.Kind == KindBrowser && other.state.Kind == KindBrowser &&
		e.workspaceID == other.workspaceID && e.profileID == other.profileID &&
		e.state.BrowserTabID == other.state.BrowserTabID
}

func (s *Service) admitBrowserLocked(item *entry) error {
	if item.state.Kind != KindBrowser {
		return nil
	}
	n := 0
	for _, session := range s.sessions {
		for _, existing := range session {
			if !existing.released && existing.occupies() && existing.sameBrowser(item) {
				n++
			}
		}
	}
	if n >= MaxActivePerBrowser {
		return fmt.Errorf("%w: at most %d per browser tab", ErrLimit, MaxActivePerBrowser)
	}
	return nil
}

func (s *Service) browserCloseReason(ctx context.Context, item *entry, mon Monitor) string {
	source, ok := s.browsers.(interface {
		BrowserCloseReason(context.Context, string, string, string, time.Time, time.Time) string
	})
	if !ok {
		return ""
	}
	return source.BrowserCloseReason(
		ctx,
		item.profileID,
		item.workspaceID,
		mon.BrowserTabID,
		mon.CreatedAt,
		mon.FiredAt,
	)
}
