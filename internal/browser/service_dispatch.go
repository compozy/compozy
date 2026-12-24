package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"time"
)

const (
	opServers         = "servers"
	opGet             = "get"
	opSnapshot        = "snapshot"
	opLogs            = "logs"
	opWait            = "wait"
	opEvaluate        = "evaluate"
	opDownloads       = "downloads"
	opDownloadDismiss = "download-dismiss"
	opJournalList     = "journal-list"
	opJournalExport   = "journal-export"
	opJournalFacets   = "journal-facets"
	opRecentVisits    = "recent-visits"
)

type ControlRequest struct {
	Action ControlAction `json:"action"`
}
type ControlResult struct {
	TabID   string       `json:"tab_id"`
	Control ControlState `json:"control"`
}
type CloseResult struct {
	Tab    *TabSnapshot `json:"tab,omitempty"`
	TabID  string       `json:"tab_id"`
	Closed bool         `json:"closed"`
}
type StatusResult struct {
	Awake         int             `json:"awake"`
	Asleep        int             `json:"asleep"`
	Limit         int             `json:"limit"`
	Engine        EngineStatus    `json:"engine"`
	DesktopBridge bool            `json:"desktop_bridge"`
	ActiveTabs    int             `json:"active_tabs"`
	DevServers    []DevServerInfo `json:"dev_servers"`
}
type TicketRequest struct {
	Mode     string `json:"mode"`
	Takeover bool   `json:"takeover,omitempty"`
}
type TicketResult struct {
	Ticket    string    `json:"ticket"`
	Mode      string    `json:"mode"`
	ExpiresAt time.Time `json:"expires_at"`
}

func decodeInput(raw []byte, out any) error {
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil || dec.Decode(new(any)) != io.EOF {
		return invalidAction()
	}
	return nil
}

// SplitInput separates routing fields from the typed browser request body.
func SplitInput(raw []byte) (workspace, tab string, body []byte, err error) {
	fields := map[string]json.RawMessage{}
	if err := decodeInput(raw, &fields); err != nil || fields == nil {
		return "", "", nil, invalidAction()
	}
	for name, dst := range map[string]*string{"workspace_id": &workspace, fieldTabID: &tab} {
		if value, ok := fields[name]; ok {
			if err := json.Unmarshal(value, dst); err != nil || *dst == "" {
				return "", "", nil, invalidAction()
			}
			delete(fields, name)
		}
	}
	body, err = json.Marshal(fields)
	return workspace, tab, body, err
}

func journalRead(op string) bool {
	switch op {
	case opGet, opSnapshot, opWait, opLogs:
		return true
	}
	return false
}

// Execute shares the typed request boundary across native, extension and HTTP callers.
func (m *Manager) Execute(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	if m.liveConfig().Disabled {
		return nil, browserDisabled()
	}
	if id != "" && validActor(a) && (a.Kind != ActorApp || a.AppAllowed && AllowsApp(op)) {
		if needsPage(op) && (op != opGet || a.Kind == ActorAgent) {
			release, err := m.beginPageCall(ctx, a, id)
			if err != nil {
				return nil, err
			}
			defer release()
		} else if a.Kind == ActorAgent {
			if err := m.authorize(ctx, a); err != nil {
				return nil, err
			}
		}
		if a.Kind == ActorAgent {
			defer m.trackUse(a, id, op, raw)()
		}
	}
	switch op {
	case opOpen,
		opClose,
		opNavigate,
		opSaveScreenshot,
		opAct,
		opEvaluate,
		opControl,
		opRuntime,
		opRequestLogin,
		opAnnotationCommit:
		return m.executeRecorded(ctx, a, op, id, raw)
	}
	if a.Kind == ActorAgent && journalRead(op) {
		return m.executeRecorded(ctx, a, op, id, raw)
	}
	return m.execute(ctx, a, op, id, raw)
}
func (m *Manager) execute(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	if a.Kind == ActorApp && (!a.AppAllowed || !AllowsApp(op)) {
		return nil, denied()
	}
	if OperatorOperation(op) || op == opLoginResolve {
		if a.Kind != ActorHuman || !a.IsOperator {
			return nil, failure(ErrorCodeOperatorOnly, "Only an operator can perform this operation.")
		}
	}
	switch op {
	case "certificate-trust":
		return m.trustCertificate(ctx, a, id, raw)
	case "all-list", "all-servers", "all-journal-list", "all-journal-facets":
		return m.aggregate(ctx, a, op, raw)
	case opRelayTicket, opImportSources:
		return m.executeRuntime(ctx, a, op, id, raw)
	case opStatus, "install":
		return m.engineResult(ctx, a, op)
	case opDownloads, opDownloadDismiss:
		return m.manageDownloads(ctx, a, id, op, raw)
	case opJournalList, opJournalExport, opJournalFacets, opRecentVisits:
		return m.executeJournal(ctx, a, op, id, raw)
	case opServers:
		servers, err := m.ListDevServers(ctx, a)
		return struct {
			Servers []DevServerInfo `json:"servers"`
		}{servers}, err
	default:
		return m.executeWorkspace(ctx, a, op, id, raw)
	}
}

