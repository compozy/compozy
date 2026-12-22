package mcpoauthpage

import (
	"html/template"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/uilocale"
)

// Outcome is what the callback did, as the person in the browser needs to know it.
type Outcome string

const (
	// OutcomeConnected means the token was stored and the server is usable.
	OutcomeConnected Outcome = "connected"
	// OutcomeDeclined means the provider redirected back with an OAuth error.
	OutcomeDeclined Outcome = "declined"
	// OutcomeExpired means the sign-in no longer exists: past its TTL or already used.
	OutcomeExpired Outcome = "expired"
	// OutcomeChanged means the server definition changed while the sign-in was open.
	OutcomeChanged Outcome = "changed"
	// OutcomeUnavailable means the runtime could not take the callback yet.
	OutcomeUnavailable Outcome = "unavailable"
	// OutcomeFailed is every other failure; Diagnostic carries the reason.
	OutcomeFailed Outcome = "failed"
)

// openURL opens the MCP servers settings in the desktop app, where every sign-in starts.
const openURL = "compozyos://open/settings/mcp"

// span is the number of points on each side of the handshake mark.
const span = 9

const nameParam = "name"

// Server identifies the MCP server the sign-in was for.
type Server struct {
	Name string
	// Host is the host of the server's remote URL.
	Host string
}

// Page is one rendered outcome. Server is nil when the callback no longer resolves to a sign-in.
type Page struct {
	Locale      uilocale.Locale
	Outcome     Outcome
	Server      *Server
	Scope       mcpauth.Scope
	ProjectName string
	Scopes      []string
	Refreshable bool
	ExpiresAt   *time.Time
	// Code is the machine-readable reason shown under a failure message.
	Code string
	// Diagnostic is a copyable summary for unclassified failures; it never holds raw error text.
	Diagnostic string
	Now        time.Time
}

type view struct {
	Locale       uilocale.Locale
	Outcome      Outcome
	Tone         string
	Connected    bool
	Server       *Server
	Monogram     string
	Eyebrow      string
	Title        string
	Detail       string
	Code         string
	Availability string
	Scopes       []string
	Renewal      string
	Diagnostic   string
	StatusWord   string
	StatusHint   string
	Time         string
	SelfPoints   []bool
	ServerPoints []bool
	Mark         template.HTML
	OpenURL      template.URL
	Symbol       template.URL
	Converge     template.URL
	Horizon      template.URL
	CSS          template.CSS
	Script       template.JS
}

func newView(page Page, assets *pageAssets) view {
	outcome := page.Outcome
	connected := outcome == OutcomeConnected
	server := page.Server
	if server != nil && strings.TrimSpace(server.Name) == "" {
		server = nil
	}
	locale := page.Locale
	title, detail := copyFor(locale, outcome, server)
	clock := "3:04 PM"
	if locale == uilocale.Portuguese {
		clock = "15:04"
	}
	result := view{
		Locale:       page.Locale,
		Outcome:      outcome,
		Tone:         toneFor(outcome),
		Connected:    connected,
		Server:       server,
		Eyebrow:      locale.Text("native_oauth_server_sign_in"),
		Title:        title,
		Detail:       detail,
		Code:         page.Code,
		Diagnostic:   page.Diagnostic,
		StatusWord:   statusWordFor(locale, outcome),
		StatusHint:   locale.Text("native_oauth_nothing_saved"),
		Time:         page.Now.Format(clock),
		SelfPoints:   points(outcome != OutcomeExpired && outcome != OutcomeUnavailable),
		ServerPoints: points(connected),
		Mark:         markFor(outcome),
		OpenURL:      openURL,
		Symbol:       template.URL(assets.symbol),   //nolint:gosec // Embedded asset, not user input.
		Converge:     template.URL(assets.converge), //nolint:gosec // Embedded asset, not user input.
		Horizon:      template.URL(assets.horizon),  //nolint:gosec // Embedded asset, not user input.
		CSS:          template.CSS(assets.css),      //nolint:gosec // Embedded stylesheet, hashed in the CSP.
		Script:       template.JS(assets.script),    //nolint:gosec // Embedded script, hashed in the CSP.
	}
	if server != nil {
		result.Monogram = monogram(server.Name)
		result.Eyebrow = locale.Format("native_oauth_server_name", map[string]string{nameParam: server.Name})
	}
	if connected {
		result.StatusHint = locale.Text("native_oauth_close_tab")
		result.Availability = availability(locale, page.Scope, page.ProjectName)
		result.Scopes = page.Scopes
		result.Renewal = renewal(page)
	}
	return result
}

