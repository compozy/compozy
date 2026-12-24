// Suite: palette Sessions view filters
// Invariant: every state chip resolves through the one badge dictionary, Idle
// means the idle badge and never the runtime-health or unknown states that
// share its band, counts describe the whole scope rather than a page, and a
// list offers no chip that would leave it empty.
// Boundary IN: chip predicates, chip counts, and the chips a list offers.
// Boundary OUT: ordering, data fetching, and rendered chip behavior.
import { describe, expect, it } from "vitest";

import type { SessionPayload } from "@/systems/session";

import {
  paletteSessionFilter,
  paletteSessionFilterChoices,
  paletteSessionFilterCounts,
  type PaletteSessionFilterId,
} from "../palette-session-filters";
import { sessionPermissionDefaults } from "@/systems/session/mocks/fixtures";

function session(overrides: Partial<SessionPayload> = {}): SessionPayload {
  return {
    board_column: "done",
    pull_request: null,
    pull_request_lookup: null,
    supervision: null,
    scope: "workspace",
    ...sessionPermissionDefaults,
    effective_workspace_access: "",
    profile_name: "default",
    profile_id: "00000000000000000000000000",
    id: "session-1",
    name: "Refactor session store",
    agent_name: "claude",
    runtime: {
      status: "ready",
      transition: "initial_bind",
      effective: { provider: "claude" },
      selection_revision: 0,
    },
    workspace_id: "workspace-1",
    workspace_path: "/workspace/compozy",
    state: "active",
    badge: "idle",
    attachable: true,
    available_commands: [],
    created_at: "2026-07-20T12:00:00Z",
    updated_at: "2026-07-20T12:01:00Z",
    ...overrides,
    archived_at: overrides.archived_at ?? null,
    pending_interactions: overrides.pending_interactions ?? [],
  };
}

const CATALOG: SessionPayload[] = [
  session({ id: "s-input", badge: "waiting-for-input", name: "Chargeback flow" }),
  session({ id: "s-auth", badge: "waiting-for-auth", name: "Rotate tokens" }),
  session({ id: "s-failed", badge: "failed", name: "TF upgrade", agent_name: "codex" }),
  session({ id: "s-running", badge: "running", name: "Fix payment retries" }),
  session({ id: "s-done", badge: "done", name: "Release notes draft", agent_name: "gemini" }),
  session({ id: "s-idle", badge: "idle", name: "Regen OpenAPI types" }),
  session({ id: "s-hung", badge: "hung", name: "Stuck indexer" }),
  session({ id: "s-unhealthy", badge: "unhealthy", name: "Flaky bridge" }),
  session({ id: "s-stopped", badge: "stopped", name: "Archived sweep" }),
  session({
    id: "s-unknown",
    badge: "not-a-badge" as SessionPayload["badge"],
    name: "Mystery run",
  }),
];

function idsFor(filterId: PaletteSessionFilterId): string[] {
  const filter = paletteSessionFilter(filterId);
  return CATALOG.flatMap(entry => (filter.matches(entry, "en") ? [entry.id] : []));
}

describe("palette session filters (UT-061)", () => {
  it("Should class each chip through the badge dictionary", () => {
    expect(idsFor("needs-you")).toEqual(["s-input", "s-auth", "s-failed"]);
    expect(idsFor("working")).toEqual(["s-running"]);
    expect(idsFor("finished")).toEqual(["s-done"]);
    expect(idsFor("all")).toHaveLength(CATALOG.length);
  });

  it("Should keep Idle to the idle badge alone, leaving the rest reachable under All", () => {
    expect(idsFor("idle")).toEqual(["s-idle"]);
    for (const id of ["s-hung", "s-unhealthy", "s-stopped", "s-unknown"]) {
      expect(idsFor("all")).toContain(id);
    }
  });

  it("Should count every chip over the whole scope, zeros included", () => {
    expect(paletteSessionFilterCounts(CATALOG)).toEqual({
      all: 10,
      "needs-you": 3,
      working: 1,
      finished: 1,
      idle: 1,
    });
    expect(paletteSessionFilterCounts([])).toEqual({
      all: 0,
      "needs-you": 0,
      working: 0,
      finished: 0,
      idle: 0,
    });
  });

  it("Should offer only the states the list has, and keep the active one so it can be left", () => {
    const offered = (badges: SessionPayload["badge"][], active: PaletteSessionFilterId) =>
      paletteSessionFilterChoices(
        paletteSessionFilterCounts(badges.map(badge => ({ badge }))),
        active
      ).map(filter => filter.id);

    expect(offered(["running", "idle"], "all")).toEqual(["all", "working", "idle"]);
    expect(offered(["running", "running"], "all")).toEqual([]);
    expect(offered(["running"], "finished")).toEqual(["all", "working", "finished"]);
    expect(paletteSessionFilterChoices(undefined, "all")).toEqual([]);
  });
});
