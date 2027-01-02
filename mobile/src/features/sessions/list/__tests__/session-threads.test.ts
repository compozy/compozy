// Invariant: which sessions the list shows, in which order, section, thread, and words. Owning layer:
// the pure model of the list (view, threads, sections, items, filter, and row).
import type { Locale } from "@compozy/i18n";

import { fixtureAgentSession, fixtureAlwaysOnSessions } from "@/data/fixture-always-on";
import { createFixtureDataSource } from "@/data/fixture-data-source";
import { fixtureLabelCatalog } from "@/data/fixture-session-details";
import {
  fixtureHomeSessions,
  fixtureLabels,
  fixtureSessionSummary,
  fixtureStudioSessions,
} from "@/data/fixture-sessions";
import { FIXTURE_NOW, fixtureComputersByStatus, minutesAgo } from "@/data/fixtures";
import { createMemoryStore } from "@/data/key-value-store";
import { ALL_PROJECTS_ID } from "@/data/session-summary";
import type { SessionSummary } from "@/data/sessions";

import { stripTileWidth } from "../session-agent-rows";
import { filterChips, filterGroups } from "../session-filter-options";
import {
  ALL_PROFILES,
  NO_FILTER,
  NO_LABEL,
  chosenProfile,
  filterCount,
  filteredComputers,
  matchFilter,
  sessionMatcher,
  toggleAutomation,
  toggleFilter,
  toggleUnlabeled,
  type SessionListFilter,
} from "../session-list-filter";
import {
  CHILD_LIMIT,
  DEFAULT_FOLDS,
  foldsAt,
  sessionListItems,
  toggleFold,
  toggleMore,
  type SessionFolds,
} from "../session-list-items";
import type { ComputerSessions } from "../session-list-model";
import { rowView } from "../session-row-model";
import { searchReads } from "../session-search-reads";
import { sessionLayout, type SessionSection } from "../session-sections";
import { listedSessions } from "../session-threads";
import { DEFAULT_VIEW, type SessionView } from "../session-view";
import { SessionViewStore, sessionViewStoreFor } from "../session-view-store";

const studio: ComputerSessions = {
  computer: fixtureComputersByStatus.online,
  sessions: fixtureStudioSessions,
  live: true,
  loaded: true,
  nextCursor: null,
};
const home: ComputerSessions = {
  computer: fixtureComputersByStatus.offline,
  sessions: fixtureHomeSessions,
  live: false,
  loaded: true,
  nextCursor: null,
};
const both = [studio, home];
const labeled: ComputerSessions = { ...studio, labelCatalog: fixtureLabelCatalog };

/** Needs you, Working, and Recent of every computer, the newest activity first. */
const STATUS_VIEW: SessionView = {
  ...DEFAULT_VIEW,
  sort: "last_activity",
  groupBy: "status",
  computers: "together",
};

function sections(
  computers: readonly ComputerSessions[],
  filter: SessionListFilter = NO_FILTER,
  search = "",
  view = STATUS_VIEW,
  shelf = false
) {
  return sessionLayout({
    shelf,
    searching: search !== "",
    computers: filteredComputers(computers, filter),
    match: sessionMatcher(filter, search, "en"),
    view,
    now: FIXTURE_NOW,
    locale: "en",
  });
}

const threadsOf = ({ threads }: SessionSection) =>
  threads.map(({ root, children }) =>
    [root, ...children].map(({ session }) => session.id).join(" > ")
  );

/** Each section with its count and its threads, as "root > children". */
function outline(...input: Parameters<typeof sections>) {
  return sections(...input).map(section => [
    `${section.title} ${section.count}`,
    ...threadsOf(section),
  ]);
}

/** The top sessions of a list without groups, in their order. */
const orderOf = (computers: readonly ComputerSessions[], view: Partial<SessionView>) =>
  sections(computers, NO_FILTER, "", {
    ...DEFAULT_VIEW,
    groupBy: "none",
    computers: "together",
    ...view,
  }).flatMap(({ threads }) => threads.map(({ root }) => root.session.id));

const session = (id: string, change: Partial<SessionSummary> = {}) =>
  fixtureSessionSummary({ id, updated_at: minutesAgo(10), ...change });
const child = (id: string, parent: string, change: Partial<SessionSummary> = {}) =>
  session(id, { tree_parent_session_id: parent, ...change });
const only = (...sessions: SessionSummary[]): ComputerSessions[] => [{ ...studio, sessions }];

describe("session sections", () => {
  it("Should group the sessions of every computer, the newest activity first (US-012)", () => {
    expect(outline(both)).toEqual([
      ["Needs you 3", "ses_refund_migration", "ses_ledger_v2", "ses_rollback"],
      [
        "Working 4",
        "ses_replay > ses_replay_kiosko > ses_replay_early",
        "ses_checkout",
        "ses_backup",
      ],
      ["Recent 4", "ses_spei", "ses_images", "ses_router", "ses_retry"],
    ]);
  });

  it("Should put a pinned thread first, also while it needs the user", () => {
    const pinned = session("pinned", {
      pinned_at: minutesAgo(1),
      badge: "waiting-for-auth",
      board_column: "needs_you",
    });
    expect(outline(only(session("other"), pinned))).toEqual([
      ["Pinned 1", "pinned"],
      ["Recent 1", "other"],
    ]);
  });

  it("Should lift a thread when a child waits for an answer, but not when a child failed", () => {
    const asks = { badge: "waiting-for-input", board_column: "needs_you" } as const;
    const failed = { badge: "failed", board_column: "needs_you" } as const;
    expect(outline(only(session("root"), child("asks", "root", asks)))).toEqual([
      ["Needs you 1", "root > asks"],
    ]);
    expect(outline(only(session("root"), child("failed", "root", failed)))).toEqual([
      ["Recent 1", "root > failed"],
    ]);
  });

  it("Should keep a session whose parent is absent or points back at it", () => {
    const rows = only(child("lost", "gone"), child("a", "b"), child("b", "a"));
    expect(outline(rows)).toEqual([["Recent 3", "lost", "b", "a"]]);
  });

  it("Should show a fork on its own and an archived parent only with its child", () => {
    const fork = session("fork", {
      lineage: { kind: "fork", parent_session_id: "root" } as SessionSummary["lineage"],
    });
    expect(outline(only(session("root"), fork))).toEqual([["Recent 2", "root", "fork"]]);

    const archived = session("archived", { archived_at: minutesAgo(5) });
    const entry = { ...studio, sessions: [child("kept", "archived")], ancestors: [archived] };
    expect(outline([entry])).toEqual([["Recent 2", "archived > kept"]]);
    expect(outline([{ ...entry, sessions: [] }])).toEqual([]);
  });
});

