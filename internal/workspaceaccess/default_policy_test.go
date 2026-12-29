package workspaceaccess

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/testutil"
)

const (
	testWorkspaceA = "ws_0000000000000000"
	testWorkspaceB = "ws_0000000000000001"
)

func TestDefaultPolicyAuthorize(t *testing.T) {
	t.Parallel()

	t.Run("Should audit read consent without widening the policy", func(t *testing.T) {
		t.Parallel()
		audit := &auditEmitterSpy{}
		var lastFactsContext context.Context
		facts := factsSourceFunc(func(ctx context.Context, id string) (SessionFacts, error) {
			lastFactsContext = ctx
			if err := ctx.Err(); err != nil {
				return SessionFacts{}, err
			}
			return (&modeSourceStub{mode: ModeApproveReads}).SessionFacts(ctx, id)
		})
		consent := &consentCacheStub{}
		policy := newPolicyForTest(t, facts, consent, audit, slog.Default())
		req := testRequest(ActorAgentSession, testWorkspaceA, testWorkspaceB)
		req.ReadOnly, req.Seam = true, SeamTool
		decision, err := policy.Authorize(t.Context(), req)
		if err != nil || !decision.PromptEligible || decision.Allowed {
			t.Fatalf("before consent = %#v, %v", decision, err)
		}
		canceledCtx, cancel := context.WithCancel(t.Context())
		cancel()
		startedAt := time.Now()
		policy.RecordToolConsent(canceledCtx, req)
		if lastFactsContext == nil {
			t.Fatal("consent facts lookup was skipped")
		}
		deadline, bounded := lastFactsContext.Deadline()
		if !bounded {
			t.Fatal("consent facts lookup has no deadline")
		}
		if deadline.After(startedAt.Add(ConsentAuditTimeout + time.Second)) {
			t.Fatalf("facts lookup deadline = %s, want bounded by %s", deadline, ConsentAuditTimeout)
		}
		if !errors.Is(lastFactsContext.Err(), context.Canceled) {
			t.Fatalf("facts lookup context after recording = %v, want canceled", lastFactsContext.Err())
		}
		if len(audit.records) != 2 || !audit.records[1].Allowed || audit.records[1].Source != SourceToolConsent ||
			audit.records[1].TargetID != testWorkspaceB || audit.records[1].ActorProfileID == "" {
			t.Fatalf("consent audit = %#v, want a scoped granted record", audit.records)
		}
		decision, err = policy.Authorize(t.Context(), req)
		if err != nil || decision.Allowed || !decision.PromptEligible {
			t.Fatalf("after audit = %#v, %v, want no policy widening", decision, err)
		}
		consent.consent, consent.ok = ConsentAllow, true
		policy.RecordToolConsent(t.Context(), req)
		if len(audit.records) != 4 || !audit.records[3].Allowed || audit.records[3].Source != SourceToolConsent {
			t.Fatalf("cached session consent audit = %#v, want final tool consent", audit.records)
		}
		consent.consent = ConsentReject
		policy.RecordToolConsent(t.Context(), req)
		if len(audit.records) != 4 {
			t.Fatalf("rejected session consent emitted a granted record: %#v", audit.records)
		}
	})

	t.Run("Should UT-001 allow operators before mode lookup", func(t *testing.T) {
		t.Parallel()
		modes := &modeSourceStub{mode: ModeDenyAll}
		consent := &consentCacheStub{}
		policy := newPolicyForTest(t, modes, consent, &auditEmitterSpy{}, slog.Default())

		decision, err := policy.Authorize(testutil.Context(t), testRequest(ActorHuman, testWorkspaceA, testWorkspaceB))
		if err != nil {
			t.Fatalf("Authorize() error = %v", err)
		}
		if !decision.Allowed || decision.Source != SourceOperator {
			t.Fatalf("Authorize() decision = %#v, want operator allow", decision)
		}
		if modes.calls != 0 || consent.calls != 0 {
			t.Fatalf("fast path dependency calls = modes:%d consent:%d, want zero", modes.calls, consent.calls)
		}
	})

	t.Run("Should UT-002 allow same workspace and profile after facts lookup", func(t *testing.T) {
		t.Parallel()
		modes := &modeSourceStub{mode: ModeDenyAll}
		audit := &auditEmitterSpy{}
		policy := newPolicyForTest(t, modes, &consentCacheStub{}, audit, slog.Default())

		decision, err := policy.Authorize(
			testutil.Context(t),
			testRequest(ActorAgentSession, testWorkspaceA, testWorkspaceA),
		)
		if err != nil {
			t.Fatalf("Authorize() error = %v", err)
		}
		if !decision.Allowed || decision.Source != SourceSameWorkspace {
			t.Fatalf("Authorize() decision = %#v, want same-workspace allow", decision)
		}
		if modes.calls != 1 {
			t.Fatalf("facts source calls = %d, want one", modes.calls)
		}
		if len(audit.records) != 0 {
			t.Fatalf("audit records = %#v, want none: same-scope access crosses no boundary", audit.records)
		}
	})

	t.Run("Should resolve an unnamed target profile to the agent session's own", func(t *testing.T) {
		t.Parallel()
		audit := &auditEmitterSpy{}
		policy := newPolicyForTest(t, &modeSourceStub{mode: ModeApproveAll}, &consentCacheStub{}, audit, slog.Default())
		same := testRequest(ActorAgentSession, testWorkspaceA, testWorkspaceA)
		same.Target.ProfileID = ""
		decision, err := policy.Authorize(testutil.Context(t), same)
		if err != nil || !decision.Allowed || decision.Source != SourceSameWorkspace {
			t.Fatalf("same workspace = %#v, %v; want same-workspace allow", decision, err)
		}
		cross := testRequest(ActorAgentSession, testWorkspaceA, testWorkspaceB)
		cross.Target.ProfileID = ""
		decision, err = policy.Authorize(testutil.Context(t), cross)
		if err != nil || !decision.Allowed || decision.Source != SourcePermissionMode {
			t.Fatalf("cross workspace = %#v, %v; want permission-mode allow", decision, err)
		}
		if len(audit.records) != 1 || audit.records[0].Target.ProfileID == "" {
			t.Fatalf("audit records = %#v, want one record naming the resolved profile", audit.records)
		}
		operator := testRequest(ActorHuman, testWorkspaceA, testWorkspaceB)
		operator.Target.ProfileID = ""
		if _, err := policy.Authorize(testutil.Context(t), operator); err == nil {
			t.Fatal("operator without target profile error = nil, want validation error")
		}
	})

	t.Run("Should UT-007 reject an empty target during structural validation", func(t *testing.T) {
		t.Parallel()
		modes := &modeSourceStub{mode: ModeApproveAll}
		policy := newPolicyForTest(t, modes, &consentCacheStub{}, &auditEmitterSpy{}, slog.Default())
		req := testRequest(ActorAgentSession, testWorkspaceA, "")

		decision, err := policy.Authorize(testutil.Context(t), req)
		assertErrorIsContains(t, err, ErrInvalidRequest, `target workspace id "" is not canonical`)
		assertDenied(t, decision, false)
		if modes.calls != 0 {
			t.Fatalf("mode source calls = %d, want zero", modes.calls)
		}
	})

	t.Run("Should UT-011 reject every nil constructor dependency", func(t *testing.T) {
		t.Parallel()
		valid := Deps{
			Facts:   &modeSourceStub{},
			Consent: &consentCacheStub{},
			Audit:   &auditEmitterSpy{},
			Log:     slog.Default(),
		}
		cases := []struct {
			name    string
			deps    Deps
			wantErr string
		}{
			{
				name: "nil modes", deps: Deps{Consent: valid.Consent, Audit: valid.Audit, Log: valid.Log},
				wantErr: "session facts source is required",
			},
			{
				name: "nil consent", deps: Deps{Facts: valid.Facts, Audit: valid.Audit, Log: valid.Log},
				wantErr: "session consent cache is required",
			},
			{
				name: "nil audit", deps: Deps{Facts: valid.Facts, Consent: valid.Consent, Log: valid.Log},
				wantErr: "audit emitter is required",
			},
			{
				name: "nil logger", deps: Deps{Facts: valid.Facts, Consent: valid.Consent, Audit: valid.Audit},
				wantErr: "logger is required",
			},
		}
		for _, tc := range cases {
			t.Run("Should reject "+tc.name, func(t *testing.T) {
				t.Parallel()
				policy, err := New(tc.deps)
				if policy != nil {
					t.Fatalf("New() policy = %#v, want nil", policy)
				}
				assertErrorContains(t, err, tc.wantErr)
			})
		}
	})

	t.Run("Should UT-012 audit allows and preserve them when emission fails", func(t *testing.T) {
		t.Parallel()
		var logs bytes.Buffer
		audit := &auditEmitterSpy{err: errors.New("append unavailable")}
		policy := newPolicyForTest(t, &modeSourceStub{}, &consentCacheStub{}, audit, testLogger(&logs))

		decision, err := policy.Authorize(testutil.Context(t), testRequest(ActorHuman, testWorkspaceA, testWorkspaceB))
		if err != nil {
			t.Fatalf("Authorize() error = %v", err)
		}
		if !decision.Allowed || decision.Source != SourceOperator {
			t.Fatalf("Authorize() decision = %#v, want operator allow", decision)
		}
		if len(audit.records) != 1 || !audit.records[0].Allowed {
			t.Fatalf("audit records = %#v, want one allow", audit.records)
		}

		normalizedAudit := &auditEmitterSpy{}
		normalizedPolicy := newPolicyForTest(
			t,
			&modeSourceStub{mode: ModeApproveAll},
			&consentCacheStub{},
			normalizedAudit,
			slog.Default(),
		)
		normalizedReq := testRequest(ActorAgentSession, testWorkspaceA, testWorkspaceB)
		normalizedReq.Actor.SessionID = "  sess-a  "
		normalizedReq.Actor.WorkspaceID = "  " + testWorkspaceA + "  "
		normalizedReq.Actor.AgentName = "  coder  "
		normalizedReq.Target.WorkspaceID = "  " + testWorkspaceB + "  "
		if _, err := normalizedPolicy.Authorize(testutil.Context(t), normalizedReq); err != nil {
			t.Fatalf("Authorize(normalized audit) error = %v", err)
		}
		if len(normalizedAudit.records) != 1 || normalizedAudit.records[0].Actor.SessionID != "sess-a" ||
			normalizedAudit.records[0].Actor.WorkspaceID != testWorkspaceA ||
			normalizedAudit.records[0].Actor.AgentName != "coder" ||
			normalizedAudit.records[0].TargetID != testWorkspaceB {
			t.Fatalf("normalized audit record = %#v, want canonical decision inputs", normalizedAudit.records)
		}
		if !strings.Contains(logs.String(), "workspace access audit emission failed") {
			t.Fatalf("logs = %q, want audit warning", logs.String())
		}
	})

	t.Run("Should UT-013 audit denials and preserve them when emission fails", func(t *testing.T) {
		t.Parallel()
		var logs bytes.Buffer
		audit := &auditEmitterSpy{err: errors.New("append unavailable")}
		policy := newPolicyForTest(t, &modeSourceStub{}, &consentCacheStub{}, audit, testLogger(&logs))

		decision, err := policy.Authorize(
			testutil.Context(t),
			testRequest(ActorExtension, testWorkspaceA, testWorkspaceB),
		)
		if err != nil {
			t.Fatalf("Authorize() error = %v", err)
		}
		assertDenied(t, decision, false)
		if len(audit.records) != 1 || audit.records[0].Allowed {
			t.Fatalf("audit records = %#v, want one denial", audit.records)
		}
		if !strings.Contains(logs.String(), "workspace access audit emission failed") {
			t.Fatalf("logs = %q, want audit warning", logs.String())
		}
	})

	t.Run("Should UT-051 prevent non-agent kinds from inheriting approve-all", func(t *testing.T) {
		t.Parallel()
		for _, kind := range []ActorKind{ActorExtension, ActorAutomation, ActorDaemon} {
			t.Run("Should deny "+string(kind), func(t *testing.T) {
				t.Parallel()
				modes := &modeSourceStub{mode: ModeApproveAll}
				consent := &consentCacheStub{}
				policy := newPolicyForTest(t, modes, consent, &auditEmitterSpy{}, slog.Default())
				decision, err := policy.Authorize(
					testutil.Context(t),
					testRequest(kind, testWorkspaceA, testWorkspaceB),
				)
				if err != nil {
					t.Fatalf("Authorize(%q) error = %v", kind, err)
				}
				assertDenied(t, decision, false)
				if modes.calls != 0 || consent.calls != 0 {
					t.Fatalf("dependency calls = modes:%d consent:%d, want zero", modes.calls, consent.calls)
				}
			})
		}
		modes := &modeSourceStub{mode: ModeApproveAll}
		consent := &consentCacheStub{}
		policy := newPolicyForTest(t, modes, consent, &auditEmitterSpy{}, slog.Default())
		decision, err := policy.Authorize(
			testutil.Context(t),
			testRequest(ActorAgentSession, testWorkspaceA, testWorkspaceB),
		)
		if err != nil {
			t.Fatalf("Authorize(agent_session) error = %v", err)
		}
		if !decision.Allowed || decision.Source != SourcePermissionMode {
			t.Fatalf("Authorize(agent_session) = %#v, want permission-mode allow", decision)
		}
		if modes.calls != 1 || consent.calls != 0 {
			t.Fatalf("dependency calls = modes:%d consent:%d, want 1 and 0", modes.calls, consent.calls)
		}
	})

	t.Run("Should UT-053 reject non-canonical target references", func(t *testing.T) {
		t.Parallel()
		for _, target := range []string{
			"marketing",
			"../marketing",
			"/tmp/marketing",
			"ws_marketing",
		} {
			t.Run("Should reject target "+target, func(t *testing.T) {
				t.Parallel()
				modes := &modeSourceStub{mode: ModeApproveAll}
				policy := newPolicyForTest(t, modes, &consentCacheStub{}, &auditEmitterSpy{}, slog.Default())
				decision, err := policy.Authorize(
					testutil.Context(t),
					testRequest(ActorAgentSession, testWorkspaceA, target),
				)
				assertErrorIsContains(t, err, ErrInvalidRequest, "is not canonical")
				assertDenied(t, decision, false)
				if modes.calls != 0 {
					t.Fatalf("Authorize(target=%q) mode calls = %d, want zero", target, modes.calls)
				}
			})
		}

		policy := newPolicyForTest(
			t,
			&modeSourceStub{mode: ModeApproveAll},
			&consentCacheStub{},
			&auditEmitterSpy{},
			slog.Default(),
		)
		decision, err := policy.Authorize(
			testutil.Context(t),
			testRequest(ActorAgentSession, testWorkspaceA, "01J00000000000000000000001"),
		)
		if err != nil || !decision.Allowed {
			t.Fatalf("Authorize(canonical ULID) = %#v, %v, want allowed", decision, err)
		}
	})

	t.Run("Should UT-055 emit exactly one record for an error denial", func(t *testing.T) {
		t.Parallel()
		audit := &auditEmitterSpy{}
		policy := newPolicyForTest(t, &modeSourceStub{}, &consentCacheStub{}, audit, slog.Default())
		req := testRequest(ActorKind("unknown"), testWorkspaceA, testWorkspaceB)

		decision, err := policy.Authorize(testutil.Context(t), req)
		assertErrorIsContains(t, err, ErrInvalidRequest, "unknown actor kind")
		assertDenied(t, decision, false)
		if len(audit.records) != 1 || audit.records[0].Err == "" {
			t.Fatalf("audit records = %#v, want one error denial", audit.records)
		}
	})

	t.Run("Should UT-063 reject malformed actor and seam inputs before dependencies", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name    string
			req     Request
			wantErr string
		}{
			{
				name: "unknown actor kind", req: testRequest(ActorKind("unknown"), testWorkspaceA, testWorkspaceB),
				wantErr: "unknown actor kind",
			},
			{name: "missing seam", req: requestWithoutSeam(), wantErr: "unknown seam"},
			{name: "missing agent session id", req: requestWithoutSessionID(), wantErr: "agent session id is required"},
		}
		for _, tc := range cases {
			t.Run("Should reject "+tc.name, func(t *testing.T) {
				t.Parallel()
				modes := &modeSourceStub{mode: ModeApproveAll}
				consent := &consentCacheStub{consent: ConsentAllow, ok: true}
				policy := newPolicyForTest(t, modes, consent, &auditEmitterSpy{}, slog.Default())
				decision, err := policy.Authorize(testutil.Context(t), tc.req)
				assertErrorIsContains(t, err, ErrInvalidRequest, tc.wantErr)
				assertDenied(t, decision, false)
				if modes.calls != 0 || consent.calls != 0 {
					t.Fatalf("dependency calls = modes:%d consent:%d, want zero", modes.calls, consent.calls)
				}
			})
		}
	})

	t.Run("Should UT-076 allow approve-all without consulting consent", func(t *testing.T) {
		t.Parallel()
		consent := &consentCacheStub{consent: ConsentReject, ok: true}
		policy := newPolicyForTest(
			t,
			&modeSourceStub{mode: ModeApproveAll},
			consent,
			&auditEmitterSpy{},
			slog.Default(),
		)
		decision, err := policy.Authorize(
			testutil.Context(t),
			testRequest(ActorAgentSession, testWorkspaceA, testWorkspaceB),
		)
		if err != nil {
			t.Fatalf("Authorize() error = %v", err)
		}
		if !decision.Allowed || decision.Source != SourcePermissionMode || decision.PromptEligible {
			t.Fatalf("Authorize() decision = %#v, want approve-all allow", decision)
		}
		if consent.calls != 0 {
			t.Fatalf("consent calls = %d, want zero", consent.calls)
		}
	})

	t.Run("Should UT-077 hard-deny deny-all without consulting consent", func(t *testing.T) {
		t.Parallel()
		consent := &consentCacheStub{consent: ConsentAllow, ok: true}
		policy := newPolicyForTest(t, &modeSourceStub{mode: ModeDenyAll}, consent, &auditEmitterSpy{}, slog.Default())
		decision, err := policy.Authorize(
			testutil.Context(t),
			testRequest(ActorAgentSession, testWorkspaceA, testWorkspaceB),
		)
		if err != nil {
			t.Fatalf("Authorize() error = %v", err)
		}
		assertDenied(t, decision, false)
		if consent.calls != 0 {
			t.Fatalf("consent calls = %d, want zero", consent.calls)
		}
	})

	t.Run("Should UT-078 make approve-reads misses prompt-eligible", func(t *testing.T) {
		t.Parallel()
		policy := newPolicyForTest(
			t,
			&modeSourceStub{mode: ModeApproveReads},
			&consentCacheStub{},
			&auditEmitterSpy{},
			slog.Default(),
		)
		decision, err := policy.Authorize(
			testutil.Context(t),
			testRequest(ActorAgentSession, testWorkspaceA, testWorkspaceB),
		)
		if err != nil {
			t.Fatalf("Authorize() error = %v", err)
		}
		assertDenied(t, decision, true)
	})

	t.Run("Should UT-079 allow cached session consent", func(t *testing.T) {
		t.Parallel()
		policy := newPolicyForTest(
			t,
			&modeSourceStub{mode: ModeApproveReads},
			&consentCacheStub{consent: ConsentAllow, ok: true},
			&auditEmitterSpy{},
			slog.Default(),
		)
		decision, err := policy.Authorize(
			testutil.Context(t),
			testRequest(ActorAgentSession, testWorkspaceA, testWorkspaceB),
		)
		if err != nil {
			t.Fatalf("Authorize() error = %v", err)
		}
		if !decision.Allowed || decision.Source != SourceSessionConsent || decision.PromptEligible {
			t.Fatalf("Authorize() decision = %#v, want session-consent allow", decision)
		}
	})

	t.Run("Should UT-080 hard-deny cached session rejection", func(t *testing.T) {
		t.Parallel()
		policy := newPolicyForTest(
			t,
			&modeSourceStub{mode: ModeApproveReads},
			&consentCacheStub{consent: ConsentReject, ok: true},
			&auditEmitterSpy{},
			slog.Default(),
		)
		decision, err := policy.Authorize(
			testutil.Context(t),
			testRequest(ActorAgentSession, testWorkspaceA, testWorkspaceB),
		)
		if err != nil {
			t.Fatalf("Authorize() error = %v", err)
		}
		assertDenied(t, decision, false)
	})

	t.Run("Should UT-081 fail closed on mode lookup and value errors", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name    string
			mode    Mode
			err     error
			wantErr string
		}{
			{name: "mode read failure", err: errors.New("read failed"), wantErr: "read failed"},
			{name: "unknown session", err: errors.New("session not found"), wantErr: "session not found"},
			{
				name:    "unrecognized mode",
				mode:    Mode("unrestricted"),
				wantErr: `unrecognized permission mode "unrestricted"`,
			},
		}
		for _, tc := range cases {
			t.Run("Should reject "+tc.name, func(t *testing.T) {
				t.Parallel()
				audit := &auditEmitterSpy{}
				policy := newPolicyForTest(
					t,
					&modeSourceStub{mode: tc.mode, err: tc.err},
					&consentCacheStub{},
					audit,
					slog.Default(),
				)
				decision, err := policy.Authorize(
					testutil.Context(t),
					testRequest(ActorAgentSession, testWorkspaceA, testWorkspaceB),
				)
				assertErrorContains(t, err, tc.wantErr)
				assertDenied(t, decision, false)
				if len(audit.records) != 1 || audit.records[0].Err == "" || audit.records[0].Mode != tc.mode {
					t.Fatalf("audit records = %#v, want error and mode %q", audit.records, tc.mode)
				}
			})
		}
	})

	t.Run("Should UT-082 apply modes without same-workspace matching for workspace-less sessions", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name           string
			mode           Mode
			wantAllowed    bool
			wantPromptable bool
		}{
			{name: "approve-all", mode: ModeApproveAll, wantAllowed: true},
			{name: "approve-reads", mode: ModeApproveReads, wantPromptable: true},
			{name: "deny-all", mode: ModeDenyAll},
		}
		for _, tc := range cases {
			t.Run("Should apply "+tc.name, func(t *testing.T) {
				t.Parallel()
				policy := newPolicyForTest(
					t,
					&modeSourceStub{mode: tc.mode},
					&consentCacheStub{},
					&auditEmitterSpy{},
					slog.Default(),
				)
				req := testRequest(ActorAgentSession, "", testWorkspaceB)
				decision, err := policy.Authorize(testutil.Context(t), req)
				if err != nil {
					t.Fatalf("Authorize() error = %v", err)
				}
				if decision.Allowed != tc.wantAllowed || decision.PromptEligible != tc.wantPromptable {
					t.Fatalf(
						"Authorize() decision = %#v, want allowed=%t prompt=%t",
						decision,
						tc.wantAllowed,
						tc.wantPromptable,
					)
				}
			})
		}
	})
}

