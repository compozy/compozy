//go:build integration

package delegation_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/httpapi"
	apitestutil "github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/delegation"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/worktree"
)

type peerLink struct {
	ctx    context.Context
	router http.Handler
	key    ed25519.PrivateKey
	db     *globaldb.GlobalDB
	lost   bool
}

func (l *peerLink) Link(context.Context, remoteproto.ComputerID) (computers.Link, error) {
	return l, nil
}
func (l *peerLink) ID() remoteproto.ComputerID       { return "target" }
func (l *peerLink) Current(ctx context.Context) bool { return ctx.Err() == nil }
func (l *peerLink) Reach(context.Context) (remoteproto.AgentReach, error) {
	return remoteproto.AgentReach{Protocol: remoteproto.AgentReachProtocol, Nonce: "current"}, nil
}
func (l *peerLink) RefreshReach(ctx context.Context) (remoteproto.AgentReach, error) {
	return l.Reach(ctx)
}

func (l *peerLink) SignDelegation(
	_ context.Context,
	id remoteproto.ComputerID,
	op, nonce string,
	raw []byte,
) (string, error) {
	return remoteproto.SignDelegation(l.key, remoteproto.AgentCallProof{Protocol: remoteproto.DelegationProtocol,
		AccountID: "account", DeviceID: "device", SourceComputerID: "source", TargetComputerID: id, ID: rand.Text(),
		IssuedAt: time.Now().Unix(), CallDigest: remoteproto.AgentCallDigest(op, []byte(nonce), raw)})
}

func (l *peerLink) VerifyDelegation(
	_ context.Context,
	_ remotehost.Principal,
	op, nonce, proof string,
	raw []byte,
) (remotehost.VerifiedCaller, error) {
	b := remoteproto.AgentCallBinding{AccountID: "account", DeviceID: "device", TargetComputerID: l.ID(),
		CallDigest: remoteproto.AgentCallDigest(op, []byte(nonce), raw)}
	parsed, err := remoteproto.ParseDelegation(proof, b, time.Now())
	if err != nil {
		return remotehost.VerifiedCaller{}, err
	}
	jwk, err := remoteproto.NewPublicJWK(l.key.Public())
	if err != nil {
		return remotehost.VerifiedCaller{}, err
	}
	p, err := parsed.Verify(jwk, time.Now())
	return remotehost.VerifiedCaller{Kind: remotehost.CallerComputer, ComputerID: p.SourceComputerID}, err
}
func (l *peerLink) RoundTrip(req *http.Request, wait computers.WaitClass) (*http.Response, error) {
	deadline, ok := req.Context().Deadline()
	if !ok {
		return nil, errors.New("missing peer deadline")
	}
	if req.Body != nil {
		defer func() { _ = req.Body.Close() }()
	}
	switch req.URL.Path {
	case delegation.PeerPath + "prepare":
		if wait != computers.WaitLong || time.Until(deadline) < 40*time.Second {
			return nil, computers.ErrOffline
		}
	case delegation.PeerPath + "follow":
		if wait != computers.WaitPatient || time.Until(deadline) < 25*time.Second {
			return nil, computers.ErrOffline
		}
	}
	ctx, cancel := context.WithDeadline(l.ctx, deadline)
	defer cancel()
	rec := httptest.NewRecorder()
	l.router.ServeHTTP(rec, req.WithContext(ctx))
	if l.lost && req.URL.Path == delegation.PeerPath+"start" {
		l.lost = false
		return nil, computers.ErrRequestFailed
	}
	return rec.Result(), nil
}