describe("session view", () => {
  it("Should group by project in each computer, the newest session first, by default", () => {
    const view = sections(both, NO_FILTER, "", DEFAULT_VIEW).map(({ title, sections: groups }) => [
      title,
      ...groups.map(group => [group.title, ...threadsOf(group)]),
    ]);
    expect(view).toEqual([
      [
        "Studio MacBook Pro",
        [
          "platform",
          "ses_replay > ses_replay_kiosko > ses_replay_early",
          "ses_refund_migration",
          "ses_ledger_v2",
          "ses_spei",
          "ses_rollback",
          "ses_retry",
        ],
        ["storefront", "ses_checkout", "ses_images"],
      ],
      ["Home iMac", ["home-lab", "ses_backup", "ses_router"]],
    ]);
  });

  it("Should not move a row by creation or by name when a session gets a message", () => {
    const at = (created: number, updated = created) => ({
      created_at: minutesAgo(created),
      updated_at: minutesAgo(updated),
    });
    const before = only(
      session("new", { name: "Zebra", ...at(10) }),
      session("old", { name: "Apple", ...at(90) })
    );
    const after = only(
      session("new", { name: "Zebra", ...at(10) }),
      session("old", { name: "Apple", ...at(90, 0), badge: "waiting-for-input" }),
      child("reply", "old", at(0))
    );
    for (const [computers, active] of [
      [before, "new"],
      [after, "old"],
    ] as const) {
      expect(orderOf(computers, { sort: "created" })).toEqual(["new", "old"]);
      expect(orderOf(computers, { sort: "name" })).toEqual(["old", "new"]);
      expect(orderOf(computers, { sort: "last_activity" })[0]).toBe(active);
      expect(orderOf(computers, { sort: "attention" })[0]).toBe(active);
    }
  });

  it("Should join the sessions of two computers in the chosen order", () => {
    const row = (id: string, name: string, minutes: number) =>
      session(id, { name, updated_at: minutesAgo(minutes) });
    const two = [
      { ...studio, sessions: [row("s1", "Bravo", 10), row("s2", "Delta", 30)] },
      { ...home, sessions: [row("h1", "Alpha", 20), row("h2", "Charlie", 40)] },
    ];
    expect(orderOf(two, { sort: "created" })).toEqual(["s1", "h1", "s2", "h2"]);
    expect(orderOf(two, { sort: "name" })).toEqual(["h1", "s1", "h2", "s2"]);
  });

  it("Should sort by one label order when two computers have different ones", () => {
    const { labels, ...catalog } = fixtureLabelCatalog;
    const reversed = labels.map(label => ({ ...label, position: labels.length - label.position }));
    const priorities = (from: typeof labels) =>
      from.filter(label => /urgent|high/i.test(label.name));
    const rows = (prefix: string, from: typeof labels) =>
      priorities(from).map(label =>
        session(`${prefix}_${label.name.toLowerCase()}`, { session_labels: [label] })
      );
    const two = [
      { ...labeled, sessions: rows("s", labels) },
      {
        ...home,
        labelCatalog: { ...catalog, labels: reversed },
        sessions: rows("h", reversed),
      },
    ];
    const order = orderOf(two, { labelSort: "single:priority" });
    expect(order.map(id => id.split("_")[1])).toEqual(["urgent", "urgent", "high", "high"]);
  });

  it("Should group and sort by the labels of a group, in the order of the catalog", () => {
    const twice = session("twice", {
      session_labels: [fixtureLabels.storefront, fixtureLabels.payments],
    });
    const plain = session("plain", { updated_at: minutesAgo(5) });
    const urgent = session("urgent", { session_labels: [fixtureLabels.urgent] });
    const computers = [{ ...labeled, sessions: [plain, urgent, twice, child("part", "twice")] }];
    const byArea = { ...DEFAULT_VIEW, labelGroup: "multiple:area" };
    expect(outline(computers, NO_FILTER, "", byArea)).toEqual([
      ["Payments 1", "twice > part"],
      ["Storefront 1", "twice > part"],
      ["No Area 2", "plain", "urgent"],
    ]);
    // The thread is in two groups, and each row of the list still has its own key.
    const keys = sessionListItems(
      sections(computers, NO_FILTER, "", byArea),
      foldsAt("expanded")
    ).map(({ key }) => key);
    expect(new Set(keys).size).toBe(keys.length);

    expect(orderOf(computers, { labelSort: "single:priority" })).toEqual([
      "urgent",
      "plain",
      "twice",
    ]);
  });

  it("Should use the default while no session or computer can serve the choice", () => {
    const view = { ...DEFAULT_VIEW, labelGroup: "multiple:gone" };
    expect(outline(only(session("a")), NO_FILTER, "", view)).toEqual([["platform 1", "a"]]);
    const byProfile: SessionView = { ...DEFAULT_VIEW, groupBy: "profile" };
    const work = session("work", { profile_name: "Work" });
    const personal = session("personal", { profile_name: "Personal" });
    expect(outline(only(work), NO_FILTER, "", byProfile)).toEqual([["platform 1", "work"]]);
    expect(outline(only(work, personal), NO_FILTER, "", byProfile)).toEqual([
      ["Personal 1", "personal"],
      ["Work 1", "work"],
    ]);
  });

  it("Should keep a project named none apart from the sessions without a project", () => {
    const named = session("named", { workspace_name: "none" });
    const lost = session("lost", { workspace_name: null, workspace_path: null });
    expect(outline(only(named, lost), NO_FILTER, "", DEFAULT_VIEW)).toEqual([
      ["none 1", "named"],
      ["No Project 1", "lost"],
    ]);
  });

  it("Should keep the view after a restart, and drop a value that it does not know", () => {
    const storage = createMemoryStore();
    new SessionViewStore(storage).change({ sort: "name", folds: "collapsed" });
    const kept = { ...DEFAULT_VIEW, sort: "name", folds: "collapsed" };
    expect(new SessionViewStore(storage).getSnapshot()).toEqual(kept);

    storage.set("sessions.view", JSON.stringify({ ...kept, sort: "manual" }));
    expect(new SessionViewStore(storage).getSnapshot()).toEqual({ ...kept, sort: "created" });
    storage.set("sessions.view", "not JSON");
    expect(new SessionViewStore(storage).getSnapshot()).toEqual(DEFAULT_VIEW);
  });
});