type modeSourceStub struct {
	mode  Mode
	err   error
	calls int
}

func (s *modeSourceStub) SessionFacts(context.Context, string) (SessionFacts, error) {
	s.calls++
	return SessionFacts{Mode: s.mode, ProfileID: "profile-default", WorkspaceID: testWorkspaceA}, s.err
}

type consentCacheStub struct {
	consent Consent
	ok      bool
	calls   int
}

func (s *consentCacheStub) ConsentFor(context.Context, string, string) (Consent, bool) {
	s.calls++
	return s.consent, s.ok
}

func (*consentCacheStub) PutConsent(context.Context, string, string, Consent) {}

type auditEmitterSpy struct {
	records []AccessRecord
	err     error
}

func (s *auditEmitterSpy) EmitWorkspaceAccess(_ context.Context, record AccessRecord) error {
	s.records = append(s.records, record)
	return s.err
}

func newPolicyForTest(
	t *testing.T,
	modes SessionFactsSource,
	consent SessionConsentCache,
	audit AuditEmitter,
	logger *slog.Logger,
) *DefaultPolicy {
	t.Helper()
	policy, err := New(Deps{Facts: modes, Consent: consent, Audit: audit, Log: logger})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return policy
}

func testRequest(kind ActorKind, home string, target string) Request {
	return Request{
		Actor: ActorRef{
			Kind:        kind,
			SessionID:   "sess-1",
			WorkspaceID: home,
			AgentName:   "coder",
			Operator:    kind == ActorHuman,
		},
		Target: TargetRef{Kind: TargetWorkspace, WorkspaceID: target, ProfileID: "profile-default"},
		Seam:   SeamTool,
	}
}

