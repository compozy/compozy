// Invariant: which sessions the list shows, in which section, thread, and words. Owning layer: the
// pure model of the list (threads, items, filter, and row).
import type { Locale } from "@compozy/i18n";

import {
  fixtureHomeSessions,
  fixtureSessionSummary,
  fixtureStudioSessions,
} from "@/data/fixture-sessions";
import { FIXTURE_NOW, fixtureComputersByStatus, minutesAgo } from "@/data/fixtures";
import { ALL_PROJECTS_ID } from "@/data/session-summary";
import type { SessionSummary } from "@/data/sessions";

import {
  NO_FILTER,
  filterCount,
  filterGroups,
  filteredComputers,
  searchReads,
  sessionMatcher,
  toggleFilter,
  type SessionListFilter,
} from "../session-list-filter";
import {
  CHILD_LIMIT,
  NO_FOLDS,
  sessionListItems,
  toggleMore,
  toggleThread,
  type SessionFolds,
} from "../session-list-items";
import type { ComputerSessions } from "../session-list-model";
import { rowView } from "../session-row-model";
import { listedSessions, sessionSections } from "../session-threads";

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

function sections(
  computers: readonly ComputerSessions[],
  filter: SessionListFilter = NO_FILTER,
  search = ""
) {
  return sessionSections(
    listedSessions(filteredComputers(computers, filter), FIXTURE_NOW, "en"),
    sessionMatcher(filter, search, "en"),
    "en"
  );
}

/** Each section with its count and its threads, as "root > children". */
function outline(...input: Parameters<typeof sections>) {
  return sections(...input).map(({ title, count, threads }) => [
    `${title} ${count}`,
    ...threads.map(({ root, children }) =>
      [root, ...children].map(({ session }) => session.id).join(" > ")
    ),
  ]);
}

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
    expect(outline(rows)).toEqual([["Recent 3", "a", "b", "lost"]]);
  });

  it("Should show a fork on its own and an archived parent only with its child", () => {
    const fork = session("fork", {
      lineage: { kind: "fork", parent_session_id: "root" } as SessionSummary["lineage"],
    });
    expect(outline(only(session("root"), fork))).toEqual([["Recent 2", "fork", "root"]]);

    const archived = session("archived", { archived_at: minutesAgo(5) });
    const entry = { ...studio, sessions: [child("kept", "archived")], ancestors: [archived] };
    expect(outline([entry])).toEqual([["Recent 2", "archived > kept"]]);
    expect(outline([{ ...entry, sessions: [] }])).toEqual([]);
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

  const rowsOf = (folds: SessionFolds, search = "") =>
    sessionListItems(sections(thread, NO_FILTER, search), folds).flatMap(item => {
      if (item.kind === "session") return [item.row.session.id];
      return item.kind === "more" ? [`more ${item.hidden}`] : [];
    });

  it("Should show the active children first and the others behind Show more", () => {
    const first = ["root", "late", "child_0", "child_1", "child_2", "child_3", "child_4"];
    expect(rowsOf(NO_FOLDS)).toEqual([...first, "more 3"]);
    const all = [...first, "child_5", "child_6", "child_7", "more 0"];
    expect(rowsOf(toggleMore(NO_FOLDS, root))).toEqual(all);
  });

  it("Should hide the children of a folded thread until a search finds one", () => {
    const folded = toggleThread(NO_FOLDS, root);
    expect(rowsOf(folded)).toEqual(["root"]);
    expect(rowsOf(toggleThread(folded, root))).toHaveLength(CHILD_LIMIT + 2);

    const [named, ...others] = children;
    const computers = only(session("root"), { ...named!, name: "Check the ledger" }, ...others);
    const items = sessionListItems(sections(computers, NO_FILTER, "ledger"), folded);
    expect(items.filter(item => item.kind === "session").map(item => item.row.session.id)).toEqual([
      "root",
      "child_0",
    ]);
  });

  it("Should show the strongest state of folded children on their parent", () => {
    const [working] = sections([studio]).filter(({ id }) => id === "working");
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

describe("session filter", () => {
  const found = (filter: SessionListFilter, search = "") =>
    outline(both, filter, search).flatMap(([, ...threads]) => threads);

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
    expect(found(toggleFilter(storefront, "provider", "cursor"))).toEqual(["ses_checkout"]);
    const homes = toggleFilter(storefront, "project", "home-lab");
    expect(found(homes)).toEqual(["ses_checkout", "ses_backup", "ses_images", "ses_router"]);
    expect(filterCount(homes)).toBe(1);
    expect(toggleFilter(homes, "project", "home-lab")).toEqual(storefront);
  });

  it("Should keep one computer at a time (US-012.AC-3)", () => {
    const onStudio = toggleFilter(NO_FILTER, "computer", "cmp_studio");
    expect(found(toggleFilter(onStudio, "computer", "cmp_home"))).toEqual([
      "ses_backup",
      "ses_router",
    ]);
  });

  it("Should offer only facets with a choice, and keep a chosen value without sessions", () => {
    const facets = (computers: ComputerSessions[], filter = NO_FILTER) =>
      filterGroups(computers, filter, "en").map(({ facet, options }) => [
        facet,
        ...options.map(option => option.name),
      ]);
    expect(facets([home])).toEqual([["provider", "Claude Code", "Codex"]]);
    expect(facets(only(session("a")), toggleFilter(NO_FILTER, "project", "gone"))).toEqual([
      ["project", "gone", "platform"],
    ]);
  });

  it("Should keep the choice of a session without a project when the language changes", () => {
    const computers = only(
      session("a"),
      session("b", { workspace_id: ALL_PROJECTS_ID, workspace_name: null })
    );
    const names = (filter: SessionListFilter, locale: Locale) =>
      filterGroups(computers, filter, locale).map(group => group.options);
    const [options] = names(NO_FILTER, "pt-BR");
    expect(options).toEqual([
      { value: "platform", name: "platform" },
      { value: ALL_PROJECTS_ID, name: "Todos os projetos" },
    ]);
    const chosen = toggleFilter(NO_FILTER, "project", ALL_PROJECTS_ID);
    expect(names(chosen, "en")[0]).toContainEqual({ value: ALL_PROJECTS_ID, name: "All projects" });
    const { rows } = listedSessions(computers, FIXTURE_NOW, "en");
    const matches = sessionMatcher(chosen, "", "en")!;
    expect(rows.filter(matches).map(row => row.session.id)).toEqual(["b"]);
  });

  it("Should ask only a live computer with more pages, by its own IDs", () => {
    const paged = [{ ...studio, nextCursor: "page_2" }, home];
    expect(searchReads(both, NO_FILTER, "refund")).toEqual([]);
    expect(searchReads(paged, NO_FILTER, " ")).toEqual([]);
    expect(searchReads(paged, toggleFilter(NO_FILTER, "project", "platform"), " refund ")).toEqual([
      {
        computerId: "cmp_studio",
        query: { text: "refund", workspaceIds: ["ws_platform"], labelIds: [], providers: [] },
      },
    ]);
    // The computer has no session of this project, so a read cannot name it.
    expect(searchReads(paged, toggleFilter(NO_FILTER, "project", "home-lab"), "")).toEqual([]);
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
  });

  it("Should show two labels and count the others", () => {
    const view = viewOf("ses_images");
    expect(view.labels.map(label => label.name)).toEqual(["Storefront", "Urgent"]);
    expect(view.moreLabels).toBe(1);
  });
});
