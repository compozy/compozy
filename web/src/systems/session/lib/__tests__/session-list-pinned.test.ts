// Invariant (#2136): the Pinned shelf's counts (its toolbar toggle and its header) count pins, never
// the sessions a pin carries under it; past the read's page they report the page limit; while the
// read is off, loading or narrowed by a search they report nothing.
// Owning layer: lib (systems/session/lib).
import { describe, expect, it } from "vitest";

import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionPayload } from "../../types";
import { SESSION_LIST_PINNED_LIMIT, sessionListPinnedToggleCount } from "../session-list-pinned";

const pin: SessionPayload = {
  ...primarySessionFixture,
  id: "pin",
  pinned_at: "2026-11-18T09:00:00Z",
};
const carried: SessionPayload = {
  ...primarySessionFixture,
  id: "carried",
  pinned_at: null,
  lineage: {
    spawn_role: "worker",
    parent_session_id: pin.id,
    root_session_id: pin.id,
    spawn_depth: 1,
    auto_stop_on_parent: false,
    notify_creator: false,
    spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
    permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
  },
};
const read = (sessions: SessionPayload[], extra: { loading?: boolean; more?: boolean } = {}) => ({
  sessions,
  loading: extra.loading ?? false,
  more: extra.more ?? false,
});

describe("sessionListPinnedToggleCount", () => {
  it("Should count a pin once, not the session it carries", () => {
    expect(sessionListPinnedToggleCount(read([pin, carried]), false)).toBe(1);
  });

  it("Should report the page limit past the read's page", () => {
    expect(sessionListPinnedToggleCount(read([pin], { more: true }), false)).toBe(
      SESSION_LIST_PINNED_LIMIT
    );
  });

  it("Should report nothing while the read is off, loading or narrowed by a search", () => {
    expect(sessionListPinnedToggleCount(undefined, false)).toBeUndefined();
    expect(sessionListPinnedToggleCount(read([pin], { loading: true }), false)).toBeUndefined();
    expect(sessionListPinnedToggleCount(read([pin]), true)).toBeUndefined();
  });
});