func requestWithoutSeam() Request {
	req := testRequest(ActorAgentSession, testWorkspaceA, testWorkspaceB)
	req.Seam = ""
	return req
}

func requestWithoutSessionID() Request {
	req := testRequest(ActorAgentSession, testWorkspaceA, testWorkspaceB)
	req.Actor.SessionID = ""
	return req
}

func assertErrorContains(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want substring %q", err, want)
	}
}

func assertErrorIsContains(t *testing.T, err error, target error, want string) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("error = %v, want errors.Is(%v)", err, target)
	}
	assertErrorContains(t, err, want)
}

func assertDenied(t *testing.T, decision Decision, promptEligible bool) {
	t.Helper()
	if decision.Allowed || decision.Source != SourceDenied || decision.PromptEligible != promptEligible {
		t.Fatalf("decision = %#v, want denied with prompt=%t", decision, promptEligible)
	}
}

func testLogger(output *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(output, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

func TestUserScopeAccessPolicy(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                         string
		actorWorkspace, actorProfile string
		target                       TargetRef
		mode                         Mode
		allowed                      bool
	}{
		{"Should allow ungranted aggregate writes under approve-all", testWorkspaceA, "p1", TargetRef{Kind: TargetAggregate, ProfileID: "p1", Surface: "gateway-ingress"}, ModeApproveAll, true},
		{"Should allow User in its own profile even under deny-all", "", "p1", ScopeTarget("", "p1"), ModeDenyAll, true},
		{"Should deny project to User under deny-all", testWorkspaceA, "p1", ScopeTarget("", "p1"), ModeDenyAll, false},
		{"Should allow project to User under approve-all", testWorkspaceA, "p1", ScopeTarget("", "p1"), ModeApproveAll, true},
		{"Should deny User to project under approve-reads without consent", "", "p1", ScopeTarget(testWorkspaceA, "p1"), ModeApproveReads, false},
		{"Should allow User to project under approve-all", "", "p1", ScopeTarget(testWorkspaceA, "p1"), ModeApproveAll, true},
		{"Should allow writes to the same workspace in another profile under approve-all", testWorkspaceA, "p1", ScopeTarget(testWorkspaceA, "p2"), ModeApproveAll, true},
		{"Should allow writes to User in another profile under approve-all", "", "p1", ScopeTarget("", "p2"), ModeApproveAll, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			facts := factsSourceFunc(func(context.Context, string) (SessionFacts, error) {
				return SessionFacts{Mode: tc.mode, WorkspaceID: tc.actorWorkspace, ProfileID: tc.actorProfile}, nil
			})
			policy := newPolicyForTest(t, facts, &consentCacheStub{}, &auditEmitterSpy{}, slog.Default())
			req := testRequest(ActorAgentSession, tc.actorWorkspace, testWorkspaceA)
			req.Target = tc.target
			decision, err := policy.Authorize(t.Context(), req)
			if err != nil || decision.Allowed != tc.allowed {
				t.Fatalf("Authorize = %#v, %v; want allowed %v", decision, err, tc.allowed)
			}
		})
	}
	t.Run("Should reject all-profile mutations and incomplete typed targets", func(t *testing.T) {
		t.Parallel()
		policy := newPolicyForTest(t, &modeSourceStub{}, &consentCacheStub{}, &auditEmitterSpy{}, slog.Default())
		for _, target := range []TargetRef{{Kind: TargetUser}, {Kind: TargetUser, AllProfiles: true}, {Kind: TargetUser, ProfileID: "p1", WorkspaceID: testWorkspaceA}, {Kind: TargetAggregate, ProfileID: "p1"}} {
			req := testRequest(ActorHuman, "", testWorkspaceA)
			req.Target = target
			if _, err := policy.Authorize(t.Context(), req); !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("target %#v error = %v", target, err)
			}
		}
	})
}