describe("session threads", () => {
  const children = Array.from({ length: CHILD_LIMIT + 2 }, (_, index) =>
    child(`child_${index}`, "root", { updated_at: minutesAgo(20 + index) })
  );
  const late = child("late", "root", {
    updated_at: minutesAgo(90),
    badge: "running",
    board_column: "working",
  });
  const thread = only(session("root"), ...children, late);
  const root = `${studio.computer.computer.id}:root`;

  const opened = toggleFold(DEFAULT_FOLDS, root, false);

  const rowsOf = (
    folds: SessionFolds,
    { computers = thread, filter = NO_FILTER, search = "" } = {}
  ) =>
    sessionListItems(
      sections(computers, filter, search, DEFAULT_VIEW),
      folds,
      search !== ""
    ).flatMap(item => {
      if (item.kind === "session") return [item.row.session.id];
      return item.kind === "more" ? [`more ${item.hidden}`] : [];
    });

  it("Should fold every thread and open every group by default", () => {
    expect(rowsOf(DEFAULT_FOLDS)).toEqual(["root"]);
    expect(rowsOf(foldsAt("collapsed"))).toEqual([]);
    expect(rowsOf(foldsAt("expanded"))).toContain("child_0");
    // The user opens one group of a folded list. Its threads stay folded.
    const [group] = sections(thread, NO_FILTER, "", DEFAULT_VIEW);
    expect(rowsOf(toggleFold(foldsAt("collapsed"), group!.key, false))).toEqual(["root"]);
  });

  it("Should restore manual folds and Show more until the user selects a depth again", () => {
    const storage = createMemoryStore();
    const first = new SessionViewStore(storage);
    first.change({ folds: "collapsed" });
    const [group] = sections(thread, NO_FILTER, "", DEFAULT_VIEW);
    const groups = toggleFold(first.getFolds(), group!.key, false);
    const all = toggleMore(toggleFold(groups, root, false), root);
    first.setFolds(all);

    const next = new SessionViewStore(storage);
    expect(rowsOf(next.getFolds())).toContain("child_7");
    next.change({ sort: "name" });
    expect(next.getFolds()).toEqual(all);
    next.change({ folds: "collapsed" });
    expect(rowsOf(new SessionViewStore(storage).getFolds())).toEqual([]);
  });

  it("Should never hide an active child behind Show more", () => {
    const first = ["root", "child_0", "child_1", "child_2", "child_3", "child_4", "child_5"];
    expect(rowsOf(opened)).toEqual([...first, "late", "more 2"]);
    const all = [...first, "child_6", "child_7", "late", "more 0"];
    expect(rowsOf(toggleMore(opened, root))).toEqual(all);
  });

  it("Should open a folded group and thread when a search or a filter finds a child", () => {
    const [named, ...others] = children;
    const found = { ...named!, name: "Check the ledger", agent_name: "checker" };
    const computers = only(session("root"), found, ...others);
    const folded = foldsAt("collapsed");
    expect(rowsOf(folded, { computers, search: "ledger" })).toEqual(["root", "child_0"]);
    const filter = toggleFilter(NO_FILTER, "agent", "checker");
    expect(rowsOf(DEFAULT_FOLDS, { computers, filter })).toEqual(["root", "child_0"]);
    expect(rowsOf(folded, { computers, filter })).toEqual(["root", "child_0"]);
    // The folds of the user come back with the full list.
    expect(rowsOf(folded, { computers })).toEqual([]);
  });

  it("Should show the strongest state of folded children on their parent", () => {
    const [working] = sections([studio]).filter(({ key }) => key === "status:working");
    const replay = working!.threads[0]!;
    const view = (open: boolean) =>
      rowView(replay.root, {
        child: false,
        branch: { count: 2, open, signal: replay.childSignal },
        now: FIXTURE_NOW,
        locale: "en",
      });
    expect(view(true)).toMatchObject({ glyph: "running", needsYou: false });
    expect(view(false).glyph).toBe("failed");
    expect(view(false).accessibilityLabel).toContain("Working, failed below");
  });
});

