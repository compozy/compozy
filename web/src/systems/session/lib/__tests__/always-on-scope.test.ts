// Suite: always-on scope signal (#2471 BR-3, BR-4)
// Invariant: a drawer or strip counts the non-archived instances of its scope (`""` is User) and
// reports needs you over working over none; a paused agent waiting on the operator is needs you.
// Owning layer: session lib; the instance list is plain fixture data.
import { describe, expect, it } from "vitest";

import { agentInstanceFixture } from "@/systems/agent/mocks";
import { defaultProfileFixture, scratchProfileFixture } from "@/systems/profiles/mocks/fixtures";
import type { AgentInstancePayload } from "@/systems/agent";

import {
  alwaysOnResidentProfileIds,
  alwaysOnReadUnreported,
  alwaysOnTargetUnread,
  groupAlwaysOnDrawerTarget,
} from "../always-on-drawer-target";
import { alwaysOnScopeSignal, alwaysOnSignal } from "../always-on-scope";
import {
  mergeAlwaysOnProfilePages,
  type AlwaysOnProfilePages,
} from "../always-on-shelf-profile-merge";
import type { SessionPayload } from "../../types";
import { profileSessionGroups } from "../session-list-groups";
import {
  alwaysOnKnownInstances,
  alwaysOnRemoteShelfInstances,
  alwaysOnShelfInstances,
  alwaysOnShelfSignal,
  computerReadsAlwaysOnShelf,
  readableProfileNames,
} from "../always-on-shelf";

function instance(id: string, overrides: Partial<AgentInstancePayload> = {}): AgentInstancePayload {
  return agentInstanceFixture({ id, main_session_id: `sess-${id}`, ...overrides });
}

describe("alwaysOnScopeSignal", () => {
  it("UT-030: Should report needs you over working", () => {
    const instances = [
      instance("a", { activity: "working" }),
      instance("b", { needs_attention: true }),
      instance("c", { workspace_id: "ws-other", needs_attention: true }),
    ];
    expect(alwaysOnScopeSignal(instances, "ws-compozy")).toEqual({
      count: 2,
      signal: "needs_you",
      needsYou: 1,
      working: 1,
    });
  });

  it("UT-031: Should report working when no agent needs you", () => {
    const instances = [instance("a", { activity: "working" }), instance("b")];
    expect(alwaysOnScopeSignal(instances, "ws-compozy")).toMatchObject({
      count: 2,
      signal: "working",
    });
  });

  it("UT-032: Should report no signal for quiet or paused agents and count only live states", () => {
    const instances = [
      instance("a", { state: "paused", pause_reason: "manual" }),
      instance("b"),
      // An archived row the list may still carry never counts.
      instance("c", { state: "archived" as AgentInstancePayload["state"] }),
    ];
    expect(alwaysOnScopeSignal(instances, "ws-compozy")).toEqual({
      count: 2,
      signal: null,
      needsYou: 0,
      working: 0,
    });
  });

  it("Should count a paused agent waiting on the operator as needs you (US-004 EC-1)", () => {
    const instances = [instance("a", { state: "paused", needs_attention: true })];
    expect(alwaysOnScopeSignal(instances, "ws-compozy").signal).toBe("needs_you");
  });

  it("Should read User scope agents under @user", () => {
    const instances = [instance("a", { workspace_id: "" }), instance("b")];
    expect(alwaysOnScopeSignal(instances, "@user").count).toBe(1);
  });
});