func (m *Manager) executeJournal(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	switch op {
	case opRecentVisits:
		if err := decodeInput(raw, &struct{}{}); err != nil {
			return nil, err
		}
		return m.recentVisits(ctx, a)
	case opJournalExport:
		var r JournalExportRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		if id != "" {
			r.TabID = id
		}
		return m.ExportJournal(ctx, a, r)
	}
	var r JournalListRequest
	if err := decodeInput(raw, &r); err != nil {
		return nil, err
	}
	if id != "" {
		r.TabID = id
	}
	if op == opJournalFacets {
		if err := m.journalAccess(ctx, a, r.TabID); err != nil {
			return nil, err
		}
		return m.cfg.Journal.Facets(ctx, a, r)
	}
	return m.ListJournal(ctx, a, r)
}

func (m *Manager) executeWorkspace(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	switch op {
	case opProfiles, opProfileCreate, opProfileClear, opProfileDelete, opProfileImport, opCookieBatch:
		if err := m.authorizeProfile(ctx, a); err != nil {
			return nil, err
		}
		return m.executeRuntime(ctx, a, op, id, raw)
	case opRuntime:
		return m.executeRuntime(ctx, a, op, id, raw)
	case opVaultPolicies, opVaultPut, opVaultDelete:
		return m.executeVault(ctx, a, op, id, raw)
	case opRequestLogin, "login-get", opLoginResolve, opLoginAck:
		if err := m.authorize(ctx, a); err != nil {
			return nil, err
		}
		return m.executeLogin(ctx, a, op, id, raw)
	case "annotation-start", "pick", "style-preview", opAnnotationCommit, "annotation-cancel":
		if a.Kind != ActorHuman {
			return nil, denied()
		}
		if err := m.authorize(ctx, a); err != nil {
			return nil, err
		}
		return m.executeMedia(ctx, a, op, id, raw)
	default:
		return m.executeTab(ctx, a, op, id, raw)
	}
}

type reusedTab struct{ TabSnapshot }

func (m *Manager) executeTab(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	switch op {
	case opOpen:
		var r OpenRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		if r.SessionID != nil && a.Kind != ActorHuman {
			return nil, invalidAction()
		}
		candidate := newTabID()
		tab, err := m.openNew(ctx, a, candidate, r)
		if err == nil && tab.TabID != candidate {
			return reusedTab{tab}, nil
		}
		return tab, err
	case "list":
		var r ListRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		return m.List(ctx, a, r)
	case opGet:
		return m.Get(ctx, a, id)
	case opClose, opBulkClose, opReopen, opReopenLatest, opUpdate, "login-list", "catalog-stream":
		return m.executeCatalog(ctx, a, op, id, raw)
	case opNavigate:
		var r NavigateRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		return m.Navigate(ctx, a, id, r)
	case opSnapshot:
		var r SnapshotRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		return m.Snapshot(ctx, a, id, r)
	case opSaveScreenshot:
		return m.SaveScreenshot(ctx, a, id)
	default:
		return m.executeInteraction(ctx, a, op, id, raw)
	}
}