describe("always-on agents", () => {
  const withAgents: ComputerSessions = {
    ...studio,
    sessions: [
      session("plain"),
      ...fixtureAlwaysOnSessions,
      child("run", "ses_ledger_guard", { badge: "failed" }),
    ],
  };
  const place = (alwaysOn: SessionView["alwaysOn"], change: Partial<SessionView> = {}) => ({
    ...DEFAULT_VIEW,
    ...change,
    alwaysOn,
  });
  const itemsOf = (view: SessionView, folds = DEFAULT_FOLDS, computers = [withAgents]) =>
    sessionListItems(sections(computers, NO_FILTER, "", view), folds).map(item => {
      switch (item.kind) {
        case "header":
          return `${item.section.title} ${item.section.count}${item.open ? "" : " closed"}`;
        case "agents":
          return item.rows.map(row => row.session.agent_name);
        case "session":
          return item.row.session.id;
        case "more":
          return item.key;
      }
    });

  it("Should name the agent on its row, with its state and its requests", () => {
    const { rows } = listedSessions([withAgents], FIXTURE_NOW, "en");
    const view = (id: string, agentName?: string, stale: string | null = null) =>
      rowView(
        { ...rows.find(row => row.session.id === id)!, staleLabel: stale },
        { child: false, branch: null, now: FIXTURE_NOW, locale: "en", agentName }
      );
    expect(view("ses_merge_gate")).toMatchObject({
      title: "Merge Gate",
      subtitle: null,
      attentionCount: 2,
      detail: { text: "2 need you", tone: "warning" },
      glyph: "attention",
    });
    expect(view("ses_canary_watch", "Lookout")).toMatchObject({
      title: "Lookout",
      subtitle: "Run the nightly canary command",
      attentionCount: 0,
      detail: { text: "Checking…", tone: "working" },
    });
    expect(view("ses_triage").detail).toEqual({ text: "Paused", tone: "quiet" });
    expect(view("ses_merge_gate", undefined, "Offline")).toMatchObject({
      title: "Merge Gate",
      attentionCount: 0,
      detail: { text: "Offline", tone: "quiet" },
    });
    expect(view("plain").title).not.toBe("Claude");
  });

  it("Should leave the agents in their rows, or show a strip or a drawer in their group", () => {
    expect(itemsOf(place("inline"))).toEqual([
      "platform 4",
      "ses_canary_watch",
      "plain",
      "ses_merge_gate",
      "ses_ledger_guard",
      "storefront 1",
      "ses_triage",
    ]);
    expect(itemsOf(place("strip"))).toEqual([
      "platform 1",
      ["release-watch", "merge-gate", "ledger"],
      // The session below this agent needs a row that opens it.
      "ses_ledger_guard",
      "plain",
      "storefront 0",
      ["triage"],
    ]);
    const unfolded = toggleFold(DEFAULT_FOLDS, "cmp_studio:ses_ledger_guard", false);
    expect(itemsOf(place("strip"), unfolded).slice(2, 5)).toEqual([
      "ses_ledger_guard",
      "run",
      "plain",
    ]);
    const closed = ["platform 1", "Always-on agents 3 closed", "plain"];
    expect(itemsOf(place("drawer"))).toEqual([
      ...closed,
      "storefront 0",
      "Always-on agents 1 closed",
    ]);
    const [{ key }] = sections([withAgents], NO_FILTER, "", place("drawer")) as [SessionSection];
    const open = toggleFold(DEFAULT_FOLDS, `${key}/always-on`, false);
    expect(itemsOf(place("drawer"), open).slice(0, 6)).toEqual([
      "platform 1",
      "Always-on agents 3",
      "ses_canary_watch",
      "ses_merge_gate",
      "ses_ledger_guard",
      "plain",
    ]);
  });

  it("Should show what waits for the user on an agent that the user paused", () => {
    const requests = (["permission", "clarify"] as const).map(kind =>
      fixtureStudioSessions
        .flatMap(row => row.pending_interactions)
        .filter(interaction => interaction.kind === kind)
        .slice(0, 1)
    );
    const paused = { state: "paused", pause_reason: "manual" } as const;
    const signalOf = (asks: SessionSummary["pending_interactions"]) => {
      const row = fixtureAgentSession(
        { id: "ses_paused", agent_name: "triage", pending_interactions: asks },
        paused
      );
      const { rows } = listedSessions([{ ...studio, sessions: [row] }], FIXTURE_NOW, "en");
      return { ...rows[0]!.signal, face: rows[0]!.agent?.avatarState };
    };
    expect(signalOf([])).toMatchObject({ needsYou: false, glyph: "idle", face: "paused" });
    for (const request of requests) {
      expect(request).toHaveLength(1);
      expect(signalOf(request)).toMatchObject({
        needsYou: true,
        glyph: "attention",
        face: "paused",
      });
    }
  });

  it("Should cut an agent at the edge of the strip when more of them follow", () => {
    expect(stripTileWidth(5, 400)).toBe(72);
    for (const width of [320, 375, 393, 430, 744]) {
      const tile = stripTileWidth(20, width);
      const shown = ((width - 10) % (tile + 4)) / tile;
      expect(tile).toBeGreaterThanOrEqual(72);
      expect(shown).toBeGreaterThan(0.3);
      expect(shown).toBeLessThan(0.7);
    }
  });

  it("Should put a pinned agent in the strip and let a folded group show its state", () => {
    const pinned = {
      ...withAgents,
      sessions: withAgents.sessions.map(row =>
        row.id === "ses_merge_gate" ? { ...row, pinned_at: minutesAgo(2) } : row
      ),
    };
    expect(itemsOf(place("inline"), DEFAULT_FOLDS, [pinned])[0]).toBe("Pinned 1");
    expect(itemsOf(place("strip"), DEFAULT_FOLDS, [pinned])[0]).toBe("platform 1");
    const [platform] = sections([pinned], NO_FILTER, "", place("strip"));
    expect(platform?.signal).toBe("attention");
  });

  it("Should keep the agents in rows for a search, a filter, a label group, and an old computer", () => {
    const strips = (input: Parameters<typeof sections>) =>
      sections(...input).filter(section => section.agents !== null).length;
    const view = place("strip");
    expect(strips([[withAgents], NO_FILTER, "", view])).toBe(2);
    expect(strips([[withAgents], NO_FILTER, "merge", view])).toBe(0);
    expect(strips([[withAgents], toggleFilter(NO_FILTER, "type", "always_on"), "", view])).toBe(0);
    const labels = { ...withAgents, labelCatalog: fixtureLabelCatalog };
    const byLabel = place("strip", { labelGroup: "single:priority" });
    expect(strips([[labels], NO_FILTER, "", byLabel])).toBe(0);
    const { computer } = withAgents.computer;
    const old = {
      ...withAgents,
      computer: { ...withAgents.computer, computer: { ...computer, version: "0.8.5" } },
    };
    expect(strips([[old], NO_FILTER, "", view])).toBe(0);
    expect(sections([old], NO_FILTER, "", view, true)).toEqual([]);
    // A chosen profile reads another list. It filters no row of it.
    const profile = toggleFilter(NO_FILTER, "profile", ALL_PROFILES);
    expect(strips([[withAgents], profile, "", view])).toBe(2);
  });

  it("Should list every agent alone on the shelf, in the groups of the view", () => {
    const pinned = withAgents.sessions.map(row =>
      row.id === "ses_triage" ? { ...row, pinned_at: minutesAgo(2) } : row
    );
    const shelf = (filter = NO_FILTER, search = "") =>
      sections([{ ...withAgents, sessions: pinned }], filter, search, place("drawer"), true).map(
        section => [`${section.title} ${section.count}`, ...threadsOf(section)]
      );
    expect(shelf()).toEqual([
      ["platform 3", "ses_canary_watch", "ses_merge_gate", "ses_ledger_guard"],
      ["storefront 1", "ses_triage"],
    ]);
    expect(shelf(toggleFilter(NO_FILTER, "agent", "triage"))).toEqual([
      ["storefront 1", "ses_triage"],
    ]);
    expect(shelf(NO_FILTER, "merge gate")).toEqual([["platform 1", "ses_merge_gate"]]);
  });

  it("Should keep the placement after a restart and ignore an unknown one", () => {
    const storage = createMemoryStore();
    new SessionViewStore(storage).change({ alwaysOn: "drawer" });
    expect(new SessionViewStore(storage).getSnapshot().alwaysOn).toBe("drawer");
    storage.set("sessions.view", JSON.stringify({ alwaysOn: "carousel" }));
    expect(new SessionViewStore(storage).getSnapshot().alwaysOn).toBe("inline");
  });
});