// Invariant (US-007, BR-9): the Always-on shelf counts every computer's agents in the list's
// scope and never reads a daemon older than `kind=always_on` (v0.8.6, #2237).
describe("Always-on shelf scope", () => {
  it("UT-067: Should aggregate the agents in scope across computers", () => {
    const local = [
      instance("a", { workspace_id: "ws-alpha", needs_attention: true }),
      instance("b", { workspace_id: "ws-other" }),
    ];
    const remote = [instance("c", { workspace_id: "ws-remote-alpha", activity: "working" })];
    const scope = { kind: "project", workspaceId: "ws-alpha" } as const;
    expect(
      alwaysOnShelfSignal([
        alwaysOnShelfInstances(local, scope),
        // A remote computer's own workspaces matched to the focused project.
        alwaysOnShelfInstances(remote, scope, ["ws-remote-alpha"]),
      ])
    ).toEqual({ count: 2, signal: "needs_you", needsYou: 1, working: 1 });
    expect(alwaysOnShelfInstances(local, { kind: "all" })).toHaveLength(2);
    expect(
      alwaysOnShelfInstances([...local, instance("u", { workspace_id: "" })], { kind: "user" })
    ).toHaveLength(1);
    expect(alwaysOnShelfInstances(local, null)).toEqual([]);
  });

  it("UT-067: Should keep the count unknown while any counted computer's agents are unknown", () => {
    const local = [instance("a", { needs_attention: true })];
    const remote = [instance("c", { activity: "working" })];
    // Loading, failed with nothing to show, or a profile the read could not reach.
    expect(alwaysOnKnownInstances({})).toBeNull();
    expect(alwaysOnKnownInstances({ instances: remote, unreadProfiles: ["ops"] })).toBeNull();
    expect(alwaysOnKnownInstances({ instances: remote, unreadProfiles: [] })).toBe(remote);
    expect(alwaysOnShelfSignal([local, alwaysOnKnownInstances({})])).toBeUndefined();
    expect(alwaysOnShelfSignal([local, alwaysOnKnownInstances({ instances: remote })])).toEqual({
      count: 2,
      signal: "needs_you",
      needsYou: 1,
      working: 1,
    });
  });

  it("UT-067: Should read only a remote computer's live profiles and wait while it connects", () => {
    const remote = [instance("c", { workspace_id: "ws-remote" })];
    const profiles = [defaultProfileFixture, scratchProfileFixture];
    const counted = (
      read: Parameters<typeof alwaysOnRemoteShelfInstances>[0]["read"],
      instances?: Parameters<typeof alwaysOnRemoteShelfInstances>[0]["instances"]
    ) =>
      alwaysOnRemoteShelfInstances({
        read,
        profiles,
        instances,
        scope: { kind: "all" },
        matchedWorkspaceIds: null,
      });

    // An archived profile refuses the instance read, so it is never asked for.
    expect(readableProfileNames(profiles)).toEqual([defaultProfileFixture.name]);
    expect(readableProfileNames(undefined)).toBeUndefined();
    // Connecting is unknown; an offline computer shows its note and counts none.
    expect(counted("connecting", { instances: remote })).toBeNull();
    expect(counted("offline", { instances: remote })).toEqual([]);
    expect(counted("ok")).toBeNull();
    expect(counted("ok", { instances: remote })).toEqual(remote);
    expect(
      alwaysOnRemoteShelfInstances({
        read: "ok",
        profiles: [scratchProfileFixture],
        instances: undefined,
        scope: { kind: "all" },
        matchedWorkspaceIds: null,
      })
    ).toEqual([]);
  });

  it.each([
    { version: "0.8.5", reads: false },
    { version: "v0.7.9", reads: false },
    { version: "0.8.6", reads: true },
    { version: "0.10.0", reads: true },
    { version: "1.0.0-rc.1", reads: true },
    { version: "", reads: false },
    { version: "  ", reads: false },
    { version: "dev", reads: true },
  ])("UT-039: Should read a remote computer at $version: $reads", ({ version, reads }) => {
    expect(computerReadsAlwaysOnShelf(version)).toBe(reads);
  });

  it("UT-039: Should read the local daemon even when it reports no version", () => {
    expect(computerReadsAlwaysOnShelf("", false)).toBe(true);
    expect(computerReadsAlwaysOnShelf("0.8.5", false)).toBe(false);
  });
});