func (m *Manager) executeInteraction(ctx context.Context, a Actor, op, id string, raw []byte) (any, error) {
	switch op {
	case opAct:
		var r ActRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		if r.Dialog != nil && (r.Dialog.Password != "" || r.Dialog.Username != "") &&
			(a.Kind != ActorHuman || !a.IsOperator) {
			return nil, failure(ErrorCodeOperatorOnly, "Only the operator can submit HTTP credentials.")
		}
		return m.Act(ctx, a, id, r)
	case opWait:
		var r WaitRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		return m.Wait(ctx, a, id, r)
	case opLogs:
		var r LogsRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		t, err := m.lookup(ctx, a, id)
		if err != nil {
			return nil, err
		}
		return t.logs.page(r)
	case opEvaluate:
		var r EvaluateRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		return m.Evaluate(ctx, a, id, r)
	case opControl:
		var r ControlRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		state, err := m.SetControl(ctx, a, id, r.Action)
		return ControlResult{id, state}, err
	case "attach-ticket":
		var r TicketRequest
		if err := decodeInput(raw, &r); err != nil {
			return nil, err
		}
		ticket, err := m.mintAttachTicket(ctx, a, AttachBinding{a.ProfileID, a.WorkspaceID, id, r.Mode}, r.Takeover)
		return TicketResult{ticket.Token, r.Mode, ticket.ExpiresAt}, err
	default:
		return nil, invalidAction()
	}
}

func OperatorOperation(op string) bool {
	switch op {
	case opRelayTicket,
		"certificate-trust",
		"desktop-relay",
		opProfileCreate,
		opProfileClear,
		opProfileDelete,
		opImportSources,
		opProfileImport,
		opCookieBatch,
		opVaultPolicies,
		opVaultPut,
		opVaultDelete,
		"install":
		return true
	}
	return false
}
func AllowsApp(op string) bool {
	switch op {
	case opStatus,
		opOpen,
		"list",
		opGet,
		opClose, opBulkClose, opReopen, opReopenLatest, opUpdate,
		opNavigate,
		"attach-ticket",
		"stream",
		opSnapshot,
		opSaveScreenshot,
		"artifact",
		opAct,
		opWait,
		opLogs,
		opProfiles,
		opServers,
		"uploads",
		mediaDownload,
		"pdf",
		opJournalList,
		opJournalExport:
		return true
	}
	return false
}

func (m *Manager) engineResult(ctx context.Context, a Actor, op string) (StatusResult, error) {
	if a.WorkspaceID == "" {
		if err := m.authorizeProfile(ctx, a); err != nil {
			return StatusResult{}, err
		}
	}
	var status EngineStatus
	var err error
	if op == opStatus {
		status, err = m.EngineStatus(ctx)
	} else {
		status, err = m.EnsureEngine(ctx, a)
	}
	out := StatusResult{
		Engine:        status,
		DesktopBridge: m.desktopConnected(a.ProfileID),
		DevServers:    []DevServerInfo{},
	}
	if err == nil && a.WorkspaceID != "" {
		out.DevServers, err = m.ListDevServers(ctx, a)
	}
	m.countPages(a, &out)
	return out, err
}

func (m *Manager) dispatchRecorded(
	ctx context.Context, a Actor, op, id string, raw []byte, t *liveTab,
) (out any, err error) {
	if t != nil && a.Kind == ActorAgent {
		switch op {
		case opAct, opNavigate, opEvaluate, opSnapshot, opSaveScreenshot:
			var finish func() error
			ctx, finish = m.pageCallContext(ctx, t)
			defer func() {
				if closed := finish(); err != nil && closed != nil {
					out, err = nil, closed
				}
			}()
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
	}
	if t == nil || op != opNavigate {
		return m.execute(ctx, a, op, id, raw)
	}
	// Suppress duplicate navigation records while the API owns the navigation.
	t.mu.Lock()
	t.media.navigations++
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.media.navigations--
		t.mu.Unlock()
	}()
	return m.execute(ctx, a, op, id, raw)
}

func ProfileOperation(op string) bool {
	switch op {
	case opProfiles,
		opProfileCreate,
		opProfileClear,
		opProfileDelete,
		opProfileImport,
		opCookieBatch,
		opVaultPolicies,
		opVaultPut,
		opVaultDelete,
		opRecentVisits,
		opImportSources:
		return true
	}
	return false
}

func needsPage(op string) bool {
	switch op {
	case opGet, opNavigate, opSnapshot, opAct, opWait, opEvaluate, opLogs, opSaveScreenshot, opRequestLogin, opControl:
		return true
	}
	return false
}
