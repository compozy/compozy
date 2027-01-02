// Suite: the snapshot of the fleet map
// Invariant: the snapshot depends only on the present reads. It never invents a leader, a question
// or a state, and a problem of one computer stays on that computer.
// Owning layer: pure data, from the reads of the web to the contract of the map.
import type { PendingInteraction } from "@compozy/client-core";
import { bodyForName } from "@compozy/ui/agent-bodies";
import { describe, expect, it } from "vitest";

import { agentInstanceFixture } from "@/systems/agent/mocks/instance-fixtures";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import type { SessionPayload } from "@/systems/session";
import { primarySessionFixture, sessionRuntime } from "@/systems/session/mocks/fixtures";

import type { FleetSnapshot } from "../../contract";
import { planWorld } from "../../layout/world";
import { plainStyle } from "../../mocks/plain-style";
import { buildScene } from "../../stage/build-scene";
import { seatLabel } from "../../stage/describe";
import { buildFleetSnapshot } from "../build-snapshot";
import { parseFleetKey } from "../fleet-keys";
import { childrenOf, needsYou, originOf, sessionById, stateCounts } from "../selectors";
import type { FleetComputerRead, FleetSnapshotInput } from "../snapshot-input";

const NOW = Date.parse("2026-12-28T17:00:00Z");
const LOCAL_ACCOUNT_ID = "cmp_mbp";
const STUDIO_ID = "cmp_studio";
const PROJECT = { id: "ws-store", name: "Store" };

/** A name that is the same as the id does not count as a title. */
const titleFor = (id: string) => `Work on ${id}`;
const isoBefore = (seconds: number) => new Date(NOW - seconds * 1_000).toISOString();

function row(id: string, overrides: Partial<SessionPayload> = {}): SessionPayload {
  return {
    ...primarySessionFixture,
    id,
    name: titleFor(id),
    badge: "running",
    lineage: null,
    pending_interactions: [],
    workspace_id: PROJECT.id,
    created_at: isoBefore(600),
    ...overrides,
  };
}

const onStudio = (id: string, overrides: Partial<SessionPayload> = {}) =>
  row(id, { computerId: STUDIO_ID, ...overrides });

function read(overrides: Partial<FleetComputerRead> = {}): FleetComputerRead {
  return {
    computer: LOCAL_COMPUTER,
    machine: { id: LOCAL_ACCOUNT_ID, device_kind: "macbook", model: "MacBook Pro" },
    catalog: "ready",
    instances: [],
    messages: [],
    workspaces: [PROJECT],
    matchedWorkspaceIds: null,
    ...overrides,
  };
}

const studioComputer = makeComputerFixture({
  id: STUDIO_ID,
  name: "studio",
  status: "connected",
  enabled: true,
});

const studio = (overrides: Partial<FleetComputerRead> = {}) =>
  read({
    computer: studioComputer,
    machine: { device_kind: "mac-studio", model: "Mac Studio" },
    ...overrides,
  });

const NO_FILTER = { profileName: null, search: "", sessionsOnly: false };

function build(
  sessions: readonly SessionPayload[],
  computers: readonly FleetComputerRead[] = [read(), studio()],
  overrides: Partial<FleetSnapshotInput> = {}
): FleetSnapshot {
  return buildFleetSnapshot({
    status: "ready",
    computers,
    sessions,
    filter: NO_FILTER,
    nowMs: NOW,
    locale: "en",
    ...overrides,
  });
}

function sessionOf(snapshot: FleetSnapshot, id: string) {
  const session = sessionById(snapshot, id);
  if (!session) throw new Error(`No session ${id} in the snapshot`);
  return session;
}

const originKind = (snapshot: FleetSnapshot, id: string) =>
  originOf(snapshot, sessionOf(snapshot, id)).kind;