describe("profile group drawer target", () => {
  const owners = [{ id: "alice", name: "alice", archived: false }];
  const facets = {
    by_profile: [
      {
        profile_id: "alice",
        facets: {
          terminal_approvals: 0,
          instances_needing_attention: 0,
          all: 1,
          working: 0,
          needs_you: 0,
          finished: 0,
          idle: 1,
          board: { needs_you: 0, working: 0, waiting: 0, in_review: 0, done: 0 },
        },
      },
    ],
  };
  const instances = [
    instance("in-scope", { profile_id: "alice", workspace_id: "ws-docs" }),
    instance("elsewhere-a", { profile_id: "alice", workspace_id: "ws-api", needs_attention: true }),
    instance("elsewhere-b", { profile_id: "alice", workspace_id: "ws-api", activity: "working" }),
    instance("user", { profile_id: "alice", workspace_id: "" }),
    instance("other-profile", { profile_id: "bob", workspace_id: "ws-docs" }),
  ];

  it("UT-051: Should count and signal only the profile's agents in the list's project", () => {
    const [group] = profileSessionGroups(facets, {
      profiles: owners,
      scope: { kind: "project", workspaceId: "ws-docs" },
    });
    const selected = groupAlwaysOnDrawerTarget(group!).select(instances);
    expect(selected.map(agent => agent.id)).toEqual(["in-scope"]);
    expect(alwaysOnSignal(selected)).toEqual({
      count: 1,
      signal: null,
      needsYou: 0,
      working: 0,
    });
  });

  it("UT-051: Should narrow a remote profile group to its matched workspaces", () => {
    const [group] = profileSessionGroups(facets, {
      profiles: owners,
      scope: { kind: "project", workspaceId: "ws-docs" },
      matchedWorkspaceIds: ["ws-docs", "ws-docs-2"],
      computerId: "cmp_devbox",
    });
    const selected = groupAlwaysOnDrawerTarget(group!).select([
      ...instances,
      instance("matched", { profile_id: "alice", workspace_id: "ws-docs-2" }),
    ]);
    expect(selected.map(agent => agent.id)).toEqual(["in-scope", "matched"]);
  });

  it("UT-051: Should read every scope under All projects and only User agents in User scope", () => {
    const all = profileSessionGroups(facets, { profiles: owners, scope: { kind: "all" } });
    expect(groupAlwaysOnDrawerTarget(all[0]!).select(instances)).toHaveLength(4);
    const user = profileSessionGroups(facets, { profiles: owners, scope: { kind: "user" } });
    expect(
      groupAlwaysOnDrawerTarget(user[0]!)
        .select(instances)
        .map(agent => agent.id)
    ).toEqual(["user"]);
  });

  it("Should keep a profile whose only residents are agents in scope under Drawer or Strip [US-003 EC-3]", () => {
    // `instance_threads=exclude` facets: bob has no session rows, only agents.
    const excluded = {
      by_profile: [
        facets.by_profile[0]!,
        { profile_id: "bob", facets: { ...facets.by_profile[0]!.facets, all: 0, idle: 0 } },
      ],
    };
    const people = [
      ...owners,
      { id: "bob", name: "bob", archived: false },
      { id: "carol", name: "carol", archived: false },
    ];
    const residents = [
      ...instances,
      instance("carol-archived", {
        profile_id: "carol",
        workspace_id: "ws-docs",
        state: "archived" as AgentInstancePayload["state"],
      }),
    ];
    const scope = { kind: "project", workspaceId: "ws-docs" } as const;
    const groups = profileSessionGroups(excluded, {
      profiles: people,
      scope,
      residentProfileIds: alwaysOnResidentProfileIds(residents, scope, undefined),
    });

    expect(groups.map(group => [group.key, group.total, group.hasResident ?? false])).toEqual([
      ["profile:alice", 1, true],
      ["profile:bob", 0, true],
    ]);
    expect(
      groupAlwaysOnDrawerTarget(groups[1]!)
        .select(residents)
        .map(agent => agent.id)
    ).toEqual(["other-profile"]);
    // Outside the list's scope, bob's agent keeps no group.
    expect(
      profileSessionGroups(excluded, {
        profiles: people,
        scope: { kind: "user" },
        residentProfileIds: alwaysOnResidentProfileIds(residents, { kind: "user" }, undefined),
      }).map(group => group.key)
    ).toEqual(["profile:alice"]);
  });

  it("Should leave a read state to the list only when no shown group reports it [#2471]", () => {
    const [alice] = profileSessionGroups(facets, { profiles: owners, scope: { kind: "all" } });
    const none = new Set<string>();
    const failed = { failed: true, unreadProfiles: [] };
    // A read failed for every profile: always the list too, shown groups or not (O-1).
    expect(alwaysOnReadUnreported([], none, failed)).toBe(true);
    expect(alwaysOnReadUnreported([alice!], none, failed)).toBe(true);
    expect(alwaysOnReadUnreported([alice!], new Set([alice!.key]), failed)).toBe(true);
    expect(alwaysOnReadUnreported([{ ...alice!, offline: true }], none, failed)).toBe(true);
    // An unread profile: only a shown group whose profile it is reports it.
    const unread = (profile: string) => ({ failed: false, unreadProfiles: [profile] });
    expect(alwaysOnReadUnreported([alice!], none, unread("alice"))).toBe(false);
    expect(alwaysOnReadUnreported([alice!], none, unread("bob"))).toBe(true);
    expect(alwaysOnReadUnreported([alice!], none, { failed: false, unreadProfiles: [] })).toBe(
      false
    );
  });

  it("Should flag an unread profile only where its agents could sit [#2471]", () => {
    const alice = { lens: { profile: "alice" } };
    const everyone = { lens: { all_profiles: true as const } };
    expect(alwaysOnTargetUnread(alice, [])).toBe(false);
    expect(alwaysOnTargetUnread(everyone, [])).toBe(false);
    expect(alwaysOnTargetUnread(alice, ["bob"])).toBe(false);
    expect(alwaysOnTargetUnread(alice, ["bob", "alice"])).toBe(true);
    expect(alwaysOnTargetUnread(everyone, ["bob"])).toBe(true);
  });
});