type factsSourceFunc func(context.Context, string) (SessionFacts, error)

func (f factsSourceFunc) SessionFacts(ctx context.Context, id string) (SessionFacts, error) {
	return f(ctx, id)
}

func TestUnrestrictedGrant(t *testing.T) {
	t.Parallel()
	for _, target := range []TargetRef{ScopeTarget(testWorkspaceB, "p1"), ScopeTarget("", "p1"), ScopeTarget(testWorkspaceA, "p2"), {Kind: TargetAggregate, Surface: "session-catalog", AllProfiles: true}} {
		t.Run("Should authorize and audit granted "+string(target.Kind)+target.ProfileID, func(t *testing.T) {
			t.Parallel()
			audit := &auditEmitterSpy{}
			facts := factsSourceFunc(func(context.Context, string) (SessionFacts, error) {
				return SessionFacts{
					Mode:            ModeDenyAll,
					WorkspaceAccess: Unrestricted,
					WorkspaceID:     testWorkspaceA,
					ProfileID:       "p1",
				}, nil
			})
			policy := newPolicyForTest(t, facts, &consentCacheStub{}, audit, slog.Default())
			req := testRequest(ActorAgentSession, testWorkspaceA, testWorkspaceB)
			req.Target, req.ReadOnly = target, true
			decision, err := policy.Authorize(t.Context(), req)
			if err != nil || !decision.Allowed || decision.Source != SourceAgentGrant || decision.PromptEligible {
				t.Fatalf("Authorize = %#v, %v", decision, err)
			}
			if len(audit.records) != 1 || audit.records[0].ActorProfileID != "p1" || audit.records[0].Target != target {
				t.Fatalf("audit = %#v", audit.records)
			}
		})
	}
	t.Run("Should cap every non-operator creation at its persisted ceiling", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			origin           Origin
			definition, want string
		}{
			{Origin{Kind: ActorHuman}, Unrestricted, Unrestricted},
			{Origin{Kind: ActorAgentSession}, Unrestricted, ""},
			{Origin{Kind: ActorAgentSession, Ceiling: Unrestricted}, "", ""},
			{Origin{Kind: ActorAutomation, Ceiling: Unrestricted}, Unrestricted, Unrestricted},
			{Origin{}, Unrestricted, ""},
		} {
			if got := tc.origin.Effective(tc.definition); got != tc.want {
				t.Fatalf("Effective(%#v,%q)=%q want %q", tc.origin, tc.definition, got, tc.want)
			}
		}
	})
}

