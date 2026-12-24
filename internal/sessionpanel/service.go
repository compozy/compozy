package sessionpanel

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/cmdpalette"
	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type Scope struct {
	Profile   cmdpalette.ProfileLens
	Workspace string
	Session   string
}

type Contribution struct {
	Manifest  extensionprotocol.SessionPanelManifest
	Extension string
	Healthy   bool
	Tools     map[string]bool // Profile-visible extension tool ID to destructive flag.
	Parts     bool            // The source tool accepts the inputs part and cursor.
}

type PanelBadge struct {
	Count    int    `json:"count"`
	Tone     string `json:"tone"`
	OpenOnce bool   `json:"open_once,omitzero"`
}

// annotationBadge belongs to the annotation that the session had. A later annotation starts without a badge.
type annotationBadge struct {
	PanelBadge
	annotation string
}

type PanelDescriptor struct {
	ID          string      `json:"id"`
	Title       string      `json:"title"`
	Extension   string      `json:"extension"`
	Icon        string      `json:"icon"`
	DefaultSize string      `json:"default_size,omitempty"`
	Healthy     bool        `json:"healthy"`
	Badge       *PanelBadge `json:"badge,omitempty"`
}

type PanelListResponse struct {
	Panels []PanelDescriptor `json:"panels"`
}

type PanelError struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
	Status  int            `json:"-"`
}

func (e *PanelError) Error() string { return e.Message }

func panelError(status int, code, message string) *PanelError {
	return &PanelError{Status: status, Code: code, Message: message}
}

func invalidInput(message string) *PanelError {
	return panelError(http.StatusBadRequest, "invalid_input", message)
}

func protocolMismatch(other int) *PanelError {
	return &PanelError{
		Status: http.StatusConflict, Code: "protocol_mismatch",
		Message: fmt.Sprintf("panel protocol v%d is incompatible with v%d", other, ProtocolVersion),
		Details: map[string]any{"host": ProtocolVersion, "requested": other},
	}
}

func unavailable(extension string) *PanelError {
	return panelError(http.StatusServiceUnavailable, "extension_unavailable",
		fmt.Sprintf("extension %q is unavailable", extension))
}

type panelKey struct {
	Scope
	panel string
}

func (key panelKey) storageKey() panelKey {
	key.Profile.Name = ""
	return key
}

const badgeToneAttention = "attention"

type Service struct {
	status        func(context.Context, string) (*session.Info, error)
	contributions func(string, cmdpalette.ProfileLens) ([]Contribution, error)
	openView      func(context.Context, cmdpalette.ViewSessionOpenRequest) (cmdpalette.ViewSessionOpenResult, error)
	tools         toolspkg.Registry
	now           func() time.Time
	pending       pendingInteractionReader

	mu      sync.Mutex
	badges  map[panelKey]annotationBadge
	history map[panelKey][]revision
	calls   map[actionCallKey]*actionCall
}

func New(
	status func(context.Context, string) (*session.Info, error),
	contributions func(string, cmdpalette.ProfileLens) ([]Contribution, error),
	openView func(context.Context, cmdpalette.ViewSessionOpenRequest) (cmdpalette.ViewSessionOpenResult, error),
	tools toolspkg.Registry,
	now func() time.Time,
	pending pendingInteractionReader,
) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{
		status: status, contributions: contributions, openView: openView, tools: tools, now: now, pending: pending,
		badges: make(map[panelKey]annotationBadge), history: make(map[panelKey][]revision),
		calls: make(map[actionCallKey]*actionCall),
	}
}

func (s *Service) session(ctx context.Context, scope Scope) (*session.Info, error) {
	if scope.Profile.IsAggregate() || scope.Profile.Validate() != nil || scope.Session == "" {
		return nil, invalidInput("a session and scoped profile are required")
	}
	info, err := s.status(ctx, scope.Session)
	if err != nil && !errors.Is(err, session.ErrSessionNotFound) {
		return nil, err
	}
	if !inScope(scope, info) {
		return nil, panelError(http.StatusNotFound, "session_not_found", "session not found")
	}
	return info, nil
}

