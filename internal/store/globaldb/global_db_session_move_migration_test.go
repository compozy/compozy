package globaldb

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestSessionMoveJournalProtocol(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should select the persisted protocol before a manifest exists and retain unsupported rows",
		func(t *testing.T) {
			t.Parallel()
			ctx := globalMigrationTestContext(t)
			path := filepath.Join(t.TempDir(), GlobalDatabaseName)
			db, err := reopenGlobalMigrationDB(t.Context(), t, path)
			if err != nil {
				t.Fatal(err)
			}
			for _, fixture := range []struct{ id, protocol string }{
				{"mv_supported", remoteproto.SessionMoveProtocol}, {"mv_future", "session_move/2"},
			} {
				if err := db.InsertSessionMove(ctx, &store.SessionMove{
					MoveID:       fixture.id,
					Protocol:     fixture.protocol,
					Role:         store.MoveRoleSource,
					Phase:        store.MovePending,
					SessionID:    "sess-" + fixture.id,
					AdmittedJSON: `{"message":"continue here"}`,
				}); err != nil {
					t.Fatal(err)
				}
				if err := db.InsertSessionMoveRoute(ctx, store.SessionMoveRoute{
					MoveID: fixture.id, Protocol: fixture.protocol, Phase: store.MovePending,
				}); err != nil {
					t.Fatal(err)
				}
			}
			if err := db.Close(ctx); err != nil {
				t.Fatal(err)
			}
			db, err = reopenGlobalMigrationDB(t.Context(), t, path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(testutil.Context(t)); err != nil {
					t.Error(err)
				}
			})
			for _, id := range []string{"mv_supported", "mv_future"} {
				source, exists, err := db.SessionMove(ctx, id)
				if err != nil || !exists || source.Phase != store.MovePending || source.PayloadDigest != "" ||
					source.AdmittedJSON != `{"message":"continue here"}` {
					t.Fatalf("reopened source row = %#v, %t, %v", source, exists, err)
				}
				route, exists, err := db.SessionMoveRoute(ctx, id)
				if err != nil || !exists || route.Protocol != source.Protocol {
					t.Fatalf("reopened route row = %#v, %t, %v", route, exists, err)
				}
				for _, protocol := range []string{source.Protocol, route.Protocol} {
					codec, err := remoteproto.MoveProtocol(protocol)
					if id == "mv_supported" && (codec != remoteproto.SessionMoveProtocol || err != nil) {
						t.Fatalf("codec = %q, %v", codec, err)
					}
					if id == "mv_future" && !errors.Is(err, remoteproto.ErrMoveProtocolUnsupported) {
						t.Fatalf("future codec error = %v", err)
					}
				}
				unchanged, exists, err := db.SessionMove(ctx, id)
				if err != nil || !exists || unchanged != source {
					t.Fatalf("codec selection changed the journal: %#v, %t, %v", unchanged, exists, err)
				}
			}
		},
	)
}