func TestPermissionModeReach(t *testing.T) {
	t.Parallel()
	t.Run("Should reevaluate permission downgrades and grant revocation on retained reads", func(t *testing.T) {
		t.Parallel()
		facts := SessionFacts{Mode: ModeApproveAll, WorkspaceID: testWorkspaceA, ProfileID: "p1"}
		policy := newPolicyForTest(
			t,
			factsSourceFunc(func(context.Context, string) (SessionFacts, error) { return facts, nil }),
			&consentCacheStub{consent: ConsentAllow, ok: true},
			&auditEmitterSpy{},
			slog.Default(),
		)
		req := testRequest(ActorAgentSession, testWorkspaceA, testWorkspaceB)
		req.ReadOnly = true
		for _, tc := range []struct {
			name    string
			mode    Mode
			grant   string
			allowed bool
		}{
			{"Should allow approve-all", ModeApproveAll, "", true},
			{"Should deny after a mode downgrade", ModeDenyAll, "", false},
			{"Should allow an unrestricted grant", ModeDenyAll, Unrestricted, true},
			{"Should deny after grant revocation", ModeDenyAll, "", false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				facts.Mode, facts.WorkspaceAccess = tc.mode, tc.grant
				got, err := policy.Authorize(t.Context(), req)
				if err != nil || got.Allowed != tc.allowed {
					t.Fatalf("Authorize(%s, %q) = %#v, %v", tc.mode, tc.grant, got, err)
				}
			})
		}
	})
	otherProfile := ScopeTarget(testWorkspaceB, "p2")
	sameWorkspaceOtherProfile := ScopeTarget(testWorkspaceA, "p2")
	userOtherProfile := ScopeTarget("", "p2")
	aggregate := TargetRef{Kind: TargetAggregate, Surface: "session-catalog", AllProfiles: true}
	unresolved := TargetRef{Kind: TargetUnresolved}
	for _, tc := range []struct {
		name     string
		mode     Mode
		grant    string
		consent  *consentCacheStub
		target   TargetRef
		readOnly bool
		want     Decision
	}{
		{"Should let approve-all read a workspace in another profile", ModeApproveAll, "", nil, otherProfile, true, Decision{Allowed: true, Source: SourcePermissionMode}},
		{"Should let approve-all read its own workspace in another profile", ModeApproveAll, "", nil, sameWorkspaceOtherProfile, true, Decision{Allowed: true, Source: SourcePermissionMode}},
		{"Should let approve-all read the User scope of another profile", ModeApproveAll, "", nil, userOtherProfile, true, Decision{Allowed: true, Source: SourcePermissionMode}},
		{"Should let approve-all read All projects aggregates", ModeApproveAll, "", nil, aggregate, true, Decision{Allowed: true, Source: SourcePermissionMode}},
		{"Should let approve-all read an unresolved target", ModeApproveAll, "", nil, unresolved, true, Decision{Allowed: true, Source: SourcePermissionMode}},
		{"Should allow approve-all writes to another profile", ModeApproveAll, "", nil, otherProfile, false, Decision{Allowed: true, Source: SourcePermissionMode}},
		{"Should allow approve-all writes to aggregates", ModeApproveAll, "", nil, TargetRef{Kind: TargetAggregate, Surface: "layout", ProfileID: "p1"}, false, Decision{Allowed: true, Source: SourcePermissionMode}},
		{"Should keep approve-all writes to another workspace of the same profile", ModeApproveAll, "", nil, ScopeTarget(testWorkspaceB, "p1"), false, Decision{Allowed: true, Source: SourcePermissionMode}},
		{"Should let approve-all write to an unresolved target so a missing session reads as not found", ModeApproveAll, "", nil, unresolved, false, Decision{Allowed: true, Source: SourcePermissionMode}},
		{"Should deny deny-all writes to another profile on the mode axis", ModeDenyAll, "", nil, otherProfile, false, Decision{Source: SourceDenied, Denial: DenialModeDenyAll}},
		{"Should deny deny-all writes to an unresolved target on the mode axis", ModeDenyAll, "", nil, unresolved, false, Decision{Source: SourceDenied, Denial: DenialModeDenyAll}},
		{"Should ask approve-reads before a write to another profile", ModeApproveReads, "", &consentCacheStub{}, otherProfile, false, Decision{Source: SourceDenied, PromptEligible: true, Denial: DenialConsentRequired}},
		{"Should ask approve-reads before a write to an unresolved target", ModeApproveReads, "", &consentCacheStub{}, unresolved, false, Decision{Source: SourceDenied, PromptEligible: true, Denial: DenialConsentRequired}},
		{"Should allow consented approve-reads writes to another profile", ModeApproveReads, "", &consentCacheStub{consent: ConsentAllow, ok: true}, otherProfile, false, Decision{Allowed: true, Source: SourceSessionConsent}},
		{"Should ask approve-reads before reading another profile", ModeApproveReads, "", &consentCacheStub{}, otherProfile, true, Decision{Source: SourceDenied, PromptEligible: true, Denial: DenialConsentRequired}},
		{"Should ask approve-reads before reading an unresolved target", ModeApproveReads, "", &consentCacheStub{}, unresolved, true, Decision{Source: SourceDenied, PromptEligible: true, Denial: DenialConsentRequired}},
		{"Should honor approve-reads session consent for aggregates", ModeApproveReads, "", &consentCacheStub{consent: ConsentAllow, ok: true}, aggregate, true, Decision{Allowed: true, Source: SourceSessionConsent}},
		{"Should honor an approve-reads session rejection", ModeApproveReads, "", &consentCacheStub{consent: ConsentReject, ok: true}, otherProfile, true, Decision{Source: SourceDenied, Denial: DenialConsentRejected}},
		{"Should never let deny-all read another profile", ModeDenyAll, "", nil, otherProfile, true, Decision{Source: SourceDenied, Denial: DenialModeDenyAll}},
		{"Should never let deny-all read aggregates", ModeDenyAll, "", nil, aggregate, true, Decision{Source: SourceDenied, Denial: DenialModeDenyAll}},
		{"Should never let deny-all read an unresolved target", ModeDenyAll, "", nil, unresolved, true, Decision{Source: SourceDenied, Denial: DenialModeDenyAll}},
		{"Should keep the grant reaching writes in another profile", ModeDenyAll, Unrestricted, nil, otherProfile, false, Decision{Allowed: true, Source: SourceAgentGrant}},
		{"Should ask approve-edits before reading another profile", ModeApproveEdits, "", &consentCacheStub{}, otherProfile, true, Decision{Source: SourceDenied, PromptEligible: true, Denial: DenialConsentRequired}},
		{"Should honor approve-edits session consent in another workspace", ModeApproveEdits, "", &consentCacheStub{consent: ConsentAllow, ok: true}, ScopeTarget(testWorkspaceB, "p1"), false, Decision{Allowed: true, Source: SourceSessionConsent}},
		{"Should honor an approve-edits session rejection", ModeApproveEdits, "", &consentCacheStub{consent: ConsentReject, ok: true}, ScopeTarget(testWorkspaceB, "p1"), true, Decision{Source: SourceDenied, Denial: DenialConsentRejected}},
		{"Should ask auto before writing to the User scope", ModeAuto, "", &consentCacheStub{}, ScopeTarget("", "p1"), false, Decision{Source: SourceDenied, PromptEligible: true, Denial: DenialConsentRequired}},
		{"Should honor auto session consent for aggregates", ModeAuto, "", &consentCacheStub{consent: ConsentAllow, ok: true}, aggregate, true, Decision{Allowed: true, Source: SourceSessionConsent}},
		{"Should honor an auto session rejection", ModeAuto, "", &consentCacheStub{consent: ConsentReject, ok: true}, otherProfile, true, Decision{Source: SourceDenied, Denial: DenialConsentRejected}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			consent := tc.consent
			if consent == nil {
				consent = &consentCacheStub{}
			}
			facts := factsSourceFunc(func(context.Context, string) (SessionFacts, error) {
				return SessionFacts{
					Mode:            tc.mode,
					WorkspaceAccess: tc.grant,
					WorkspaceID:     testWorkspaceA,
					ProfileID:       "p1",
				}, nil
			})
			audit := &auditEmitterSpy{}
			policy := newPolicyForTest(t, facts, consent, audit, slog.Default())
			req := testRequest(ActorAgentSession, testWorkspaceA, testWorkspaceB)
			req.Target, req.ReadOnly = tc.target, tc.readOnly
			decision, err := policy.Authorize(t.Context(), req)
			if err != nil || decision != tc.want {
				t.Fatalf("Authorize = %#v, %v; want %#v", decision, err, tc.want)
			}
			if len(audit.records) != 1 || audit.records[0].Allowed != tc.want.Allowed {
				t.Fatalf("audit = %#v, want one record of the decision", audit.records)
			}
		})
	}
	t.Run("Should explain each denial axis without naming the target", func(t *testing.T) {
		t.Parallel()
		for _, denial := range []Denial{DenialModeDenyAll, DenialConsentRequired, DenialConsentRejected, DenialFolders} {
			message := DenialMessage(Decision{Denial: denial})
			if message == DenialHint || message == "" {
				t.Fatalf("DenialMessage(%q) = %q, want specific guidance", denial, message)
			}
			for _, leaked := range []string{testWorkspaceB, "p2", "sess-"} {
				if strings.Contains(message, leaked) {
					t.Fatalf("DenialMessage(%q) = %q leaks %q", denial, message, leaked)
				}
			}
		}
	})
	t.Run("Should reject an unresolved target that carries an owner", func(t *testing.T) {
		t.Parallel()
		policy := newPolicyForTest(
			t,
			&modeSourceStub{mode: ModeApproveAll},
			&consentCacheStub{},
			&auditEmitterSpy{},
			slog.Default(),
		)
		req := testRequest(ActorAgentSession, testWorkspaceA, testWorkspaceB)
		req.Target, req.ReadOnly = TargetRef{Kind: TargetUnresolved, WorkspaceID: testWorkspaceB}, true
		if _, err := policy.Authorize(t.Context(), req); !errors.Is(err, ErrInvalidRequest) {
			t.Fatalf("Authorize error = %v, want ErrInvalidRequest", err)
		}
	})
}

