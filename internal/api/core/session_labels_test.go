package core_test

import (
	"testing"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func TestSessionCatalogRotation(t *testing.T) {
	t.Run(
		"Should retain the pin slot, label group and folder on the successor with a child approval",
		func(t *testing.T) {
			t.Parallel()
			f := newInstanceCatalogFixture(t)
			ctx := t.Context()
			main := f.adopt(t, "coder")
			const next = "sess-next"
			f.register(t, next, "coder")
			pin, err := f.db.PinSession(ctx, catalogWorkspace, main.MainSessionID)
			if err != nil || pin.PinnedAt == nil {
				t.Fatalf("pin: %+v, %v", pin, err)
			}
			now := store.FormatTimestamp(main.CreatedAt)
			f.exec(t, "UPDATE sessions SET pin_position=-3 WHERE id=?", main.MainSessionID)
			f.exec(t, `INSERT INTO session_label_groups (id,profile_id,name,name_key,mode,position)
			VALUES ('g',?,'Priority','priority','single',0)`, main.ProfileID)
			f.exec(t, `INSERT INTO session_labels (id,profile_id,group_id,name,name_key,color,position)
			VALUES ('a',?,'g','A','a','blue',0)`, main.ProfileID)
			f.exec(t, `INSERT INTO session_label_state (session_id,profile_id,workspace_id,revision)
			VALUES (?,?,?,4)`, main.MainSessionID, main.ProfileID, catalogWorkspace)
			f.exec(t, `INSERT INTO session_label_assignments VALUES (?,?,'a')`, main.ProfileID, main.MainSessionID)
			f.exec(t, `INSERT INTO session_folders (id,profile_id,workspace_id,name,position,created_at,updated_at)
			VALUES ('f1',?,?,'Work',0,?,?)`, main.ProfileID, catalogWorkspace, now, now)
			f.exec(t, `INSERT INTO session_placements (session_id,profile_id,workspace_id,folder_id,position,updated_at)
			VALUES (?,?,?,'f1',7,?)`, main.MainSessionID, main.ProfileID, catalogWorkspace, now)
			if err := f.db.Instances().PublishRotation(ctx, agentinstance.RotationPublication{
				InstanceID: main.ID, PredecessorID: main.MainSessionID, SuccessorID: next,
			}); err != nil {
				t.Fatal(err)
			}
			f.register(t, "sess-child", "helper")
			f.exec(t, `UPDATE sessions SET parent_session_id=?,lineage_kind='provenance' WHERE id='sess-child'`, next)
			f.exec(
				t,
				`INSERT INTO session_pending_interactions (interaction_id,session_id,kind,provider_request_id,status,created_at)
			VALUES ('approval','sess-child','permission','provider','pending',?)`,
				now,
			)
			const group = "&label_view=rows&include_labels=true&label_group_by=g"
			var page contract.SessionCatalogResponse
			f.read(t, "", group+"&label_bucket=a&sort=attention&limit=1&board_column=needs_you", false, &page)
			if len(page.Sessions) != 1 || page.Page.Total == nil || *page.Page.Total != 1 {
				t.Fatalf("grouped page: %+v", page)
			}
			row := &page.Sessions[0]
			if row.ID != next || row.PinnedAt == nil || !row.PinnedAt.Equal(*pin.PinnedAt) || row.FolderID != "f1" ||
				len(row.SessionLabels) != 1 || row.SessionLabels[0].ID != "a" ||
				row.BoardColumn != session.BoardNeedsYou ||
				row.InstanceSummary == nil || row.InstanceSummary.InstanceID != main.ID {
				t.Fatalf("successor: %+v", row)
			}
			var slots int
			if err := f.db.DB().QueryRowContext(ctx, `SELECT count(*) FROM sessions WHERE
			(id=? AND pinned_at IS NULL AND pin_position IS NULL) OR (id=? AND pin_position=-3)`, main.MainSessionID, next).Scan(&slots); err != nil || slots != 2 {
				t.Fatalf("rotation pin slots: %d, %v", slots, err)
			}
			var facets contract.SessionCatalogFacetsResponse
			f.read(t, "/facets", group, false, &facets)
			if facets.Facets.Board.NeedsYou < 1 || facets.Facets.InstancesNeedingAttention != 1 {
				t.Fatalf("rotation facets: %+v", facets)
			}
			for _, bucket := range facets.LabelBuckets {
				if bucket.LabelID != nil && *bucket.LabelID == "a" && bucket.Total == 1 {
					return
				}
			}
			t.Fatalf("missing priority bucket: %+v", facets.LabelBuckets)
		},
	)
}