// Invariant (US-007 AC-2): across one computer's profiles the shelf merges agents in the window
// sort, and never shows a row another profile's next page could still precede.
describe("mergeAlwaysOnProfilePages", () => {
  const at = (id: string, profile: string, day: number) =>
    ({
      id,
      profile_id: profile,
      updated_at: `2026-11-${String(day).padStart(2, "0")}T00:00:00Z`,
      created_at: "2026-10-01T00:00:00Z",
    }) as unknown as SessionPayload;
  const pages = (
    sk: string,
    sessions: SessionPayload[],
    nextCursor: string | null = null
  ): AlwaysOnProfilePages => ({ sk, profileId: sk, computerId: "local", sessions, nextCursor });

  it("Should merge profiles in the sort and stop at the profile that reads on", () => {
    const merged = mergeAlwaysOnProfilePages(
      [
        pages("default", [at("a-20", "default", 20), at("a-15", "default", 15)], "page-2"),
        pages("ops", [at("b-18", "ops", 18), at("b-10", "ops", 10)]),
      ],
      "last_activity",
      "en"
    );
    // `b-10` waits: default's next page may hold rows between the 15th and the 10th.
    expect(merged.sessions.map(session => session.id)).toEqual(["a-20", "b-18", "a-15"]);
    expect(merged.next).toEqual({ sk: "default", cursor: "page-2" });

    const done = mergeAlwaysOnProfilePages(
      [pages("default", [at("a-20", "default", 20)]), pages("ops", [at("b-18", "ops", 18)])],
      "last_activity",
      "en"
    );
    expect(done.sessions.map(session => session.id)).toEqual(["a-20", "b-18"]);
    expect(done.next).toBeNull();
  });
});