// UT-001 applies one mode table to all places, with folders as the outer limit.
func TestPlaceReach(t *testing.T) {
	t.Parallel()
	targets := map[string]TargetRef{
		"ws:" + testWorkspaceB + ":other": ScopeTarget(testWorkspaceB, "other"),
		"user:other":                      ScopeTarget("", "other"),
		"profile:other":                   {Kind: TargetAggregate, ProfileID: "other", Surface: "layout"},
		"all":                             {Kind: TargetAggregate, AllProfiles: true, Surface: "catalog"},
		"computer:other":                  {Kind: TargetComputer, ComputerID: "other"},
	}
	for place, target := range targets {
		t.Run("Should apply the same level to "+place, func(t *testing.T) {
			t.Parallel()
			if got := target.PlaceKey(); got != place {
				t.Fatalf("place key = %q, want %q", got, place)
			}
			req := testRequest(ActorAgentSession, testWorkspaceA, testWorkspaceB)
			req.Target = target
			facts := SessionFacts{WorkspaceID: testWorkspaceA, ProfileID: "home"}
			source := factsSourceFunc(func(context.Context, string) (SessionFacts, error) { return facts, nil })
			consent := &consentCacheStub{}
			policy := newPolicyForTest(t, source, consent, &auditEmitterSpy{}, slog.Default())
			for _, mode := range []Mode{ModeApproveAll, ModeApproveReads, ModeApproveEdits, ModeAuto, ModeDenyAll} {
				facts.Mode = mode
				for _, grant := range []string{"", Unrestricted} {
					facts.WorkspaceAccess = grant
					for _, read := range []bool{true, false} {
						req.ReadOnly = read
						decision, err := policy.Authorize(t.Context(), req)
						allow := grant != "" || mode == ModeApproveAll
						ask := !allow && mode != ModeDenyAll
						if err != nil || decision.Allowed != allow || decision.PromptEligible != ask ||
							(!allow && !ask && decision.Denial != DenialModeDenyAll) {
							t.Fatalf("mode=%s grant=%q read=%t: %+v, %v", mode, grant, read, decision, err)
						}
					}
				}
			}
			facts.Confined = true
			facts.Mode = ModeApproveAll
			facts.WorkspaceAccess = Unrestricted
			consent.consent, consent.ok = ConsentAllow, true
			folder := t.TempDir()
			root := folder + "-outside"
			policy.workspaceInFolders = func(_ context.Context, id string, paths []string) bool {
				return id == testWorkspaceB && len(paths) > 0 && filepath.Dir(root) == paths[0]
			}
			for _, paths := range [][]string{nil, {folder}} {
				facts.WorkspacePaths = paths
				decision, err := policy.Authorize(t.Context(), req)
				if err != nil || decision.Denial != DenialFolders || decision.PromptEligible || decision.Allowed {
					t.Fatalf("confined decision = %+v, %v", decision, err)
				}
			}
			root = filepath.Join(folder, "inside")
			decision, err := policy.Authorize(t.Context(), req)
			if err != nil || decision.Allowed != (target.Kind == TargetWorkspace) {
				t.Fatalf("inside decision = %+v, %v", decision, err)
			}
		})
	}
}