describe("session filter", () => {
  const found = (filter: SessionListFilter, search = "") =>
    outline(both, filter, search).flatMap(([, ...threads]) => threads);

  it("Should restore all facets and match modes after a restart", () => {
    const storage = createMemoryStore();
    const first = new SessionViewStore(storage);
    first.reconcileComputers({ status: "ready", snapshots: both.map(entry => entry.computer) });
    expect(filteredComputers(both, first.getFilter())).toEqual(both);

    let chosen = toggleFilter(NO_FILTER, "project", "storefront");
    chosen = toggleFilter(chosen, "project", "home-lab");
    chosen = toggleFilter(chosen, "type", "root");
    chosen = toggleFilter(chosen, "agent", "worker");
    chosen = matchFilter(chosen, "agent", "is_not");
    chosen = toggleFilter(chosen, "model", "cursor/*");
    chosen = toggleFilter(chosen, "label:single:priority", NO_LABEL);
    chosen = matchFilter(chosen, "label:multiple:area", "is_not");
    chosen = toggleFilter(chosen, "label:", "release");
    chosen = toggleAutomation(chosen);
    chosen = toggleFilter(chosen, "profile", "design");
    first.setFilter(chosen);
    first.selectComputer("cmp_home");

    const saved = new SessionViewStore(storage).getFilter();
    expect(saved).toEqual(toggleFilter(chosen, "computer", "cmp_home"));
    const unlabeled = toggleUnlabeled(saved);
    first.setFilter(unlabeled);
    expect(new SessionViewStore(storage).getFilter()).toEqual(unlabeled);
  });

  it("Should retain the selected computer and a model whose name ends in a slash", () => {
    const computers = only(
      session("custom", {
        runtime: {
          status: "ready",
          selection_revision: 0,
          effective: { provider: "codex", model: "custom/preview/" },
        },
      }),
      session("other")
    );
    const groups = filterGroups(computers, NO_FILTER, "en");
    const models = groups.find(group => group.facet === "model")!.options;
    const option = models.find(model => model.name === "custom/preview/")!;
    const storage = createMemoryStore();
    const list = new SessionViewStore(storage);
    list.selectComputer("cmp_studio");
    const chosen = toggleFilter(list.getFilter(), "model", option.value);
    list.setFilter(chosen);
    const restored = new SessionViewStore(storage).getFilter();
    expect(restored).toEqual(chosen);
    expect(outline(computers, restored)).toEqual([["Recent 1", "custom"]]);
  });

  it("Should replace only the computer on a card tap and keep a cleared list clear", () => {
    const storage = createMemoryStore();
    const list = sessionViewStoreFor(storage);
    const filter = matchFilter(toggleFilter(NO_FILTER, "project", "platform"), "project", "is_not");
    list.setFilter(toggleFilter(filter, "computer", "cmp_studio"));
    const changed = jest.fn();
    const leave = list.subscribe(changed);
    const cards = sessionViewStoreFor(storage);
    cards.selectComputer("cmp_home");
    cards.selectComputer("cmp_home");
    expect(changed).toHaveBeenCalledTimes(1);
    expect(found(list.getFilter(), "router")).toEqual(["ses_router"]);
    leave();

    const next = new SessionViewStore(storage);
    const saved = next.getFilter();
    expect(found(saved)).toEqual(["ses_backup", "ses_router"]);
    const chips = filterChips(filterGroups(both, saved, "en"), saved, "en");
    expect(chips.map(chip => chip.label)).toEqual(["Home iMac", "Project is not platform"]);
    next.setFilter(chips[0]!.without);
    expect(new SessionViewStore(storage).getFilter()).toEqual(filter);
    next.setFilter(NO_FILTER);
    expect(new SessionViewStore(storage).getFilter()).toEqual(NO_FILTER);
  });

  it("Should remove only a computer that a fresh account list no longer includes", () => {
    const storage = createMemoryStore();
    const list = new SessionViewStore(storage);
    const project = toggleFilter(NO_FILTER, "project", "storefront");
    const saved = toggleFilter(project, "computer", "cmp_home");
    list.setFilter(saved);
    list.reconcileComputers({ status: "loading" });
    list.reconcileComputers({ status: "error" });
    list.reconcileComputers({ status: "ready", snapshots: [studio.computer], stale: true });
    expect(filteredComputers([studio], list.getFilter())).toEqual([]);
    for (const locale of ["en", "pt-BR"] as const) {
      const chips = filterChips(filterGroups([studio], saved, locale), saved, locale);
      expect(chips[0]?.label).toBe(locale === "en" ? "Computer" : "Computador");
      expect(chips[0]?.without).toEqual(project);
    }
    for (const snapshot of [
      fixtureComputersByStatus.connecting,
      fixtureComputersByStatus.notAllowed,
      home.computer,
    ]) {
      const linked = { ...snapshot, computer: { ...snapshot.computer, id: "cmp_home" } };
      list.reconcileComputers({ status: "ready", snapshots: [studio.computer, linked] });
      expect(new SessionViewStore(storage).getFilter()).toEqual(saved);
    }
    expect(found(list.getFilter())).toEqual([]);
    list.reconcileComputers({ status: "ready", snapshots: [studio.computer] });
    expect(new SessionViewStore(storage).getFilter()).toEqual(project);
    expect(found(list.getFilter())).toEqual(["ses_checkout", "ses_images"]);
  });

  it("Should forget saved choices on sign-out even if revocation fails", async () => {
    const data = createFixtureDataSource({ signedIn: true, revokeFails: true, latencyMs: 0 });
    const list = sessionViewStoreFor(data.storage);
    list.selectComputer("cmp_home");
    list.setFolds(toggleFold(DEFAULT_FOLDS, "pinned", true));
    expect(list.getFilter().facets.computer?.values).toEqual(["cmp_home"]);
    expect(list.getFolds()).not.toEqual(DEFAULT_FOLDS);
    await data.auth.signOut();
    expect(list.getFilter()).toEqual(NO_FILTER);
    expect(list.getFolds()).toEqual(DEFAULT_FOLDS);
    const next = new SessionViewStore(data.storage);
    expect(next.getFilter()).toEqual(NO_FILTER);
    expect(next.getFolds()).toEqual(DEFAULT_FOLDS);
  });

  it.each([
    "not JSON",
    JSON.stringify({ computer: ["cmp_studio"] }),
    JSON.stringify({ ...NO_FILTER, facets: { project: null } }),
    JSON.stringify({ ...NO_FILTER, facets: { agent: { match: "is", values: [1] } } }),
    JSON.stringify({ ...NO_FILTER, facets: { type: { match: "is", values: ["obsolete"] } } }),
    JSON.stringify({ ...NO_FILTER, facets: { model: { match: "is", values: ["codex/"] } } }),
    JSON.stringify({ ...NO_FILTER, facets: { computer: { match: "is", values: ["a", "b"] } } }),
    JSON.stringify({ ...NO_FILTER, facets: { profile: { match: "is_not", values: ["a"] } } }),
  ])("Should ignore an unreadable or obsolete saved filter (%s)", text => {
    const storage = createMemoryStore();
    const list = new SessionViewStore(storage);
    list.selectComputer("cmp_home");
    expect(list.getFilter()).not.toEqual(NO_FILTER);
    storage.set("sessions.filter.v1", text);
    expect(list.getFilter()).toEqual(NO_FILTER);
  });

  it("Should find words in the title, the project, the pull request, and the computer", () => {
    expect(found(NO_FILTER, "kiosko")).toEqual(["ses_replay > ses_replay_kiosko"]);
    expect(found(NO_FILTER, "STOREFRONT checkout")).toEqual(["ses_checkout"]);
    expect(found(NO_FILTER, "#418")).toEqual(["ses_refund_migration"]);
    expect(found(NO_FILTER, "imac router")).toEqual(["ses_router"]);
    expect(found(NO_FILTER, "no such session")).toEqual([]);
  });

  it("Should join the facets with AND and the values of one facet with OR", () => {
    const storefront = toggleFilter(NO_FILTER, "project", "storefront");
    expect(found(storefront)).toEqual(["ses_checkout", "ses_images"]);
    expect(found(toggleFilter(storefront, "model", "cursor/*"))).toEqual(["ses_checkout"]);
    const homes = toggleFilter(storefront, "project", "home-lab");
    expect(found(homes)).toEqual(["ses_checkout", "ses_backup", "ses_images", "ses_router"]);
    expect(filterCount(homes)).toBe(1);
    expect(toggleFilter(homes, "project", "home-lab")).toEqual(storefront);
  });

  it("Should drop the sessions of a facet with is not", () => {
    const notPlatform = matchFilter(
      toggleFilter(NO_FILTER, "project", "platform"),
      "project",
      "is_not"
    );
    expect(found(notPlatform)).toEqual(["ses_checkout", "ses_backup", "ses_images", "ses_router"]);
    expect(found(toggleFilter(notPlatform, "agent", "frontend"))).toEqual([
      "ses_checkout",
      "ses_images",
    ]);
    const [chip] = filterChips(filterGroups(both, notPlatform, "en"), notPlatform, "en");
    expect(chip?.label).toBe("Project is not platform");
    // The last value leaves, and the facet filters nothing.
    expect(sessionMatcher(chip!.without, "", "en")).toBeNull();
  });

  it("Should find the kinds of a session and the sessions without a label", () => {
    const sub = child("sub", "root", {
      lineage: { spawn_role: "subagent" } as SessionSummary["lineage"],
    });
    const part = session("part", {
      lineage: { parent_session_id: "root" } as SessionSummary["lineage"],
    });
    const tagged = session("tagged", { session_labels: [fixtureLabels.urgent] });
    const computers = [{ ...labeled, sessions: [session("root"), part, sub, tagged] }];
    const ids = (filter: SessionListFilter) => {
      const { rows } = listedSessions(computers, FIXTURE_NOW, "en");
      const match = sessionMatcher(filter, "", "en")!;
      return rows
        .filter(match.finds)
        .map(row => row.session.id)
        .sort();
    };
    expect(ids(toggleFilter(NO_FILTER, "type", "root"))).toEqual(["root", "tagged"]);
    expect(ids(toggleFilter(NO_FILTER, "type", "child"))).toEqual(["part"]);
    expect(ids(toggleFilter(NO_FILTER, "type", "subagent"))).toEqual(["sub"]);
    // A continuation shows under its parent, and the computer counts it as a session of its own.
    const next = child("next", "root", {
      lineage: { kind: "continue", parent_session_id: "part" } as SessionSummary["lineage"],
    });
    const isRoot = toggleFilter(NO_FILTER, "type", "root");
    expect(outline(only(session("root"), next), isRoot)).toEqual([["Recent 2", "root > next"]]);

    const urgent = toggleFilter(NO_FILTER, "label:single:priority", "urgent");
    expect(ids(urgent)).toEqual(["tagged"]);
    const noPriority = toggleFilter(urgent, "label:single:priority", NO_LABEL);
    expect(ids(noPriority)).toEqual(["part", "root", "sub"]);
    // "No labels" takes the place of every label.
    expect(ids(toggleUnlabeled(urgent))).toEqual(["part", "root", "sub"]);
    expect(filterCount(toggleUnlabeled(urgent))).toBe(1);
  });

  it("Should keep one computer at a time (US-012.AC-3)", () => {
    const onStudio = toggleFilter(NO_FILTER, "computer", "cmp_studio");
    expect(found(toggleFilter(onStudio, "computer", "cmp_home"))).toEqual([
      "ses_backup",
      "ses_router",
    ]);
  });

  it("Should show the default profile until the user chooses another one or all", () => {
    const computers = [{ ...studio, profiles: ["default", "open-design", "atlas"] }, home];
    const names = (filter: SessionListFilter) =>
      filterGroups(computers, filter, "en").find(({ facet }) => facet === "profile")?.options;
    expect(names(NO_FILTER)?.map(({ name }) => name)).toEqual([
      "default",
      "atlas",
      "open-design",
      "All profiles",
    ]);
    const facetsOf = (groups: ReturnType<typeof filterGroups>) => groups.map(({ facet }) => facet);
    const one = [{ ...studio, profiles: ["default"] }];
    expect(facetsOf(filterGroups(one, NO_FILTER, "en"))).not.toContain("profile");
    // Older sessions can have a profile that the phone does not know yet.
    const more = filterGroups([{ ...one[0]!, moreProfiles: true }], NO_FILTER, "en");
    expect(more.find(({ facet }) => facet === "profile")?.options.map(({ name }) => name)).toEqual([
      "default",
      "All profiles",
    ]);

    expect(chosenProfile(NO_FILTER)).toBe("default");
    const design = toggleFilter(NO_FILTER, "profile", "open-design");
    expect(chosenProfile(design)).toBe("open-design");
    expect(filterCount(design)).toBe(1);
    const all = toggleFilter(design, "profile", ALL_PROFILES);
    expect(chosenProfile(all)).toBeNull();
    expect(toggleFilter(all, "profile", "default")).toEqual(NO_FILTER);
    const [chip] = filterChips(filterGroups(one, all, "en"), all, "en");
    expect(chip).toMatchObject({ label: "All profiles", without: NO_FILTER });
  });

  it("Should find archived sessions and sessions in Later by words, each in its section", () => {
    const computers = only(
      session("now", { name: "Refund now" }),
      session("old", { name: "Refund old", archived_at: minutesAgo(90) }),
      session("wait", {
        name: "Refund wait",
        later: { moved_at: minutesAgo(80) } as unknown as SessionSummary["later"],
      })
    );
    expect(outline(computers, NO_FILTER, "refund")).toEqual([
      ["Recent 1", "now"],
      ["Later 1", "wait"],
      ["Archived 1", "old"],
    ]);
  });

  it("Should offer only facets with a choice, and keep a chosen value without sessions", () => {
    const facets = (computers: ComputerSessions[], filter = NO_FILTER) =>
      filterGroups(computers, filter, "en").map(({ facet, options }) => [
        facet,
        ...options.map(option => option.name),
      ]);
    const types = ["type", "Started by you", "Child session", "Subagent", "Always-on"];
    expect(facets([home])).toEqual([
      types,
      ["agent", "claude", "codex"],
      ["model", "Claude Code", "Opus 5.6", "Codex", "gpt-6.3"],
    ]);
    expect(facets(only(session("a")), toggleFilter(NO_FILTER, "project", "gone"))).toEqual([
      types,
      ["project", "platform", "gone"],
    ]);
    // A label facet in use stays when its labels are archived, and when its group is gone.
    const urgent = toggleFilter(NO_FILTER, "label:single:priority", "urgent");
    const archived = fixtureLabelCatalog.labels.map(label => ({ ...label, archived: true }));
    const withoutLabels = {
      ...labeled,
      labelCatalog: { ...fixtureLabelCatalog, labels: archived },
    };
    const entry = { ...withoutLabels, sessions: [session("a")] };
    expect(facets([entry])).toEqual([types]);
    expect(facets([entry], urgent)).toEqual([
      ["label:single:priority", "No Priority", "urgent"],
      types,
    ]);
    const [gone] = filterChips(filterGroups(only(session("a")), urgent, "en"), urgent, "en");
    expect(gone?.label).toBe("urgent");
    expect(sessionMatcher(gone!.without, "", "en")).toBeNull();
    // The labels and the projects of the computer count, also without a loaded session.
    const projects = [
      { id: "ws_platform", name: "platform" },
      { id: "ws_docs", name: "docs" },
    ];
    expect(facets([{ ...labeled, sessions: [session("a")], projects }])).toEqual([
      ["label:single:priority", "Urgent", "High", "Normal", "No Priority"],
      ["label:multiple:area", "Payments", "Storefront", "No Area"],
      ["label:", "Release"],
      types,
      ["project", "docs", "platform"],
    ]);
  });

  it("Should keep the choice of a session without a project when the language changes", () => {
    const computers = only(
      session("a"),
      session("b", { workspace_id: ALL_PROJECTS_ID, workspace_name: null })
    );
    const names = (filter: SessionListFilter, locale: Locale) =>
      filterGroups(computers, filter, locale).find(({ facet }) => facet === "project")?.options;
    expect(names(NO_FILTER, "pt-BR")).toEqual([
      { value: ALL_PROJECTS_ID, name: "Todos os projetos" },
      { value: "platform", name: "platform" },
    ]);
    const chosen = toggleFilter(NO_FILTER, "project", ALL_PROJECTS_ID);
    expect(names(chosen, "en")).toContainEqual({ value: ALL_PROJECTS_ID, name: "All projects" });
    const { rows } = listedSessions(computers, FIXTURE_NOW, "en");
    const matches = sessionMatcher(chosen, "", "en")!;
    expect(rows.filter(matches.finds).map(row => row.session.id)).toEqual(["b"]);
  });

  it("Should ask only a live computer with more pages, by its own IDs", () => {
    const paged = [{ ...labeled, nextCursor: "page_2" }, home];
    const reads = (computers: ComputerSessions[], filter: SessionListFilter, search = "") =>
      searchReads(computers, filter, search, DEFAULT_VIEW);
    const platform = toggleFilter(NO_FILTER, "project", "platform");
    expect(reads(both, platform)).toEqual([]);
    expect(reads(paged, NO_FILTER, " ")).toEqual([]);
    expect(reads(paged, platform, " refund ")).toEqual([
      {
        computerId: "cmp_studio",
        profile: "default",
        order: { sort: "created" },
        query: { text: "refund", projects: { match: "is", values: ["ws_platform"] } },
      },
    ]);
    // The computer has no such project. "is" finds nothing there, and "is not" drops nothing.
    const homeLab = toggleFilter(NO_FILTER, "project", "home-lab");
    expect(reads(paged, homeLab)).toEqual([]);
    expect(reads(paged, matchFilter(homeLab, "project", "is_not"))).toEqual([
      { computerId: "cmp_studio", profile: "default", order: { sort: "created" }, query: {} },
    ]);
    const urgent = toggleFilter(NO_FILTER, "label:single:priority", "urgent");
    expect(reads(paged, matchFilter(urgent, "label:single:priority", "is_not"))).toMatchObject([
      { query: { excludedLabelIds: ["lbl_urgent"] } },
    ]);
    // The computer refuses labels in a read of every profile, so the phone filters the answers.
    const everywhere = toggleFilter(urgent, "profile", ALL_PROFILES);
    const byPriority = { ...DEFAULT_VIEW, labelSort: "single:priority" };
    expect(searchReads(paged, everywhere, "", byPriority)).toEqual([
      { computerId: "cmp_studio", profile: null, order: { sort: "created" }, query: {} },
    ]);
    expect(searchReads(paged, urgent, "", byPriority)).toMatchObject([
      { order: { labelGroupId: "grp_priority" }, query: { labelIds: ["lbl_urgent"] } },
    ]);
  });

  it("Should ask a fully loaded computer for the sessions that the list leaves out", () => {
    const queries = (filter: SessionListFilter, search = "") =>
      searchReads(both, filter, search, DEFAULT_VIEW).map(({ query }) => query);
    // Subagents and automation runs are not in the pages of the list.
    expect(queries(NO_FILTER, "refund")).toEqual([{ text: "refund" }]);
    expect(queries(toggleFilter(NO_FILTER, "type", "subagent"))).toEqual([
      { kinds: { match: "is", values: ["subagent"] } },
    ]);
    expect(queries(toggleAutomation(NO_FILTER))).toEqual([{ automation: true }]);
  });
});