func inScope(scope Scope, info *session.Info) bool {
	return info != nil && info.Type != session.SessionTypeTriage &&
		info.WorkspaceID == scope.Workspace && info.ProfileID == string(scope.Profile.ID)
}

func (s *Service) available(info *session.Info, scope Scope) ([]Contribution, error) {
	if info.Annotation == nil {
		return nil, nil
	}
	items, err := s.contributions(scope.Workspace, scope.Profile)
	if err != nil {
		return nil, err
	}
	items = slices.DeleteFunc(slices.Clone(items), func(item Contribution) bool {
		activation := item.Manifest.Activation
		return activation == nil || activation.Annotation.Namespace != info.Annotation.Namespace ||
			!slices.Contains(activation.Annotation.Kinds, info.Annotation.Kind)
	})
	slices.SortFunc(items, func(a, b Contribution) int {
		return cmp.Or(strings.Compare(a.Extension, b.Extension), strings.Compare(a.Manifest.ID, b.Manifest.ID))
	})
	return items, nil
}

func (c Contribution) id() string { return "ext." + c.Extension + "." + c.Manifest.ID }

func (s *Service) List(ctx context.Context, scope Scope) (PanelListResponse, error) {
	info, err := s.session(ctx, scope)
	if err != nil {
		return PanelListResponse{}, err
	}
	items, err := s.available(info, scope)
	if err != nil {
		return PanelListResponse{}, err
	}
	result := PanelListResponse{Panels: make([]PanelDescriptor, 0, len(items))}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range items {
		projected := PanelDescriptor{
			ID: item.id(), Title: item.Manifest.Title, Extension: item.Extension,
			Icon: item.Manifest.Icon, DefaultSize: item.Manifest.DefaultSize, Healthy: item.Healthy,
		}
		badge, ok := s.badges[(panelKey{scope, projected.ID}).storageKey()]
		if ok && badge.annotation == info.Annotation.Key {
			projected.Badge = new(badge.PanelBadge)
		}
		result.Panels = append(result.Panels, projected)
	}
	return result, nil
}

func (s *Service) resolve(ctx context.Context, key panelKey) (*session.Info, Contribution, error) {
	info, err := s.session(ctx, key.Scope)
	if err != nil {
		return nil, Contribution{}, err
	}
	items, err := s.available(info, key.Scope)
	if err != nil {
		return nil, Contribution{}, err
	}
	for _, item := range items {
		if item.id() == key.panel {
			return info, item, nil
		}
	}
	return nil, Contribution{}, panelError(http.StatusNotFound, "panel_not_found",
		fmt.Sprintf("session %s has no panel %q", key.Session, key.panel))
}

func (s *Service) Badge(
	ctx context.Context,
	scope Scope,
	extension string,
	params extensionprotocol.PanelBadgeParams,
) error {
	if params.Count < 0 || (params.Tone != "neutral" && params.Tone != badgeToneAttention) {
		return invalidInput("badge requires a non-negative count and a neutral or attention tone")
	}
	panel := params.Panel
	if !strings.HasPrefix(panel, "ext.") {
		panel = "ext." + extension + "." + panel
	}
	key := panelKey{scope, panel}
	info, item, err := s.resolve(ctx, key)
	if err != nil {
		return err
	}
	if item.Extension != extension {
		return panelError(http.StatusNotFound, "panel_not_found", "panel not found")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if params.Count == 0 && !params.OpenOnce {
		delete(s.badges, key.storageKey())
	} else {
		s.badges[key.storageKey()] = annotationBadge{
			Count: params.Count, Tone: params.Tone, OpenOnce: params.OpenOnce, annotation: info.Annotation.Key,
		}
	}
	return nil
}