function ask(overrides: Partial<PendingInteraction> = {}): PendingInteraction {
  return {
    interaction_id: "int-1",
    provider_request_id: "request-1",
    session_id: "asks",
    kind: "clarify",
    status: "pending",
    title: "Retry 3 times or 5 times?",
    choices_only: true,
    created_at: isoBefore(120),
    ...overrides,
  };
}

const asking = (overrides: Partial<PendingInteraction>, rest: Partial<SessionPayload> = {}) =>
  row("asks", { badge: "waiting-for-input", pending_interactions: [ask(overrides)], ...rest });

const interactionFor = (overrides: Partial<PendingInteraction>) =>
  sessionOf(build([asking(overrides)]), "asks").interaction;

describe("fleet snapshot", () => {
  it("Should give the same picture for the same reads and leave the reads unchanged", () => {
    const sessions = [row("lead"), onStudio("far")];
    const copy = structuredClone(sessions);
    expect(build(sessions)).toEqual(build(sessions));
    expect(sessions).toEqual(copy);
  });

  describe("families", () => {
    it("Should connect a session to its leader on another computer", () => {
      const snapshot = build([
        row("lead"),
        onStudio("far", {
          started_by: {
            kind: "computer",
            computer_id: LOCAL_ACCOUNT_ID,
            computer_name: "MacBook Pro",
            session_id: "lead",
          },
        }),
        onStudio("below", {
          started_by: { kind: "session", session_id: "far" },
        }),
      ]);
      const far = `${STUDIO_ID}/far`;
      expect(originOf(snapshot, sessionOf(snapshot, far))).toMatchObject({
        kind: "elsewhere",
        parent: { id: "lead", computerId: "local" },
      });
      expect(originOf(snapshot, sessionOf(snapshot, `${STUDIO_ID}/below`))).toMatchObject({
        kind: "here",
        parent: { id: far },
      });
    });

    it("Should show a subagent on another computer one time below its parent and in the counts (UT-029)", () => {
      const snapshot = build([
        row("lead"),
        onStudio("far", {
          lineage: {
            root_session_id: "far",
            kind: "spawn",
            spawn_role: "subagent",
            spawn_depth: 1,
            auto_stop_on_parent: true,
            notify_creator: true,
            spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
            permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
          },
          started_by: {
            kind: "computer",
            computer_id: LOCAL_ACCOUNT_ID,
            computer_name: "MacBook Pro",
            session_id: "lead",
          },
        }),
      ]);
      const far = `${STUDIO_ID}/far`;
      expect(childrenOf(snapshot, "lead").map(({ id }) => id)).toEqual([far]);
      expect(snapshot.sessions.filter(({ id }) => id === far)).toHaveLength(1);
      expect(stateCounts(snapshot).total).toBe(2);
    });

    it("Should keep two sessions with one id apart when they are on two computers", () => {
      const snapshot = build([row("same"), onStudio("same")]);
      expect(snapshot.sessions.map(({ id }) => parseFleetKey(id))).toEqual([
        { kind: "session", computerId: "local", sessionId: "same" },
        { kind: "session", computerId: STUDIO_ID, sessionId: "same" },
      ]);
    });

    it("Should tell a lost leader and a hidden creator from a session of the owner", () => {
      const snapshot = build([
        row("owned"),
        row("lost", { tree_parent_session_id: "removed" }),
        row("hidden", { started_by: { hidden: true } }),
        row("from-phone", { started_by: { kind: "device", computer_name: "iPhone" } }),
      ]);
      expect(originKind(snapshot, "owned")).toBe("owner");
      expect(originKind(snapshot, "lost")).toBe("unknown");
      expect(originKind(snapshot, "hidden")).toBe("unknown");
      expect(originKind(snapshot, "from-phone")).toBe("owner");
      expect(sessionOf(snapshot, "hidden").parentId).toBeNull();
    });
  });

  describe("computers", () => {
    it("Should show the last sessions of an offline computer asleep and without a question", () => {
      const offline = makeComputerFixture({
        ...studioComputer,
        status: "offline",
        lastConnectedLabel: "2 hours ago",
      });
      const snapshot = build(
        [
          row("here"),
          onStudio("worked"),
          onStudio("asked", {
            badge: "waiting-for-input",
            pending_interactions: [ask({ choices: ["Yes", "No"] })],
          }),
        ],
        [read(), studio({ computer: offline })]
      );
      expect(snapshot.computers[1]).toMatchObject({ link: "offline", lastSeen: "2 hours ago" });
      for (const id of ["worked", "asked"]) {
        const session = sessionOf(snapshot, `${STUDIO_ID}/${id}`);
        expect(session.state).toBe("asleep");
        expect(session.question).toBeUndefined();
        expect(session.interaction).toBeUndefined();
      }
      expect(sessionOf(snapshot, "here").state).toBe("working");
    });

    it("Should mark a failed catalog on its own computer and keep its last sessions", () => {
      const snapshot = build(
        [row("here"), onStudio("far")],
        [read(), studio({ catalog: "failed" })]
      );
      expect(snapshot.status).toBe("ready");
      expect(snapshot.computers.map(({ catalogFailed }) => catalogFailed ?? false)).toEqual([
        false,
        true,
      ]);
      expect(sessionOf(snapshot, `${STUDIO_ID}/far`).state).toBe("working");
    });

    it("Should give working session 2,001 a character of its own and count only finished ones", () => {
      const working = Array.from({ length: 2_001 }, (_, index) => onStudio(`work-${index}`));
      const snapshot = build(
        [...working, onStudio("ended", { badge: "done" })],
        [read({ finishedBeyondLimit: 0 }), studio({ finishedBeyondLimit: 40 })]
      );
      const states = snapshot.sessions.map(({ state }) => state);
      expect(states.filter(state => state === "working")).toHaveLength(2_001);
      expect(sessionOf(snapshot, `${STUDIO_ID}/work-2000`).title).toBe("Work on work-2000");
      expect(snapshot.computers.map(({ moreFinished }) => moreFinished)).toEqual([undefined, 40]);
    });

    // The lists call it "This computer". On the map it stands beside other machines.
    it("Should show the machine name of this computer", () => {
      const local = { ...LOCAL_COMPUTER, name: "This computer", machineName: "desk-mac" };
      const names = (computer: FleetComputerRead["computer"]) =>
        build([], [read({ computer })]).computers.map(shown => shown.name);
      expect(names(local)).toEqual(["desk-mac"]);
      expect(names({ ...local, machineName: undefined })).toEqual(["This computer"]);
    });

    it("Should keep a computer that the owner turned off", () => {
      const disabled = makeComputerFixture({ ...studioComputer, enabled: false });
      const snapshot = build([row("here")], [read(), studio({ computer: disabled })]);
      expect(snapshot.computers.map(({ link }) => link)).toEqual(["online", "disabled"]);
    });

    it("Should leave out the machine that an older computer does not report", () => {
      const snapshot = build([], [read(), studio({ machine: undefined })]);
      expect(snapshot.computers[0]).toMatchObject({ device: "macbook", model: "MacBook Pro" });
      expect(snapshot.computers[1]?.device).toBeUndefined();
    });

    it("Should keep the platform of an older computer for its icon", () => {
      const old = makeComputerFixture({
        ...studioComputer,
        platform: "windows_x86_64",
        iconKind: "windows",
      });
      const snapshot = build([], [read(), studio({ computer: old, machine: undefined })]);
      expect(snapshot.computers[1]).toMatchObject({
        platform: "windows_x86_64",
        iconKind: "windows",
      });
    });
  });

  describe("recent work", () => {
    const minutesAgo = (minutes: number) => isoBefore(minutes * 60);
    const released = { ...sessionRuntime("claude"), status: "unbound" as const };

    it.each<[string, boolean, Partial<SessionPayload>]>([
      ["finished 9 minutes ago", true, { badge: "done", attention_changed_at: minutesAgo(9) }],
      [
        "finished 11 minutes ago and changed now",
        false,
        { badge: "done", attention_changed_at: minutesAgo(11), updated_at: minutesAgo(0) },
      ],
      ["idle for 9 minutes", true, { badge: "idle", updated_at: minutesAgo(9) }],
      ["idle for 11 minutes", false, { badge: "idle", updated_at: minutesAgo(11) }],
      [
        "whose process stopped now after a long rest",
        false,
        {
          badge: "idle",
          runtime: released,
          created_at: minutesAgo(90),
          updated_at: minutesAgo(0),
        },
      ],
      [
        "that is new and has no process",
        true,
        { badge: "idle", runtime: released, created_at: minutesAgo(1), updated_at: minutesAgo(1) },
      ],
      // The state says enough.
      ["at work", false, { badge: "running", updated_at: minutesAgo(0) }],
    ])("Should mark a session %s: %s", (_name, recent, overrides) => {
      const shown = sessionOf(build([row("work", { state: "active", ...overrides })]), "work");
      expect(shown.recent ?? false).toBe(recent);
    });

    it("Should keep the work of an offline computer that it did not finish", () => {
      const offline = makeComputerFixture({ ...studioComputer, status: "offline" });
      const old = { updated_at: minutesAgo(300) };
      const snapshot = build(
        [
          onStudio("open", { badge: "running", ...old }),
          onStudio("ended", { badge: "done", ...old }),
        ],
        [read(), studio({ computer: offline })]
      );
      expect(sessionOf(snapshot, `${STUDIO_ID}/open`).recent).toBe(true);
      expect(sessionOf(snapshot, `${STUDIO_ID}/ended`).recent).toBeUndefined();
    });
  });

  describe("questions", () => {
    it.each([
      [1, ["Continue"]],
      [2, ["3 times", "5 times"]],
      [3, ["Red", "Green", "Blue"]],
    ])("Should offer %i choices on the card with their index as the id", (_count, choices) => {
      expect(interactionFor({ choices })).toEqual({
        id: "int-1",
        kind: "question",
        choices: choices.map((label, index) => ({ id: String(index), label })),
        waitingSince: isoBefore(120),
      });
    });

    it.each<[string, Partial<PendingInteraction>]>([
      ["more choices", { choices: ["1", "2", "3", "4"] }],
      ["free text", { choices_only: false }],
      ["a choice or free text", { choices: ["Tests", "Docs"], choices_only: false }],
      ["more than one answer", { choices: ["Tests", "Docs"], multiple: true }],
      [
        "a form",
        {
          questions: [
            { question: "Which color?", choices: ["Red", "Blue"] },
            { question: "Which size?", choices: ["S", "M"] },
          ],
        },
      ],
      ["a browser sign-in", { choices: ["Done"], tool_id: "compozy__browser_request_login" }],
    ])("Should send the owner to the session for %s", (_name, overrides) => {
      const session = sessionOf(build([asking(overrides)]), "asks");
      expect(session.state).toBe("needs_you");
      expect(session.interaction).toMatchObject({ id: "int-1", kind: "question" });
      expect(session.interaction?.choices).toBeUndefined();
    });

    it("Should offer an approval only when all the answers of its kind exist", () => {
      const ids = (decisions?: string[]) =>
        interactionFor({
          kind: "permission",
          decisions,
          place: { label: "project Docs", workspace_id: "ws-docs" },
          action_complete: true,
        })?.choices?.map(({ id }) => id);
      expect(ids(["allow-once", "allow-always", "reject-once"])).toEqual([
        "allow-once",
        "reject-once",
      ]);
      expect(ids(["allow-always", "reject-once"])).toBeUndefined();
      // A request to reach another project has three answers, and none of them is `reject-once`.
      const reach = ["allow-once", "allow-session", "reject-always"];
      expect(ids(reach)).toEqual(reach);
    });

    const approval: Partial<PendingInteraction> = {
      kind: "permission",
      title: "Run a command",
      decisions: ["allow-once", "reject-once"],
      action_complete: true,
    };

    it("Should show the action that an approval on the card allows", () => {
      const shown = interactionFor({ ...approval, action: { command: "make deploy" } });
      expect(shown?.action).toBe("command: make deploy");
      expect(shown?.incomplete).toBeUndefined();
      expect(shown?.choices?.map(({ id }) => id)).toEqual(["allow-once", "reject-once"]);
    });

    it.each<[string, Partial<PendingInteraction>, string[]]>([
      [
        "the computer hides a field",
        {
          action: { command: "make deploy" },
          action_complete: false,
          action_hidden_fields: ["env"],
        },
        ["env"],
      ],
      ["the computer does not say that it is complete", { action_complete: undefined }, []],
      ["the action does not fit", { action: { command: "x".repeat(200) } }, []],
      ["the action has too many lines", { action: { script: "a\nb\nc\nd\ne\nf" } }, []],
      ["the question does not fit", { title: "Change the file ".repeat(6) }, []],
    ])("Should only open or reject an approval when %s", (_name, overrides, hiddenFields) => {
      const shown = interactionFor({ ...approval, ...overrides });
      expect(shown?.incomplete).toEqual({ hiddenFields });
      expect(shown?.action).toBeUndefined();
      expect(shown?.choices?.map(({ id }) => id)).toEqual(["reject-once"]);
    });

    it("Should put the longest wait first, then keep the order of the computers", () => {
      const waits = (id: string, seconds: number, rest: Partial<SessionPayload> = {}) =>
        row(id, {
          badge: "waiting-for-input",
          pending_interactions: [ask({ session_id: id, created_at: isoBefore(seconds) })],
          ...rest,
        });
      const snapshot = build([
        waits("newest", 5),
        waits("tie-here", 60),
        waits("tie-far", 60, { computerId: STUDIO_ID }),
        waits("oldest", 900, { computerId: STUDIO_ID }),
        row("no-time", { badge: "needs-attention" }),
      ]);
      expect(needsYou(snapshot).map(({ id }) => id)).toEqual([
        `${STUDIO_ID}/oldest`,
        "tie-here",
        `${STUDIO_ID}/tie-far`,
        "newest",
        "no-time",
      ]);
    });
  });

  describe("always-on agents", () => {
    const agent = agentInstanceFixture({
      id: "ainst-triage",
      main_session_id: "",
      workspace_id: PROJECT.id,
    });

    it("Should give an agent without a session a home at rest", () => {
      const [home, ...others] = build([], [read({ instances: [agent] })]).sessions;
      expect(others).toEqual([]);
      expect(home).toMatchObject({
        title: agent.label,
        state: "idle",
        species: "robot",
        project: PROJECT.name,
        alwaysOn: { agentId: "agent:ainst-triage" },
      });
      expect(home?.look).toBeDefined();
      expect(home?.body).toBeDefined();
      expect(parseFleetKey(home?.id ?? "")).toEqual({
        kind: "agent",
        computerId: "local",
        instanceId: "ainst-triage",
      });
    });

    it("Should show an agent one time, on its main session, with the same home as before", () => {
      const working = { ...agent, main_session_id: "main" };
      const { sessions } = build([row("main")], [read({ instances: [working] })]);
      expect(sessions).toHaveLength(1);
      expect(sessions[0]).toMatchObject({
        id: "main",
        title: agent.label,
        state: "working",
        alwaysOn: { agentId: "agent:ainst-triage" },
      });
    });

    it("Should say why an agent is paused and let it sleep", () => {
      const paused = agentInstanceFixture({ ...agent, state: "paused", pause_reason: "manual" });
      const [home] = build([], [read({ instances: [paused] })]).sessions;
      expect(home?.state).toBe("asleep");
      expect(home?.alwaysOn?.pausedReason).toBeTruthy();
      expect(home?.alwaysOn?.nextCheck).toBeUndefined();
    });

    it("Should draw the saved body and give another agent the body of its name", () => {
      const dressed = agentInstanceFixture({
        ...agent,
        resolved_appearance: Object.assign({}, agent.resolved_appearance, {
          body: { id: "outfits/wizard", color: "#2aa8a8" },
        }),
      });
      const bodyFor = (instance: typeof agent) =>
        build([], [read({ instances: [instance] })]).sessions[0]?.body;
      expect(bodyFor(dressed)).toEqual({ body: "outfits/wizard", color: "#2aa8a8" });
      expect(bodyFor(agent)).toEqual({ body: bodyForName(agent.agent_name).id });
    });
  });

  describe("filters of the window", () => {
    const agent = agentInstanceFixture({
      id: "ainst-triage",
      label: "Triage Lead",
      main_session_id: "",
      workspace_id: PROJECT.id,
      profile_name: "work",
    });
    const titles = (overrides: Partial<FleetSnapshotInput["filter"]>, matched?: string[]) =>
      build([row("match")], [read({ instances: [agent], matchedWorkspaceIds: matched ?? null })], {
        filter: { ...NO_FILTER, ...overrides },
      }).sessions.map(({ title }) => title);

    it("Should apply the profile, the project, the search and the labels to agents", () => {
      const match = titleFor("match");
      const both = [match, "Triage Lead"];
      expect(titles({})).toEqual(both);
      expect(titles({ profileName: "work", search: "triage" }, [PROJECT.id])).toEqual(both);
      expect(titles({ profileName: "home" })).toEqual([match]);
      expect(titles({ search: "release" })).toEqual([match]);
      expect(titles({ sessionsOnly: true })).toEqual([match]);
      expect(titles({}, ["ws-other"])).toEqual([match]);
    });

    it("Should apply the Agent filter and the Project filter to agents", () => {
      const match = titleFor("match");
      const both = [match, "Triage Lead"];
      const is = (...values: string[]) => ({ match: "is" as const, values });
      const isNot = (...values: string[]) => ({ match: "is_not" as const, values });
      expect(titles({ projects: is(PROJECT.id), agents: is(agent.agent_name) })).toEqual(both);
      expect(titles({ projects: is("ws-other") })).toEqual([match]);
      expect(titles({ projects: isNot(PROJECT.id) })).toEqual([match]);
      expect(titles({ agents: is("another-agent") })).toEqual([match]);
      expect(titles({ agents: isNot(agent.agent_name) })).toEqual([match]);

      // The Project filter names projects of this computer, so an agent of another one stays.
      const { sessions } = build([], [studio({ instances: [agent] })], {
        filter: { ...NO_FILTER, projects: is("ws-other") },
      });
      expect(sessions.map(({ title }) => title)).toEqual(["Triage Lead"]);
    });

    it("Should not draw a leader that only the list shows for its children", () => {
      const snapshot = build([
        row("lead", { listContext: true }),
        row("child", { tree_parent_session_id: "lead" }),
      ]);
      expect(snapshot.sessions.map(({ id }) => id)).toEqual(["child"]);
      expect(originKind(snapshot, "child")).toBe("unknown");
    });
  });

  it("Should draw recent messages between drawn sessions from the clock of this computer", () => {
    const message = (id: string, seconds: number, sender = "lead") => ({
      id,
      kind: "message" as const,
      created_at: isoBefore(seconds),
      from: {
        computer_id: LOCAL_ACCOUNT_ID,
        computer_name: "MacBook Pro",
        session_id: sender,
        title: sender,
        agent_name: "general",
      },
      to: { session_id: "far", workspace_id: PROJECT.id },
    });
    const messages = [
      message("fresh", 12),
      message("ahead", -3),
      message("old", 61),
      message("from-nobody", 5, "removed"),
      { ...message("from-hidden", 5), from: { hidden: true } },
    ];
    const snapshot = build([row("lead"), onStudio("far")], [read(), studio({ messages })]);
    const ends = { from: "lead", to: `${STUDIO_ID}/far`, kind: "message" };
    expect(snapshot.messages).toEqual([
      { ...ends, id: `${STUDIO_ID}/fresh`, ageSeconds: 12 },
      { ...ends, id: `${STUDIO_ID}/ahead`, ageSeconds: 0 },
    ]);
  });

  describe("agents", () => {
    /** The accessible name of a session that stands on its own seat. */
    function nameOf(session: Partial<SessionPayload>, computers?: readonly FleetComputerRead[]) {
      const snapshot = build([row("build", { name: "Build", ...session })], computers);
      const world = planWorld(snapshot, plainStyle.metrics, 1.6);
      const seat = buildScene(world, snapshot, plainStyle, "en").seatOf.get("build");
      if (!seat) throw new Error("The session has no seat");
      return seatLabel(snapshot, seat, "en");
    }
    const codex = sessionRuntime("codex");

    it("Should announce the title, the agent, the state and the computer, not the provider", () => {
      const name = nameOf({ agent_name: "qa", runtime: codex });
      expect(name).toMatch(/^Build\. qa\. .*Working.* On .+\.$/);
      expect(name).not.toContain("Codex");
    });

    it("Should announce the label that this computer has for the agent", () => {
      const labels = read({ agentLabelOf: agent => (agent === "qa" ? "Quality" : null) });
      expect(nameOf({ agent_name: "qa", runtime: codex }, [labels])).toMatch(/^Build\. Quality\. /);
    });

    it("Should announce the provider only for a session without an agent name", () => {
      expect(nameOf({ agent_name: "", runtime: codex })).toMatch(/^Build\. Codex\. /);
    });

    it("Should name the leader on the group of a team, here and on another computer", () => {
      const below = { started_by: { kind: "session" as const, session_id: "lead" } };
      const far = {
        started_by: {
          kind: "computer" as const,
          computer_id: LOCAL_ACCOUNT_ID,
          computer_name: "MacBook Pro",
          session_id: "lead",
        },
      };
      const snapshot = build([
        row("lead", { name: "Ship refunds" }),
        row("one", below),
        row("two", { started_by: { kind: "session", session_id: "one" } }),
        onStudio("far-one", far),
        onStudio("far-two", far),
        onStudio("far-broken", { ...far, badge: "failed" }),
      ]);
      const world = planWorld(snapshot, plainStyle.metrics, 1.6);
      const { seatOf } = buildScene(world, snapshot, plainStyle, "en");
      const labelOf = (id: string) => seatLabel(snapshot, seatOf.get(id)!, "en");
      const team = /^Show the team of Ship refunds: 2 sessions on /;
      expect(labelOf("two")).toMatch(team);
      expect(labelOf(`${STUDIO_ID}/far-two`)).toMatch(team);
      // The one that failed stands beside the others, and it is still in their team.
      const crowd = seatOf.get(`${STUDIO_ID}/far-two`);
      expect(crowd?.seat.sessionIds).toHaveLength(2);
      expect(crowd?.counts).toMatchObject({ working: 2, failed: 1 });
    });

    it("Should count the team at its leader when every child has its own seat", () => {
      const snapshot = build([
        row("lead"),
        asking({}, { started_by: { kind: "session", session_id: "lead" } }),
      ]);
      const world = planWorld(snapshot, plainStyle.metrics, 1.6);
      const { seatOf } = buildScene(world, snapshot, plainStyle, "en");
      expect(seatOf.get("asks")?.seat.kind).toBe("child");
      expect(seatOf.get("lead")?.counts).toMatchObject({ working: 1, needs_you: 1 });
    });
  });

  it("Should map each provider to its character", () => {
    const providers = ["claude", "codex", "gemini", "cursor"];
    const { sessions } = build(
      providers.map(provider => row(provider, { runtime: sessionRuntime(provider) }))
    );
    expect(sessions.map(({ species }) => species)).toEqual([
      "robot",
      "monster",
      "worker",
      "visitor",
    ]);
  });
});