describe("session row", () => {
  const viewOf = (id: string, locale: Locale = "en", computers = both) => {
    const { rows } = listedSessions(computers, FIXTURE_NOW, locale);
    const row = rows.find(item => item.session.id === id);
    return rowView(row!, { child: false, branch: null, now: FIXTURE_NOW, locale });
  };

  it("Should say what the session waits for, in words", () => {
    const view = viewOf("ses_refund_migration");
    expect(view).toMatchObject({ needsYou: true, glyph: "attention", time: "3m" });
    expect(view.accessibilityLabel).toMatch(
      /^Ship the Mexico partial-refund fix, platform · Studio MacBook Pro, Needs your approval, /
    );
    expect(view.accessibilityLabel).toContain("Pull request 418");
  });

  it("Should name a failed last turn as the cause", () => {
    const { rows } = listedSessions(both, FIXTURE_NOW, "en");
    const row = rows.find(item => item.session.id === "ses_refund_migration")!;
    const session = { ...row.session, badge: "needs-attention", attention: "turn_failed" } as const;
    const view = rowView(
      { ...row, session },
      { child: false, branch: null, now: FIXTURE_NOW, locale: "en" }
    );
    expect(view.accessibilityLabel).toContain("Turn failed");
  });

  it("Should say what a restart did to the session, in each language", () => {
    const closed = (badge: string, restart: NonNullable<SessionSummary["restart"]>) =>
      session("closed", { state: "stopped", badge, restart } as Partial<SessionSummary>);
    const interrupted = (reason: string) =>
      closed("needs-attention", { state: "interrupted", can_continue: false, reason });
    const old = only(interrupted("interruption_too_old"));
    expect(viewOf("closed", "en", old)).toMatchObject({
      needsYou: true,
      detail: { text: "Interrupted · More than 24 hours ago" },
    });
    expect(viewOf("closed", "pt-BR", old).detail.text).toBe("Interrompida · Há mais de 24 horas");
    // The phone cannot continue the turn, and a message from it closes the interruption.
    const failed = only(interrupted("continuation_failed"));
    expect(viewOf("closed", "en", failed).detail.text).toContain("on your computer");
    const unknown = only(interrupted("reason_of_a_newer_computer"));
    expect(viewOf("closed", "pt-BR", unknown).detail.text).toBe(
      "Interrompida · O agente não conseguiu continuar"
    );
    const idle = only(closed("idle", { state: "idle", can_continue: false }));
    expect(viewOf("closed", "en", idle)).toMatchObject({ glyph: "idle", needsYou: false });
    const continuing = only(closed("waiting", { state: "continuing", can_continue: false }));
    expect(viewOf("closed", "en", continuing).accessibilityLabel).toContain("Continuing");
  });

  it("Should draw the last known state of an offline computer without activity", () => {
    expect(viewOf("ses_backup")).toMatchObject({
      glyph: "idle",
      needsYou: false,
      detail: { text: "Offline · last seen 42 min ago", tone: "quiet" },
    });
  });

  it("Should name each cause of a stop in the grammar of the language", () => {
    const stuck = session("stuck", {
      badge: "needs-attention",
      supervision: {
        sources: [
          { kind: "tool_running", state: "attention" },
          { kind: "active_child", state: "stale" },
        ],
      } as SessionSummary["supervision"],
    });
    expect(viewOf("stuck", "en", only(stuck)).detail.text).toBe(
      "Needs attention · Running tool is blocked (+1)"
    );
    expect(viewOf("stuck", "pt-BR", only(stuck)).detail.text).toBe(
      "Requer atenção · Bloqueio em ferramenta em execução (+1)"
    );
    const quota = session("quota", {
      badge: "needs-attention",
      supervision: {
        sources: [{ kind: "provider_quota", state: "attention" }],
      } as SessionSummary["supervision"],
    });
    expect(viewOf("quota", "en", only(quota)).detail.text).toBe(
      "Needs attention · Quota wait is blocked"
    );
    expect(viewOf("quota", "pt-BR", only(quota)).detail.text).toBe(
      "Requer atenção · Bloqueio em espera por cota"
    );
  });

  it("Should say that a session waits for quota, and not for other sessions", () => {
    const waits = session("waits", { badge: "waiting", waiting_on: "provider_quota" });
    const view = viewOf("waits", "en", only(waits));
    expect(view).toMatchObject({ glyph: "delegated", needsYou: false });
    expect(view.accessibilityLabel).toContain("Waiting for quota");
    expect(viewOf("waits", "pt-BR", only(waits)).accessibilityLabel).toContain("Aguardando cota");
  });

  it("Should show two labels and count the others", () => {
    const view = viewOf("ses_images");
    expect(view.labels.map(label => label.name)).toEqual(["Storefront", "Urgent"]);
    expect(view.moreLabels).toBe(1);
  });
});
