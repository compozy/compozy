// Suite: cross-computer session merge and attention grouping (UT-060, UT-061, UT-085, UT-086)
// Invariant: multi-computer lists merge by updated_at desc, keep offline rows marked stale, and
// group Needs you → Working → Recent by the daemon's board column.
// Boundary IN: pure merge and grouping functions in packages/client-core/src/sessions.
// Boundary OUT: per-computer fetch and transport, owned by each client.

import { describe, expect, it } from "vitest";

import {
  filterSessionGroupsByComputer,
  mergeSessions,
  type AttentionSession,
} from "../attention-groups";
import { COMPUTER_SESSION_PAGE_LIMIT, mergeSessionPages } from "../merge-sessions";

function row(id: string, updatedAt: string, boardColumn: string): AttentionSession {
  return { id, updated_at: updatedAt, board_column: boardColumn };
}

describe("mergeSessionPages", () => {
  it("UT-085: Should merge sessions from multiple computers ordered by updated_at desc with computer provenance", () => {
    expect(COMPUTER_SESSION_PAGE_LIMIT).toBe(50);

    const merged = mergeSessionPages([
      {
        computer: { id: "cmp_a", name: "devbox", status: "connected" },
        sessions: [{ id: "a1", updated_at: "2026-04-10T00:00:03.000Z" }],
      },
      {
        computer: { id: "cmp_b", name: "studio", status: "connected" },
        sessions: [{ id: "b1", updated_at: "2026-04-10T00:00:05.000Z" }],
      },
    ]);

    expect(merged.map(item => item.session.id)).toEqual(["b1", "a1"]);
    expect(merged[0]).toMatchObject({ computerId: "cmp_b", computerName: "studio", stale: false });
    expect(merged[1]).toMatchObject({ computerId: "cmp_a", computerName: "devbox", stale: false });
  });

  it("UT-086: Should retain cached rows with stale: true when a computer goes offline", () => {
    const merged = mergeSessionPages([
      {
        computer: { id: "local", name: "This computer", status: "connected" },
        sessions: [{ id: "local-1", updated_at: "2026-04-10T00:00:05.000Z" }],
      },
      {
        computer: { id: "cmp_devbox", name: "devbox", status: "offline" },
        sessions: [{ id: "remote-1", updated_at: "2026-04-10T00:00:04.000Z" }],
      },
    ]);

    expect(merged.map(item => item.session.id)).toEqual(["local-1", "remote-1"]);
    expect(merged[0]?.stale).toBe(false);
    expect(merged[1]).toMatchObject({
      computerId: "cmp_devbox",
      computerName: "devbox",
      stale: true,
    });
  });
});

describe("mergeSessions", () => {
  it("UT-060: Should group Needs you, Working, then Recent and order by last activity inside a group", () => {
    const groups = mergeSessions([
      {
        computer: { id: "cmp_a", name: "devbox", status: "online" },
        sessions: [
          row("a-recent", "2026-12-12T10:00:09Z", "done"),
          row("a-needs-old", "2026-12-12T10:00:01Z", "needs_you"),
          row("a-working", "2026-12-12T10:00:03Z", "working"),
          row("a-waiting", "2026-12-12T10:00:08Z", "waiting"),
        ],
      },
      {
        computer: { id: "cmp_b", name: "studio", status: "online" },
        sessions: [
          row("b-needs-new", "2026-12-12T10:00:07Z", "needs_you"),
          row("b-working", "2026-12-12T10:00:05Z", "working"),
          row("b-review", "2026-12-12T10:00:02Z", "in_review"),
        ],
      },
    ]);

    expect(groups.map(group => group.id)).toEqual(["needs_you", "working", "recent"]);
    expect(groups.map(group => group.rows.map(item => item.session.id))).toEqual([
      ["b-needs-new", "a-needs-old"],
      ["b-working", "a-working"],
      ["a-recent", "a-waiting", "b-review"],
    ]);
    expect(groups[0]?.rows[0]).toMatchObject({ computerId: "cmp_b", computerName: "studio" });
  });

  it("UT-060: Should keep empty groups in display order", () => {
    const groups = mergeSessions([]);

    expect(groups).toEqual([
      { id: "needs_you", rows: [] },
      { id: "working", rows: [] },
      { id: "recent", rows: [] },
    ]);
  });

  it("UT-061: Should keep the last rows of an offline computer marked stale while others stay live", () => {
    const groups = mergeSessions([
      {
        computer: { id: "cmp_a", name: "devbox", status: "offline" },
        sessions: [row("a-working", "2026-12-12T10:00:03Z", "working")],
      },
      {
        computer: { id: "cmp_b", name: "studio", status: "online" },
        sessions: [row("b-working", "2026-12-12T10:00:01Z", "working")],
      },
    ]);

    const working = groups.find(group => group.id === "working")?.rows ?? [];
    expect(working.map(item => [item.session.id, item.stale])).toEqual([
      ["a-working", true],
      ["b-working", false],
    ]);
  });

  it("Should show only one computer's rows under the computer filter (US-012.AC-3)", () => {
    const groups = mergeSessions([
      {
        computer: { id: "cmp_a", name: "devbox", status: "online" },
        sessions: [row("a1", "2026-12-12T10:00:03Z", "working")],
      },
      {
        computer: { id: "cmp_b", name: "studio", status: "online" },
        sessions: [row("b1", "2026-12-12T10:00:01Z", "working")],
      },
    ]);

    const filtered = filterSessionGroupsByComputer(groups, "cmp_b");
    expect(filtered.flatMap(group => group.rows.map(item => item.session.id))).toEqual(["b1"]);
    expect(filterSessionGroupsByComputer(groups, null)).toEqual(groups);
  });
});