func newPeerLink(t *testing.T) (*peerLink, *delegation.Client) {
	t.Helper()
	home := t.TempDir()
	db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(home, globaldb.GlobalDatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	link := &peerLink{
		db:  db,
		key: key,
		ctx: apitestutil.RemoteRequestContext(t, remoteproto.ScopeSessions, remoteproto.ScopeFilesW),
	}
	target := &delegation.Target{Home: home, DB: db, Timeout: time.Minute, Now: time.Now,
		Check: func(context.Context, *delegation.Admission, string) (delegation.Check, error) {
			return delegation.Check{WorkspaceID: "project", ProfileID: "profile"}, nil
		}}
	peer := &delegation.Peer{
		Host:   link,
		Target: target,
		Linked: func(context.Context, remoteproto.ComputerID) error { return nil },
	}
	link.router = httpapi.NewRemoteOperatorHandler(false, httpapi.WithDelegationPeer(peer))
	return link, &delegation.Client{Host: link, Links: link, Timeout: time.Minute}
}

func (l *peerLink) seed(t *testing.T, id string, files []worktree.PackedFile) *delegation.Call {
	t.Helper()
	grant := delegation.Grant{
		SessionID:   "parent",
		ProfileID:   "profile",
		Agent:       "agent",
		WorkspaceID: "project",
		Depth:       1,
		Level:       config.PermissionModeDenyAll,
		Approvals:   "none",
		Tools:       delegation.Bound{Mode: store.PermissionList},
		Skills:      delegation.Bound{Mode: store.PermissionList},
		MCPServers:  delegation.Bound{Mode: store.PermissionList},
	}
	a := delegation.Admission{Grant: grant, Request: delegation.Request{Choice: delegation.Named, Task: "Inspect",
		Pack: worktree.FilePack{Commit: "head", Listed: []string{"notes"}, Files: files}}}
	manifest, err := json.Marshal(&a)
	if err != nil {
		t.Fatal(err)
	}
	at := store.FormatTimestamp(time.Now())
	row := store.TargetDelegation{
		SourceComputerID: "source",
		DelegationID:     id,
		WorkspaceID:      "project",
		SessionID:        "child-" + id,
		Phase:            "reserved",
		PreparedJson:     "{}",
		ManifestJson:     string(manifest),
		ProgressJson:     `{"ProfileID":"profile"}`,
		Revision:         1,
		CreatedAt:        at,
		UpdatedAt:        at,
		LastSeenAt:       at,
	}
	if err := l.db.InsertTargetDelegation(t.Context(), &row); err != nil {
		t.Fatal(err)
	}
	return &delegation.Call{ID: id, Grant: &grant}
}

func TestPrivateDelegationRoute(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should accept the file limit, reject excess bytes and recover a partial upload (IT-015)",
		func(t *testing.T) {
			t.Parallel()
			link, client := newPeerLink(t)
			for _, size := range []int64{5 << 20, worktree.MaxPackBytes, worktree.MaxPackBytes + 1} {
				path := filepath.Join(t.TempDir(), "payload")
				file, err := os.Create(path)
				if err != nil {
					t.Fatal(err)
				}
				hash := sha256.New()
				_, err = io.CopyN(io.MultiWriter(file, hash), zeroStream{}, size)
				if err := errors.Join(err, file.Close()); err != nil {
					t.Fatal(err)
				}
				digest := hex.EncodeToString(hash.Sum(nil))
				call := link.seed(
					t,
					fmt.Sprintf("pack-%d", size),
					[]worktree.PackedFile{{Path: "notes", Size: size, Digest: digest}},
				)
				call.Part = &delegation.Part{Kind: "files", Size: size, Digest: digest}
				ctx := t.Context()
				if size == 5<<20 {
					partial := filepath.Join(t.TempDir(), "partial")
					if err := os.WriteFile(partial, []byte("short"), 0600); err != nil {
						t.Fatal(err)
					}
					answer, err := client.Send(ctx, "target", "payload", call, partial)
					if err != nil || answer.Refusal == "" {
						t.Fatalf("partial: %+v %v", answer, err)
					}
					row, err := link.db.TargetDelegation(ctx, "source", call.ID)
					if err != nil || row.PartsJson != "" {
						t.Fatalf("accepted partial: %v", err)
					}
				}
				answer, err := client.Send(ctx, "target", "payload", call, path)
				if err != nil || (answer.Refusal != "") != (size > worktree.MaxPackBytes) {
					t.Fatalf("size %d: %+v %v", size, answer, err)
				}
				if size <= worktree.MaxPackBytes && (answer.State == nil || answer.State.Phase != "received") {
					t.Fatal("missing receipt")
				}
			}
		},
	)
	t.Run("Should preserve long peer deadlines and replay a lost start (IT-007, IT-025)", func(t *testing.T) {
		t.Parallel()
		link, client := newPeerLink(t)
		ctx := t.Context()
		call := link.seed(t, "first", nil)
		plan, err := client.Send(ctx, "target", "prepare", call, "")
		if err != nil || plan.Prepared == nil {
			t.Fatalf("prepare: %+v %v", plan, err)
		}
		link.lost = true
		if _, err := client.Send(ctx, "target", "start", call, ""); !errors.Is(err, computers.ErrRequestFailed) {
			t.Fatal(err)
		}
		before, err := link.db.TargetDelegation(ctx, "source", call.ID)
		if err != nil || before.RequestJson == "" {
			t.Fatal("start did not commit")
		}
		replay, err := client.Send(ctx, "target", "start", call, "")
		if err != nil || replay.State == nil || replay.State.Revision != before.Revision {
			t.Fatalf("replay: %+v %v", replay, err)
		}
		call.Cursors = map[string]int64{call.ID: before.Revision}
		answer, err := client.Send(ctx, "target", "follow", call, "")
		if err != nil || answer.Refusal != "" || len(answer.Changes) != 0 {
			t.Fatalf("follow: %+v %v", answer, err)
		}
	})
}

type zeroStream struct{}

func (zeroStream) Read(p []byte) (int, error) { clear(p); return len(p), nil }