func copyFor(locale uilocale.Locale, outcome Outcome, server *Server) (string, string) {
	name := locale.Text("native_oauth_unknown_server")
	if server != nil {
		name = server.Name
	}
	values := map[string]string{nameParam: name}
	switch outcome {
	case OutcomeConnected:
		if server == nil {
			return locale.Text("native_oauth_connected_title"), locale.Text("native_oauth_connected_detail")
		}
		return locale.Format(
				"native_oauth_connected_named",
				values,
			), locale.Format(
				"native_oauth_connected_detail_named",
				values,
			)
	case OutcomeDeclined:
		title := locale.Text("native_oauth_declined_title")
		if server != nil {
			title = locale.Format("native_oauth_declined_named", values)
		}
		return title, locale.Format("native_oauth_declined_detail", values)
	case OutcomeExpired:
		minutes := strconv.Itoa(int(mcpauth.DefaultLoginSessionTTL / time.Minute))
		return locale.Text(
				"native_oauth_expired_title",
			), locale.Format(
				"native_oauth_expired_detail",
				map[string]string{"minutes": minutes},
			)
	case OutcomeChanged:
		title := locale.Text("native_oauth_changed_title")
		if server != nil {
			title = locale.Format("native_oauth_changed_named", values)
		}
		return title, locale.Text("native_oauth_changed_detail")
	case OutcomeUnavailable:
		return locale.Text("native_oauth_unavailable_title"), locale.Text("native_oauth_unavailable_detail")
	default:
		return locale.Text("native_oauth_failed_title"), locale.Format("native_oauth_failed_detail", values)
	}
}

func toneFor(outcome Outcome) string {
	switch outcome {
	case OutcomeConnected:
		return "success"
	case OutcomeDeclined, OutcomeExpired, OutcomeChanged:
		return "warning"
	default:
		return "danger"
	}
}

func statusWordFor(locale uilocale.Locale, outcome Outcome) string {
	switch outcome {
	case OutcomeConnected:
		return locale.Text("native_oauth_connected")
	case OutcomeExpired:
		return locale.Text("native_oauth_expired")
	case OutcomeFailed:
		return locale.Text("native_oauth_failed")
	default:
		return locale.Text("native_oauth_not_connected")
	}
}

func markFor(outcome Outcome) template.HTML {
	switch outcome {
	case OutcomeConnected:
		return `<svg viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M4 8.4l2.6 2.6L12 5.4" ` +
			`stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>`
	case OutcomeExpired:
		return `<svg viewBox="0 0 16 16" fill="none" aria-hidden="true"><circle cx="8" cy="8" r="5" ` +
			`stroke="currentColor" stroke-width="1.6"/><path d="M8 5.4V8l1.8 1.2" stroke="currentColor" ` +
			`stroke-width="1.6" stroke-linecap="round"/></svg>`
	default:
		return `<svg viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M5.2 5.2l5.6 5.6M10.8 5.2l-5.6 5.6" ` +
			`stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/></svg>`
	}
}

func points(lit bool) []bool {
	result := make([]bool, span)
	for index := range result {
		result[index] = lit
	}
	return result
}

func monogram(name string) string {
	for _, r := range strings.TrimSpace(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return string(unicode.ToUpper(r))
		}
	}
	if r, _ := utf8.DecodeRuneInString(strings.TrimSpace(name)); r != utf8.RuneError {
		return string(r)
	}
	return "?"
}

func availability(locale uilocale.Locale, scope mcpauth.Scope, projectName string) string {
	switch scope {
	case mcpauth.ScopeUser:
		return locale.Text("native_oauth_all_projects")
	case mcpauth.ScopeProfile:
		return locale.Text("native_oauth_profile_projects")
	case mcpauth.ScopeWorkspace, mcpauth.ScopeWorkspaceProfile:
		project := locale.Text("native_oauth_this_project")
		if strings.TrimSpace(projectName) != "" {
			project = locale.Format("native_oauth_project_named", map[string]string{nameParam: projectName})
		}
		if scope == mcpauth.ScopeWorkspaceProfile {
			return locale.Format("native_oauth_project_profile", map[string]string{"project": project})
		}
		return project
	default:
		return ""
	}
}

func renewal(page Page) string {
	locale := page.Locale
	if page.Refreshable {
		return locale.Text("native_oauth_auto_renew")
	}
	if page.ExpiresAt == nil {
		return ""
	}
	left := page.ExpiresAt.Sub(page.Now)
	switch {
	case left < time.Minute:
		return locale.Text("native_oauth_less_than_minute")
	case left < 2*time.Minute:
		return locale.Text("native_oauth_minute")
	case left < time.Hour:
		return locale.Format("native_oauth_minutes", map[string]string{"count": strconv.Itoa(int(left / time.Minute))})
	case left < 2*time.Hour:
		return locale.Text("native_oauth_hour")
	case left < 48*time.Hour:
		return locale.Format("native_oauth_hours", map[string]string{"count": strconv.Itoa(int(left / time.Hour))})
	default:
		layout := "Jan 2"
		if locale == uilocale.Portuguese {
			layout = "02/01"
		}
		date := page.ExpiresAt.In(page.Now.Location()).Format(layout)
		return locale.Format("native_oauth_expires_on", map[string]string{"date": date})
	}
}
