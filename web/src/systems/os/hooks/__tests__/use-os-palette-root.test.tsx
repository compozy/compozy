import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
// Suite: OS command palette root and surface
// Invariant: every row is a projection of the one client registry, entity rows
// preserve the selected tab's identity, session landing goes through the shared
// attention jump exactly once (BR-20), destination mode offers only navigable
// targets, and a pushed view owns the surface completely — its own results, its
// own filters, and a keyboard selection that survives the catalog moving.
// Owning layer: palette root/surface view-model and presentation boundary.
// This canonical suite also owns automatic surface selection and action-panel
// continuity and pending-decision dialogs that keep transport failures visible;
// its shared registry/ranking setup exercises those hooks together.
// Boundary OUT: the dispatch seam and client-op table (cmd-palette-dispatch),
// availability evaluation (cmd-palette-availability), overlay lifetime
// (use-desktop-overlays), stack and filter mechanics (palette-view-stack,
// palette-session-filters), and daemon command transport.
import { computersListOptions } from "@/systems/computers/lib/query-options";
import { LOCAL_COMPUTER } from "@/systems/computers/mocks/remote-computers-fixtures";
import { computerWorkspacesOptions } from "@/systems/workspace/lib/query-options";
import { sessionLinkDialogStore } from "@/systems/session/hooks/use-session-link-dialog";
import { sessionParentPickerStore } from "@/systems/session/hooks/use-session-parent-picker";
import { subscribeSessionSameSetup } from "@/systems/session/lib/session-same-setup-request";
import { subscribeSessionRewindPicker } from "@/systems/session/lib/session-rewind-request";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import {
  act,
  cleanup,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

import {
  clearChooseSessionTerminalQuote,
  holdChooseSessionTerminalQuote,
  peekChooseSessionTerminalQuote,
} from "@/systems/terminal/parts";
import {
  clearSessionTerminalQuote,
  peekSessionTerminalQuote,
  stageSessionTerminalQuote,
} from "@/systems/session/lib/session-terminal-quote";
import { sessionRowKey } from "@/systems/session/lib/session-row-ref";
import type { SessionSearchQueryFilter } from "@/systems/session/types";

import type { LayoutDesktop } from "../../lib/window-manager-types";
import type { OsAppId, OsDesktopRuntimeStore, OsWindow } from "../../lib/os-types";
import * as cmdPaletteAPI from "../../adapters/cmd-palette-api";
import { OsCommandPalette } from "../../components/os-command-palette";
import type { CmdPaletteRunOptions } from "../use-cmd-palette-dispatch";
import { useOsPaletteSurface } from "../use-os-palette-surface";
import { useOsPaletteRoot } from "../use-os-palette-root";
import { useOsPaletteSessionsField } from "../use-os-palette-sessions-field";
import {
  cmdPaletteExecutionStore,
  requestPaletteArgs,
  requestPaletteApproval,
  requestPaletteConfirmation,
  resetPaletteExecutionEntry,
} from "../../stores/cmd-palette-execution-store";
import { CmdPaletteRegistryProvider } from "../../contexts/cmd-palette-registry-context";
import type {
  CmdPaletteRankSignals,
  PaletteRegistry,
  ResolvedPaletteCommand,
} from "../../lib/cmd-palette-types";
import { paletteCommand } from "../../lib/__tests__/cmd-palette-dispatch-fixtures";
import { paletteNavigationTarget } from "../../lib/cmd-palette-navigation";
import type { PaletteViewFrame } from "../../lib/palette-view-stack";
import {
  paletteSessionFilter,
  paletteSessionFilterCounts,
} from "../../lib/palette-session-filters";
import { compareAttentionFirst } from "../../lib/attention-order";
import {
  isPaletteDomainSearchEnabled,
  projectVaultRows,
  type OsPaletteDomainSection,
} from "../use-os-palette-domain-search";

const TEST_WEIGHTS = JSON.parse(
  readFileSync(
    resolve(process.cwd(), "../internal/cmdpalette/testdata/ranking_weights_v1.json"),
    "utf8"
  )
) as CmdPaletteRankSignals["weights"];

const TEST_RANK_SIGNALS: CmdPaletteRankSignals = {
  profile_lens: { profile_lens_id: "00000000000000000000000000", profile_name: "default" },
  weights: TEST_WEIGHTS,
  usage: [],
  query_hits: [],
  pins: [],
  revision: "ps_test",
};

type PaletteSessionFixture = {
  id: string;
  name: string | null;
  agent_name: string;
  badge: string;
  workspace_id?: string;
  updated_at: string;
  attention_changed_at?: string;
  profile_id?: string;
  profile_name?: string;
  profile_color?: string;
  profile_icon?: string;
  profile_emoji?: string;
  profile_archived?: boolean;
  archived_at?: string;
  later?: { parked_at: string };
};

type LinkedScopeOf = (computer: { id: string }) => unknown;
const LINKED_COMPUTER_ID = "cmp_studio";

// The view path is the one piece of palette state a click has to move, so the
// mock is a real subscribable store rather than a value: pushing a view in a
// test re-renders the palette exactly as it does in the shell.
const paletteMocks = vi.hoisted(() => {
  const listeners = new Set<() => void>();
  let viewStack: readonly PaletteViewFrame[] = [];
  return {
    activeWorkspaceId: "workspace:alpha" as string | null,
    closeWindow: vi.fn(async () => true),
    setActiveWorkspaceId: vi.fn(),
    coordinator: {
      userActivateWindow: vi.fn(async () => true),
      userFocus: vi.fn(async () => true),
      userOpen: vi.fn(async () => "window:new-tab" as string | null),
    },
    desktop: null as OsDesktopRuntimeStore | null,
    commandAvailable: false,
    isWaiting: vi.fn<(sessionId: string) => boolean>(() => false),
    jumpToSession: vi.fn(),
    notifyUser: vi.fn<(feedback: { message: string; tone: string }) => void>(),
    fallbackAgentEnabled: false,
    fallbackPending: false,
    runFallback: vi.fn(async () => undefined),
    fallbackOnCreated: null as
      | ((session: { id: string; agent_name: string; workspace_id: string }) => void)
      | null,
    openForAgent: vi.fn(),
    pending: false,
    profileAggregate: false,
    /** The one item-open path (`openTarget`); its in-place semantics are owned by its own suite. */
    openItem: vi.fn(),
    /** Destination: a project (`activeWorkspaceId`), User, or All projects (`global`). */
    scope: "workspace" as "workspace" | "global" | "user",
    paletteIntent: null as { kind: "destination"; windowId: string | null } | null,
    paletteIntentCleared: vi.fn(),
    paletteIntentRequested: vi.fn(),
    sessions: [] as PaletteSessionFixture[],
    /** Sessions where a message has the words, with the sentence that has them. */
    messages: [] as Array<{
      session: PaletteSessionFixture;
      sequence: number;
      text: string;
      computer?: { id: string; name: string; offline: boolean };
    }>,
    /** The search did not read everything. */
    searchTruncated: false,
    /** The search does not take the text. */
    searchRefused: false,
    /** The search did not get an answer. */
    searchFailed: false,
    retrySearch: vi.fn(),
    /** The match that the preview is on, with one more after it. `null`: no preview. */
    previewSequence: null as number | null,
    nextMatch: vi.fn(),
    previousMatch: vi.fn(),
    searches: vi.fn<(options: { text: string; local: Record<string, unknown> | null }) => void>(),
    /** What a search, or the counts of the filter values, ask of a linked computer. */
    linkedSearches: vi.fn<(options: { text: string; linked: unknown }) => void>(),
    linkedCounts: vi.fn<(linked: unknown) => void>(),
    /** The sessions that stay with each value of a filter. `null`: nothing counts them. */
    suggestionCount: null as number | null,
    /** How the answer of a search read its filters. */
    searchFilters: [] as SessionSearchQueryFilter[],
    previewStepped: false,
    previewAuthor: vi.fn<(from: readonly string[]) => void>(),
    previewTarget: vi.fn<(target: unknown) => void>(),
    /** The best message of each session whose title matches. */
    titleMatch: null as null | Record<string, unknown>,
    sessionsLoading: false,
    sessionsWorkspaceId: vi.fn(),
    sessionsFilters: vi.fn(),
    sessionsEnabled: vi.fn(),
    nextCatalogPage: vi.fn(),
    previousCatalogPage: vi.fn(),
    windowSlots: new Map<string, { crumb?: string }>(),
    worktreeId: undefined as string | undefined,
    workspaceGroups: [] as Array<{
      workspaceId: string;
      workspaceName: string;
      sessions: PaletteSessionFixture[];
      total: number;
      loading: boolean;
      failed: boolean;
      retry: () => void;
    }>,
    rankSignals: null as CmdPaletteRankSignals | null,
    domainWorkspaceNames: vi.fn<(names: ReadonlyMap<string, string>) => void>(),
    domainSections: [] as OsPaletteDomainSection[],
    workspaces: [
      { id: "workspace:alpha", name: "Alpha" },
      { id: "workspace:beta", name: "Beta" },
    ],
    registeredWorkspaces: [
      { id: "workspace:home", name: "Home" },
      { id: "workspace:alpha", name: "Alpha" },
      { id: "workspace:beta", name: "Beta" },
    ] as Array<{ id: string; name: string; repository_key?: string }>,
    agentOptions: [] as Array<{ name: string; label: string }>,
    readViewStack: () => viewStack,
    subscribeViewStack: (listener: () => void) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    writeViewStack: (next: readonly PaletteViewFrame[]) => {
      viewStack = next;
      listeners.forEach(listener => listener());
    },
  };
});

vi.mock("@/systems/session", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session")>()),
  getSessionDisplayTitle: (session: { id: string; name: string | null }) =>
    session.name ?? session.id,
  useSessionCreateActions: () => ({ openForAgent: paletteMocks.openForAgent }),
  useSessionPromptFallback: (options: {
    onCreated: NonNullable<typeof paletteMocks.fallbackOnCreated>;
  }) => {
    paletteMocks.fallbackOnCreated = options.onCreated;
    return { pending: paletteMocks.fallbackPending, run: paletteMocks.runFallback };
  },
  useSessionCatalog: (
    scope: { kind: "all" } | { kind: "user" } | { kind: "project"; workspaceId: string } | null,
    filters: {
      badge?: string;
      attention?: boolean;
      archive?: string;
      later?: string;
    },
    enabled: boolean
  ) => {
    // Recorded as the selector the catalog sends: `null` = every project, `@user`
    // = User, `undefined` = unsettled (the real hook reads nothing).
    const workspaceId =
      scope === null
        ? undefined
        : scope.kind === "all"
          ? null
          : scope.kind === "user"
            ? "@user"
            : scope.workspaceId;
    paletteMocks.sessionsWorkspaceId(workspaceId);
    paletteMocks.sessionsFilters(filters);
    paletteMocks.sessionsEnabled(enabled);
    const scoped =
      workspaceId === null && paletteMocks.workspaceGroups.length > 0
        ? paletteMocks.workspaceGroups.flatMap(group => group.sessions)
        : paletteMocks.sessions;
    // The daemon leaves a shelf out unless the read names it.
    const population = scoped.filter(
      session =>
        (filters.archive !== undefined || !session.archived_at) &&
        (filters.later !== undefined || !session.later)
    );
    const counts = paletteSessionFilterCounts(population as never);
    const filterId = filters.attention
      ? "needs-you"
      : filters.badge === "running"
        ? "working"
        : filters.badge === "done"
          ? "finished"
          : filters.badge === "idle"
            ? "idle"
            : "all";
    const filter = paletteSessionFilter(filterId);
    const matching = population
      .filter(session => filter.matches(session as never, "en"))
      .sort(compareAttentionFirst as never);
    return {
      sessions: matching.slice(0, 100),
      facets: {
        all: counts.all,
        needs_you: counts["needs-you"],
        working: counts.working,
        finished: counts.finished,
        idle: counts.idle,
      },
      loading: paletteMocks.sessionsLoading,
      placeholder: false,
      loadingMore: false,
      failed: false,
      hasMore: matching.length > 100,
      paging: false,
      loadMore: paletteMocks.nextCatalogPage,
      retry: vi.fn(),
    };
  },
  useSessionSearch: ({
    text,
    badge,
    local,
    remote,
  }: {
    text: string;
    badge?: string;
    local: Record<string, unknown> | null;
    remote: LinkedScopeOf | null;
  }) => {
    paletteMocks.searches({ text, local, ...(badge ? { badge } : {}) });
    paletteMocks.linkedSearches({ text, linked: remote?.({ id: LINKED_COMPUTER_ID }) ?? null });
    // Filters are not words of a title or a message.
    const words = text.replace(/\b[a-z]+:\S+\s*/gi, "").toLowerCase();
    const scoped =
      local?.all_workspaces === true && paletteMocks.workspaceGroups.length > 0
        ? paletteMocks.workspaceGroups.flatMap(group => group.sessions)
        : paletteMocks.sessions;
    const refused = paletteMocks.searchRefused && text !== "";
    const failed = refused || (paletteMocks.searchFailed && text !== "");
    const searched = words !== "" && local !== null && !failed;
    return {
      sessions: scoped
        .filter(
          session =>
            searched && `${session.name} ${session.agent_name}`.toLowerCase().includes(words)
        )
        .map(session => ({
          session,
          title_segments: [],
          ...(paletteMocks.titleMatch ? { match: paletteMocks.titleMatch } : {}),
          match_count: paletteMocks.titleMatch ? 1 : 0,
          score: 1,
        })),
      messages: paletteMocks.messages
        .filter(message => searched && message.text.toLowerCase().includes(words))
        .map(({ session, sequence, text: sentence, computer }) => ({
          session,
          ...(computer ? { computer } : {}),
          match: {
            session_id: session.id,
            sequence,
            author: "operator",
            at: session.updated_at,
            segments: [{ text: sentence, hit: true }],
          },
          match_count: 1,
          score: 1,
        })),
      targets: [],
      query: { terms: [{ text }], filters: paletteMocks.searchFilters },
      index: refused ? { state: "unavailable", indexed_sessions: 0, total_sessions: 0 } : null,
      olderComputers: [],
      incompleteComputers: [],
      truncated: paletteMocks.searchTruncated,
      pending: false,
      stale: false,
      settled: !failed,
      failed,
      refused,
      retry: paletteMocks.retrySearch,
    };
  },
  useSessionSearchPreview: ({
    selected,
    targetOf,
    from,
  }: {
    selected: string;
    targetOf: (value: string) => unknown;
    from: readonly string[];
  }) => {
    paletteMocks.previewAuthor(from);
    paletteMocks.previewTarget(targetOf(selected));
    return paletteMocks.previewSequence === null
      ? null
      : {
          value: selected,
          status: "ready",
          messages: [],
          needles: [],
          sequence: paletteMocks.previewSequence,
          position: 1,
          matchCount: 2,
          first: true,
          stepped: paletteMocks.previewStepped,
          next: paletteMocks.nextMatch,
          previous: paletteMocks.previousMatch,
        };
  },
  useSessionSearchCounts: ({
    texts,
    remote,
  }: {
    texts: readonly string[];
    remote: LinkedScopeOf | null;
  }) => {
    paletteMocks.linkedCounts(remote?.({ id: LINKED_COMPUTER_ID }) ?? null);
    const count = paletteMocks.suggestionCount;
    const query = { terms: [], filters: [] };
    const found = { sessions: [], messages: [], targets: [], query, truncated: false, count };
    return new Map(count === null ? [] : texts.map(text => [text, found] as const));
  },
  useSessionListAgentOptions: () => paletteMocks.agentOptions,
  useSessions: (
    workspaceId: string | null,
    options?: { filters?: Record<string, unknown>; enabled?: boolean }
  ) => {
    paletteMocks.sessionsWorkspaceId(workspaceId);
    paletteMocks.sessionsEnabled(options?.enabled);
    paletteMocks.sessionsFilters(options?.filters ?? {});
    return { data: paletteMocks.sessions, isLoading: paletteMocks.sessionsLoading };
  },
  useSessionListPreferences: () => ({
    sort: "last_activity" as const,
    groupBy: "none" as const,
    loading: false,
  }),
}));

function mockDataScope() {
  if (paletteMocks.scope === "global") return { kind: "all" as const };
  if (paletteMocks.scope === "user") return { kind: "user" as const };
  // A stored project focus is unconfirmed while the catalog is pending.
  return paletteMocks.pending || paletteMocks.activeWorkspaceId === null
    ? null
    : { kind: "project" as const, workspaceId: paletteMocks.activeWorkspaceId };
}

vi.mock("@/systems/workspace", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/workspace")>()),
  useSelectedWorkspaceId: () => paletteMocks.activeWorkspaceId,
  useBreadthMode: () => (paletteMocks.scope === "global" ? "all" : "focused"),
  useWorktrees: () => ({ data: undefined }),
  useWorktreeListings: () => ({}),
  useWorktreeAggregate: () => ({ data: undefined }),
  useScopedWorktreeFilter: () => ({ worktreeId: paletteMocks.worktreeId, resolved: true }),
  useActiveWorktree: () => ({ selectedWorktreeId: null, activeWorktree: null, fallback: null }),
  useActiveWorkspace: () => ({
    activeWorkspaceId: paletteMocks.activeWorkspaceId,
    runtimeWorkspaceId: paletteMocks.activeWorkspaceId,
    setActiveWorkspaceId: paletteMocks.setActiveWorkspaceId,
    workspaces: paletteMocks.workspaces,
    registeredWorkspaces: paletteMocks.registeredWorkspaces,
    breadthMode: paletteMocks.scope === "global" ? "all" : "focused",
    dataScope: mockDataScope(),
    pending: paletteMocks.pending,
    hasHydrated: true,
    toggleAllProjects: vi.fn(),
  }),
}));

vi.mock("../../../profiles/hooks/use-profile-read-scope", () => ({
  useProfileReadScope: () => ({
    aggregate: paletteMocks.profileAggregate,
    destination: "default",
    destinationOwner: null,
    key: paletteMocks.profileAggregate ? "@all" : "default",
    lens: { scope: "workspace", workspaceId: "workspace:alpha" },
    ownerOf: (row: PaletteSessionFixture) => ({
      id: row.profile_id ?? "",
      name: row.profile_name ?? "",
      color: row.profile_color,
      icon: row.profile_icon ?? null,
      emoji: row.profile_emoji ?? null,
      archived: row.profile_archived === true,
    }),
    params: paletteMocks.profileAggregate ? { all_profiles: true } : { profile: "default" },
    scopeLabel: paletteMocks.profileAggregate ? null : "default",
    view: paletteMocks.profileAggregate
      ? { kind: "aggregate" }
      : { kind: "profile", profile: "default" },
  }),
  useAggregateDestination: () => (paletteMocks.profileAggregate ? "default" : null),
}));

vi.mock("../use-attention-jump", () => ({
  useAttentionJump: () => paletteMocks.jumpToSession,
}));

vi.mock("../use-open-target", () => ({
  useOpenTarget: () => paletteMocks.openItem,
}));

vi.mock("@/lib/user-feedback", () => ({
  notifyUser: (feedback: { message: string; tone: string }) => paletteMocks.notifyUser(feedback),
}));

vi.mock("../use-cmd-palette-rank-signals", () => ({
  useCmdPaletteRankSignals: () => ({
    data: paletteMocks.rankSignals,
    loading: false,
    failed: false,
  }),
}));

vi.mock("../use-cmd-palette-fallback-settings", () => ({
  useCmdPaletteFallbackSettings: () => paletteMocks.fallbackAgentEnabled,
}));

vi.mock("../use-os-palette-domain-search", async importOriginal => ({
  ...(await importOriginal<typeof import("../use-os-palette-domain-search")>()),
  useOsPaletteDomainSearch: (input: { workspaceNames: ReadonlyMap<string, string> }) => {
    paletteMocks.domainWorkspaceNames(input.workspaceNames);
    return paletteMocks.domainSections;
  },
}));

vi.mock("../../hooks/use-desktop", () => ({
  useDesktop: <T,>(selector: (state: OsDesktopRuntimeStore) => T) => {
    if (paletteMocks.desktop === null) throw new Error("Desktop fixture was not configured.");
    return selector(paletteMocks.desktop);
  },
}));

vi.mock("../../lib/window-manager-command-availability", () => ({
  windowManagerCommandsAvailable: () => paletteMocks.commandAvailable,
}));

vi.mock("../../hooks/use-os-shell", () => ({
  useOsShell: () => ({
    coordinator: paletteMocks.coordinator,
    manager: {
      closeWindow: paletteMocks.closeWindow,
      getState: desktopState,
      reopenWindow: vi.fn(),
    },
  }),
}));

vi.mock("../../hooks/use-window-manager-store", async () => {
  const { useSyncExternalStore } = await import("react");
  return {
    useWindowPaletteIntent: () => paletteMocks.paletteIntent,
    useWindowPaletteViewStack: () =>
      useSyncExternalStore(
        paletteMocks.subscribeViewStack,
        paletteMocks.readViewStack,
        paletteMocks.readViewStack
      ),
  };
});

vi.mock("../../lib/attention-model", () => ({
  isNeedsYouSession: (session: { id: string }) => paletteMocks.isWaiting(session.id),
}));

vi.mock("../../lib/window-slot-registry", () => ({
  pruneWindowSlotStores: vi.fn(),
  subscribeWindowSlotRegistry: () => () => undefined,
  windowSlotRegistryVersion: () => 0,
  windowSlotSnapshot: (windowId: string) => paletteMocks.windowSlots.get(windowId) ?? null,
}));

vi.mock("../../stores/window-manager-store", async () => {
  const { popPaletteViewFrame, pushPaletteViewFrame } =
    await import("../../lib/palette-view-stack");
  return {
    windowManagerStore: {
      trigger: {
        paletteIntentCleared: paletteMocks.paletteIntentCleared,
        paletteIntentRequested: paletteMocks.paletteIntentRequested,
        paletteViewPushed: ({ viewId, search }: PaletteViewFrame) =>
          paletteMocks.writeViewStack(
            pushPaletteViewFrame(paletteMocks.readViewStack(), viewId, search)
          ),
        paletteViewPopped: () =>
          paletteMocks.writeViewStack(popPaletteViewFrame(paletteMocks.readViewStack())),
        paletteViewStackSet: ({ stack }: { stack: readonly PaletteViewFrame[] }) =>
          paletteMocks.writeViewStack(stack),
      },
    },
  };
});

function windowFixture(overrides: Partial<OsWindow> = {}): OsWindow {
  return {
    app: "loops",
    desktopId: "desktop:alpha",
    id: "window:loops",
    inSplit: false,
    instanceKey: null,
    navStack: [],
    nodeId: null,
    pinned: false,
    route: { pathname: "/loops", search: {} },
    shown: true,
    tabActive: true,
    tabId: "tab:loops",
    ...overrides,
  };
}

const DESKTOPS: readonly LayoutDesktop[] = [
  {
    activeTabId: "tab:alpha",
    id: "desktop:alpha",
    name: "Alpha",
    order: 0,
    tabs: [
      {
        id: "tab:alpha",
        pinned: false,
        root: { id: "leaf:alpha", kind: "leaf", windowId: "window:loops" },
      },
    ],
  },
  {
    activeTabId: "tab:beta",
    id: "desktop:beta",
    name: "Beta",
    order: 1,
    tabs: [
      {
        id: "tab:beta",
        pinned: false,
        root: { id: "leaf:beta", kind: "leaf", windowId: "window:beta" },
      },
    ],
  },
];

function desktopState(): OsDesktopRuntimeStore {
  if (paletteMocks.desktop === null) throw new Error("Desktop fixture was not configured.");
  return paletteMocks.desktop;
}

function commandSnapshot(workspaceId: string): NonNullable<OsDesktopRuntimeStore["snapshot"]> {
  return { workspaceId } as NonNullable<OsDesktopRuntimeStore["snapshot"]>;
}

/** The empty New Tab window a destination pick replaces. */
function newTabWindowFixture(): OsWindow {
  return windowFixture({
    app: "new-tab",
    id: "window:new-tab",
    route: { pathname: "/new-tab", search: {} },
    tabId: "tab:new-tab",
  });
}

function desktopFixture(
  windows: Record<string, OsWindow>,
  focusedId: string | null
): OsDesktopRuntimeStore {
  return {
    activeDesktopId: "desktop:alpha",
    client: null,
    clientAttachmentToken: null,
    connectionStatus: "connected",
    desktopBounds: null,
    desktops: DESKTOPS,
    activeTabIds: {},
    focusedId,
    hydration: "live",
    loadError: null,
    presentation: "split",
    projections: {},
    reduceMotion: false,
    snapshot: null,
    viewportState: "ready",
    wallpaper: "ember",
    windowManagerConfig: null,
    windows,
  };
}

const PALETTE_REGISTRY: PaletteRegistry = (() => {
  const commands = [
    paletteCommand({
      id: "window.tab.new",
      title: "New tab",
      section: "Tabs",
      action: { kind: "client_op", op: "window.tab.new" },
      execution: { retry_safe: true, single_flight: false },
    }),
    paletteCommand({
      id: "app.open.loops",
      title: "Open Loops",
      section: "Apps",
      action: { kind: "navigate", app: "loops" },
      execution: { retry_safe: true, single_flight: false },
    }),
    paletteCommand({
      id: "app.open.terminal",
      title: "Open Terminal",
      section: "Apps",
      action: { kind: "navigate", app: "terminal" },
      execution: { retry_safe: true, single_flight: false },
    }),
    paletteCommand({
      id: "app.open.agents",
      title: "Open Agents",
      section: "Apps",
      action: { kind: "navigate", app: "agents" },
      execution: { retry_safe: true, single_flight: false },
    }),
    paletteCommand({
      id: "palette.view.sessions",
      title: "Sessions",
      section: "Views",
      action: { kind: "view", view: "sessions" },
      execution: { retry_safe: true, single_flight: false },
    }),
  ];
  return {
    commands,
    byId: new Map(commands.map(command => [command.id, command])),
    sources: [{ source: "core", status: "healthy" }],
    catalogRevision: "sha256:test",
    stale: false,
    daemonReachable: true,
  };
})();

/** The palette resolves the active profile, which is a server read. */
const paletteQueryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });

function PaletteHarness({ children }: { children: ReactNode }) {
  return (
    <QueryClientProvider client={paletteQueryClient}>
      <CmdPaletteRegistryProvider registry={PALETTE_REGISTRY}>
        {children}
      </CmdPaletteRegistryProvider>
    </QueryClientProvider>
  );
}

/**
 * The execution surfaces need commands the root fixture deliberately lacks: a
 * bound toggle chord, a settings destination for the meta deep-links, an
 * argument-bearing command, a destructive one, and an unhealthy one. They live
 * in their own registry so the root cases above keep their exact result set.
 */
function executionCommand(
  overrides: Partial<ResolvedPaletteCommand> & Pick<ResolvedPaletteCommand, "id" | "title">
): ResolvedPaletteCommand {
  return paletteCommand({
    section: "Notes",
    icon: "command",
    source: "core",
    action: { kind: "client_op", op: overrides.id },
    execution: { retry_safe: true, single_flight: false },
    ...overrides,
  });
}

const CAPTURE_COMMAND = executionCommand({
  id: "ext.notes.capture",
  title: "Capture note",
  alias: "cap",
  source: "ext.notes",
  action: { kind: "tool", tool: "ext__notes__capture" },
  execution: { retry_safe: false, single_flight: true },
  arguments: [
    { name: "title", type: "text", required: true, placeholder: "Note title" },
    { name: "tag", type: "dropdown", required: false, options: ["inbox", "idea"] },
  ],
});

const PURGE_COMMAND = executionCommand({
  id: "ext.notes.purge",
  title: "Purge archived notes",
  source: "ext.notes",
  destructive: true,
  action: { kind: "tool", tool: "ext__notes__purge" },
  execution: { retry_safe: false, single_flight: true },
  confirmation: {
    title: "Purge archived notes?",
    body: "Permanently deletes every archived note in this workspace.",
    confirm: "Purge",
  },
});

const UNHEALTHY_COMMAND = executionCommand({
  id: "ext.notes.recent",
  title: "Recent notes",
  source: "ext.notes",
  available: false,
  reason: "extension notes is unhealthy (crash loop)",
  action: { kind: "view", view: "ext.notes.recent" },
});

const EXECUTION_REGISTRY: PaletteRegistry = (() => {
  const commands = [
    executionCommand({
      id: "palette.open",
      title: "Command palette",
      section: "Shell",
      bindings: ["meta+KeyK"],
      chords: ["⌘K"],
      availability_exempt: true,
    }),
    executionCommand({
      id: "settings.layouts",
      title: "Settings → Layouts",
      section: "Settings",
      action: { kind: "navigate", app: "settings", args: { pathname: "/settings/layouts" } },
    }),
    executionCommand({
      id: "settings.shortcuts",
      title: "Settings → Shortcuts",
      section: "Settings",
      action: { kind: "navigate", app: "settings", args: { pathname: "/settings/shortcuts" } },
    }),
    CAPTURE_COMMAND,
    PURGE_COMMAND,
    UNHEALTHY_COMMAND,
  ];
  return {
    commands,
    byId: new Map(commands.map(command => [command.id, command])),
    sources: [
      { source: "core", status: "healthy" },
      {
        source: "ext.notes",
        status: "unhealthy",
        reason: "extension notes is unhealthy (crash loop)",
      },
    ],
    catalogRevision: "sha256:execution",
    stale: false,
    daemonReachable: true,
  };
})();

function ExecutionHarness({ children }: { children: ReactNode }) {
  return (
    <CmdPaletteRegistryProvider registry={EXECUTION_REGISTRY}>
      {children}
    </CmdPaletteRegistryProvider>
  );
}

const paletteDispatch = {
  // Stands in for the seam: a `view` action pushes the stack, exactly as
  // `dispatchPaletteCommand` routes it through the shell's `pushView` port, and
  // an argument-bearing or destructive command reports the step it needs rather
  // than running.
  run: vi.fn(async (command: ResolvedPaletteCommand, options?: CmdPaletteRunOptions) => {
    // Availability, then declared steps, then routing — the same order as
    // dispatchPaletteCommand, so a view that needs args never pushes first.
    if (!command.available) {
      return { status: "refused", reason: command.reason } as const;
    }
    if (command.arguments.length > 0 && options?.args === undefined) {
      requestPaletteArgs(command);
      return { status: "needs_args" } as const;
    }
    if (command.confirmation != null && options?.confirmed !== true) {
      requestPaletteConfirmation(command, options?.args ?? {});
      return { status: "needs_confirmation" } as const;
    }
    const view = command.action.kind === "view" ? command.action.view : undefined;
    if (view) paletteMocks.writeViewStack([{ viewId: view as "sessions" }]);
    if (command.action.kind === "navigate" && options?.navigate !== undefined) {
      const route = paletteNavigationTarget(command.action.args ?? {});
      options.navigate(
        command.action.app as OsAppId,
        route.pathname === null ? null : { pathname: route.pathname, search: route.search }
      );
    }
    return { status: "ran" } as const;
  }),
  runById: vi.fn(async (_commandId: string) => ({ status: "ran" }) as const),
  executeClientOp: vi.fn(async (_op: string, _payload: unknown) => undefined),
  setPinned: vi.fn(async (_command: ResolvedPaletteCommand, _pinned: boolean) => undefined),
};

function renderPalette(onOpenChange = vi.fn()) {
  return render(
    <PaletteHarness>
      <OsCommandPalette open dispatch={paletteDispatch} onOpenChange={onOpenChange} />
    </PaletteHarness>
  );
}

const REGISTERED_WORKSPACES = paletteMocks.registeredWorkspaces;

function resetPaletteHarness() {
  paletteQueryClient.clear();
  resetPaletteExecutionEntry();
  paletteDispatch.run.mockClear();
  paletteDispatch.runById.mockClear();
  paletteDispatch.setPinned.mockClear();
  paletteMocks.activeWorkspaceId = "workspace:alpha";
  paletteMocks.closeWindow.mockClear();
  paletteMocks.setActiveWorkspaceId.mockClear();
  paletteMocks.coordinator.userActivateWindow.mockClear();
  paletteMocks.coordinator.userFocus.mockClear();
  paletteMocks.coordinator.userOpen.mockClear();
  paletteMocks.coordinator.userOpen.mockResolvedValue("window:new-tab");
  paletteMocks.isWaiting.mockReset();
  paletteMocks.isWaiting.mockReturnValue(false);
  paletteMocks.paletteIntent = null;
  paletteMocks.paletteIntentCleared.mockClear();
  paletteMocks.paletteIntentRequested.mockClear();
  paletteMocks.pending = false;
  paletteMocks.profileAggregate = false;
  paletteMocks.scope = "workspace";
  paletteMocks.rankSignals = null;
  paletteMocks.fallbackAgentEnabled = false;
  paletteMocks.fallbackPending = false;
  paletteMocks.runFallback.mockClear();
  paletteMocks.domainWorkspaceNames.mockClear();
  paletteMocks.domainSections = [];
  paletteMocks.registeredWorkspaces = REGISTERED_WORKSPACES;
  paletteMocks.agentOptions = [];
  paletteMocks.sessions = [];
  paletteMocks.messages = [];
  paletteMocks.searchTruncated = false;
  paletteMocks.searchRefused = false;
  paletteMocks.searchFailed = false;
  paletteMocks.retrySearch.mockClear();
  paletteMocks.previewSequence = null;
  paletteMocks.nextMatch.mockClear();
  paletteMocks.previousMatch.mockClear();
  paletteMocks.searches.mockClear();
  paletteMocks.linkedSearches.mockClear();
  paletteMocks.linkedCounts.mockClear();
  paletteMocks.suggestionCount = null;
  paletteMocks.searchFilters = [];
  paletteMocks.previewStepped = false;
  paletteMocks.previewAuthor.mockClear();
  paletteMocks.previewTarget.mockClear();
  paletteMocks.titleMatch = null;
  paletteMocks.sessionsLoading = false;
  paletteMocks.sessionsWorkspaceId.mockClear();
  paletteMocks.sessionsFilters.mockClear();
  paletteMocks.jumpToSession.mockClear();
  paletteMocks.openItem.mockClear();
  paletteMocks.notifyUser.mockClear();
  paletteMocks.workspaceGroups = [];
  paletteMocks.worktreeId = undefined;
  paletteMocks.writeViewStack([]);
  paletteMocks.windowSlots.clear();
  paletteMocks.desktop = desktopFixture({ "window:loops": windowFixture() }, "window:loops");
  paletteMocks.commandAvailable = false;
  clearChooseSessionTerminalQuote();
}

function renderRoot(open = true, onOpenChange = vi.fn()) {
  return renderHook(
    (props: { open: boolean }) =>
      useOsPaletteRoot({
        open: props.open,
        onOpenChange,
        dispatch: (command, query, navigate) =>
          paletteDispatch.run(command, {
            query,
            ...(navigate === undefined ? {} : { navigate }),
          }),
        setPinned: (command, pinned) => void paletteDispatch.setPinned(command, pinned),
      }),
    { initialProps: { open }, wrapper: PaletteHarness }
  );
}

describe("useOsPaletteRoot", () => {
  beforeEach(() => {
    resetPaletteHarness();
  });

  afterEach(() => {
    if (vi.isFakeTimers()) {
      cleanup();
      paletteQueryClient.clear();
      vi.useRealTimers();
    }
    vi.clearAllMocks();
  });

  it("Should render every row from the registry projection and dispatch through the seam", async () => {
    const user = userEvent.setup();
    renderPalette();

    expect(screen.getByTestId("os-palette-command-app.open.loops")).toBeInTheDocument();
    await user.click(screen.getByTestId("os-palette-command-app.open.loops"));

    expect(paletteDispatch.run).toHaveBeenCalledOnce();
    expect(paletteDispatch.run.mock.lastCall?.[0]).toMatchObject({ id: "app.open.loops" });
  });

  it("Should keep the full search scope accessible when the compact palette shortens its prompt", () => {
    vi.stubGlobal("matchMedia", (query: string) => ({
      matches: query.includes("max-width"),
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }));
    onTestFinished(() => {
      vi.unstubAllGlobals();
    });
    renderPalette();

    expect(screen.getByPlaceholderText("Search…")).toHaveRole("combobox");
    expect(screen.getByRole("dialog")).toHaveAccessibleDescription(
      "Search apps, sessions, messages, and actions"
    );
  });

  it("Should never widen session lookup to every project while resolution is pending [RA0289]", () => {
    paletteMocks.pending = true;
    renderRoot();

    expect(paletteMocks.sessionsWorkspaceId).toHaveBeenCalledWith(undefined);
    expect(paletteMocks.sessionsWorkspaceId).not.toHaveBeenCalledWith(null);
  });

  it("Should look up only User sessions while User is focused", () => {
    paletteMocks.scope = "user";
    renderRoot();

    expect(paletteMocks.sessionsWorkspaceId).toHaveBeenCalledWith("@user");
    expect(paletteMocks.sessionsWorkspaceId).not.toHaveBeenCalledWith(null);
  });

  it("Should omit workspace-name indexes outside All projects [RA0303]", () => {
    renderRoot();
    expect(paletteMocks.domainWorkspaceNames).toHaveBeenLastCalledWith(new Map());

    paletteMocks.scope = "global";
    renderRoot();
    expect(paletteMocks.domainWorkspaceNames).toHaveBeenLastCalledWith(
      new Map([
        ["workspace:home", "Home"],
        ["workspace:alpha", "Alpha"],
        ["workspace:beta", "Beta"],
      ])
    );
  });

  it("Should include the home workspace in All projects session search", async () => {
    vi.useFakeTimers();
    paletteMocks.scope = "global";
    paletteMocks.rankSignals = TEST_RANK_SIGNALS;
    paletteMocks.workspaceGroups = [
      workspaceGroup("workspace:home", "Home", [
        paletteSession({
          id: "s-home",
          name: "Home target",
          workspace_id: "workspace:home",
        }),
      ]),
    ];
    const { result } = renderRoot();

    act(() => result.current.setQuery("Home target"));

    await act(async () => vi.advanceTimersByTimeAsync(180));
    expect(result.current.entities.sessions).toHaveLength(1);
    expect(result.current.entities.sessions[0]?.sessionId).toBe("s-home");
    expect(paletteMocks.sessionsWorkspaceId).toHaveBeenLastCalledWith(null);
  });

  it.each([
    { scope: "global" as const, local: { all_workspaces: true } },
    { scope: "user" as const, local: { workspace_id: "@user" } },
  ])(
    "Should search the sessions of this computer from two characters without rank signals in $scope scope",
    async ({ scope, local }) => {
      vi.useFakeTimers();
      paletteMocks.scope = scope;
      paletteMocks.activeWorkspaceId = null;
      paletteMocks.sessions = [paletteSession({ id: "s-gateway", name: "Gateway timeout" })];
      renderPalette();
      const field = screen.getByPlaceholderText("Search apps, sessions, messages, and actions…");

      fireEvent.change(field, { target: { value: "g" } });
      await act(async () => vi.advanceTimersByTimeAsync(180));
      expect(paletteMocks.searches).not.toHaveBeenCalledWith(
        expect.objectContaining({ text: "g" })
      );
      expect(screen.queryByTestId("os-palette-session-s-gateway")).not.toBeInTheDocument();

      fireEvent.change(field, { target: { value: "ga" } });
      await act(async () => vi.advanceTimersByTimeAsync(180));
      expect(paletteMocks.searches).toHaveBeenLastCalledWith({
        text: "ga",
        local: expect.objectContaining(local),
      });
      expect(screen.getByTestId("os-palette-session-s-gateway")).toHaveTextContent(
        "Gateway timeout"
      );
      expect(
        screen.getByRole("option", { name: /Show all results in Sessions/ })
      ).toBeInTheDocument();
      expect(screen.queryByText("Search all projects")).not.toBeInTheDocument();
    }
  );

  it("Should search past the worktree and the shelves, then widen the same text to every project", async () => {
    const user = userEvent.setup();
    const onOpenChange = vi.fn();
    paletteMocks.rankSignals = TEST_RANK_SIGNALS;
    paletteMocks.worktreeId = "worktree:feature";
    paletteMocks.sessions = [
      paletteSession({
        id: "s-archived",
        name: "Gateway timeout in staging",
        archived_at: "2026-08-19T12:00:00Z",
      }),
      paletteSession({
        id: "s-later",
        name: "Gateway timeout budget",
        later: { parked_at: "2026-08-19T12:00:00Z" },
      }),
    ];
    paletteMocks.workspaceGroups = [
      workspaceGroup("workspace:beta", "Beta", [
        paletteSession({
          id: "s-beta",
          name: "Gateway timeout retries",
          workspace_id: "workspace:beta",
        }),
      ]),
    ];
    renderPalette(onOpenChange);
    expect(paletteMocks.sessionsFilters).toHaveBeenLastCalledWith(
      expect.objectContaining({ worktree: "worktree:feature" })
    );
    expect(screen.queryByText("Search all projects")).not.toBeInTheDocument();

    const field = screen.getByPlaceholderText("Search apps, sessions, messages, and actions…");
    await user.type(field, "gateway timeout");

    expect(await screen.findByTestId("os-palette-session-s-archived")).toHaveTextContent(
      "Archived"
    );
    expect(screen.getByTestId("os-palette-session-s-later")).toHaveTextContent("Later");
    expect(paletteMocks.sessionsWorkspaceId).toHaveBeenLastCalledWith("workspace:alpha");
    expect(paletteMocks.searches).toHaveBeenLastCalledWith({
      text: "gateway timeout",
      local: expect.not.objectContaining({ worktree: expect.anything() }),
    });

    const widen = screen.getAllByRole("option").at(-1);
    if (widen === undefined) throw new Error("Expected the palette to offer rows.");
    expect(widen).toHaveTextContent("Search all projects");
    await user.click(widen);

    expect(await screen.findByTestId("os-palette-session-s-beta")).toHaveTextContent("Beta");
    expect(paletteMocks.searches).toHaveBeenLastCalledWith({
      text: "gateway timeout",
      local: expect.objectContaining({ all_workspaces: true }),
    });
    expect(screen.queryByText("Search all projects")).not.toBeInTheDocument();
    expect(field).toHaveValue("gateway timeout");
    expect(field).toHaveFocus();
    expect(onOpenChange).not.toHaveBeenCalled();
  });

  it("Should show the best titles and sentences, and continue the same search in the Sessions view", async () => {
    const user = userEvent.setup();
    paletteMocks.rankSignals = TEST_RANK_SIGNALS;
    paletteMocks.sessions = ["1", "2", "3", "4"].map(id =>
      paletteSession({ id: `title-${id}`, name: `Webhook retries ${id}` })
    );
    paletteMocks.messages = ["1", "2", "3", "4"].map(id => ({
      session: paletteSession({ id: `said-${id}`, name: `Billing ${id}` }),
      sequence: Number(id),
      text: "The webhook retries three times.",
    }));
    renderPalette();

    await user.type(
      screen.getByPlaceholderText("Search apps, sessions, messages, and actions…"),
      "webhook"
    );
    expect(await screen.findAllByTestId(/^os-palette-session-title-/)).toHaveLength(3);
    expect(screen.getAllByTestId(/^os-palette-message-said-/)).toHaveLength(3);
    const showAll = screen.getByRole("option", { name: /Show all results in Sessions/ });
    expect(showAll).toHaveTextContent("8 sessions");

    await user.click(showAll);
    expect(screen.getByPlaceholderText("Search titles and messages…")).toHaveValue("webhook");
    expect(await screen.findAllByTestId(/^os-palette-session-view-title-/)).toHaveLength(4);
    expect(screen.getAllByTestId(/^os-palette-message-view-said-/)).toHaveLength(4);

    await user.click(screen.getByTestId("os-palette-message-view-said-4"));
    expect(paletteMocks.jumpToSession).toHaveBeenCalledWith({
      sessionId: "said-4",
      agentName: "claude",
      workspaceId: "workspace:alpha",
      find: { text: "webhook", sequence: 4 },
    });
  });

  it("Should say that a cut search without results did not read everything", async () => {
    const user = userEvent.setup();
    const limit = "The search didn't read everything. Try a longer word or add a filter.";
    paletteMocks.rankSignals = TEST_RANK_SIGNALS;
    paletteMocks.searchTruncated = true;
    renderPalette();

    await user.type(
      screen.getByPlaceholderText("Search apps, sessions, messages, and actions…"),
      "zq"
    );
    await waitFor(() =>
      expect(screen.getByTestId("os-palette-result-count")).toHaveTextContent(limit)
    );
    expect(screen.getAllByText(limit)).toHaveLength(2);
  });

  it("Should name a refused text and keep the commands, never an index that is not available", async () => {
    const user = userEvent.setup();
    const refusal = "Search can't use this text. Try a shorter one.";
    const failures = /Message search isn't available|Couldn’t load sessions/;
    paletteMocks.rankSignals = TEST_RANK_SIGNALS;
    paletteMocks.searchRefused = true;
    renderPalette();

    await user.type(
      screen.getByPlaceholderText("Search apps, sessions, messages, and actions…"),
      "sessions"
    );
    expect(await screen.findByText(refusal)).toBeVisible();
    expect(screen.queryByText(failures)).not.toBeInTheDocument();

    await user.type(await pushSessionsView(user), "webhook");
    expect(await screen.findByRole("heading", { name: refusal })).toBeVisible();
    expect(screen.getAllByText(refusal)).toHaveLength(1);
    expect(screen.queryByText(failures)).not.toBeInTheDocument();
  });

  it("Should give the same session id on two computers one row each and open the chosen one", async () => {
    const user = userEvent.setup();
    const session = paletteSession({ id: "twin", name: "Billing" });
    paletteMocks.messages = [
      { session, sequence: 3, text: "The webhook stops here." },
      {
        session,
        sequence: 8,
        text: "The webhook stops there.",
        computer: { id: "cmp_studio", name: "studio", offline: false },
      },
    ];
    renderPalette();
    await user.type(await pushSessionsView(user), "webhook");

    const rows = await screen.findAllByTestId("os-palette-message-view-twin");
    expect(rows.map(row => row.textContent)).toEqual([
      expect.stringContaining("stops here"),
      expect.stringContaining("stops there"),
    ]);
    await waitFor(() => expect(rows[0]).toHaveAttribute("aria-selected", "true"));
    await user.keyboard("{ArrowDown}");
    expect(rows.map(row => row.getAttribute("aria-selected"))).toEqual(["false", "true"]);
    await user.keyboard("{Enter}");
    expect(paletteMocks.jumpToSession).toHaveBeenCalledWith(
      expect.objectContaining({
        sessionId: "twin",
        computerId: "cmp_studio",
        find: { text: "webhook", sequence: 8 },
      })
    );
  });

  it("Should offer the sessions that used the file named in the root", async () => {
    const user = userEvent.setup();
    paletteMocks.rankSignals = TEST_RANK_SIGNALS;
    renderPalette();

    await user.type(
      screen.getByPlaceholderText("Search apps, sessions, messages, and actions…"),
      "tokens.css"
    );
    await user.click(await screen.findByTestId("os-palette-sessions-that-used"));

    expect(screen.getByPlaceholderText("Search titles and messages…")).toHaveValue("");
    expect(screen.getByTestId("session-search-filter-clear")).toBeInTheDocument();
    await waitFor(() =>
      expect(paletteMocks.searches).toHaveBeenCalledWith(
        expect.objectContaining({ text: "file:tokens.css" })
      )
    );
  });

  it("Should keep the mark of an archived result until a cleared field drops the row", async () => {
    vi.useFakeTimers();
    paletteMocks.rankSignals = TEST_RANK_SIGNALS;
    paletteMocks.sessions = [
      paletteSession({
        id: "s-archived",
        name: "Gateway timeout in staging",
        archived_at: "2026-08-19T12:00:00Z",
      }),
    ];
    renderPalette();
    const field = screen.getByPlaceholderText("Search apps, sessions, messages, and actions…");

    fireEvent.change(field, { target: { value: "gateway timeout" } });
    await act(async () => vi.advanceTimersByTimeAsync(180));
    expect(screen.getByTestId("os-palette-session-s-archived")).toHaveTextContent("Archived");

    fireEvent.change(field, { target: { value: "" } });
    expect(screen.getByTestId("os-palette-session-s-archived")).toHaveTextContent("Archived");
    expect(screen.queryByText("Search all projects")).not.toBeInTheDocument();

    await act(async () => vi.advanceTimersByTimeAsync(180));
    expect(screen.queryByTestId("os-palette-session-s-archived")).not.toBeInTheDocument();
  });

  it("Should name the text that no session matches and still offer every project", async () => {
    const user = userEvent.setup();
    paletteMocks.rankSignals = TEST_RANK_SIGNALS;
    renderPalette();

    await user.type(
      screen.getByPlaceholderText("Search apps, sessions, messages, and actions…"),
      "gibberish-with-no-match"
    );

    expect(await screen.findByText("No sessions match “gibberish-with-no-match”")).toBeVisible();
    expect(screen.getByRole("option")).toHaveTextContent("Search all projects");
  });

  it("Should name a failed group next to the empty state, never as an option", async () => {
    const user = userEvent.setup();
    paletteMocks.rankSignals = TEST_RANK_SIGNALS;
    paletteMocks.domainSections = [
      { title: "Loops", rows: [], total: 0, loading: false, error: "Couldn’t load loops." },
    ];
    renderPalette();

    await user.type(
      screen.getByPlaceholderText("Search apps, sessions, messages, and actions…"),
      "gibberish-with-no-match"
    );

    expect(await screen.findByText("No sessions match “gibberish-with-no-match”")).toBeVisible();
    expect(screen.getByTestId("os-palette-domain-error-loops")).toHaveRole("status");
    expect(screen.getByRole("option")).toHaveTextContent("Search all projects");
  });

  it("Should offer an agent only when no group still searches", async () => {
    const user = userEvent.setup();
    const loops = { title: "Loops", rows: [], total: 0, error: null };
    paletteMocks.rankSignals = TEST_RANK_SIGNALS;
    paletteMocks.fallbackAgentEnabled = true;
    paletteMocks.domainSections = [{ ...loops, loading: true }];
    const rendered = renderPalette();

    await user.type(
      screen.getByPlaceholderText("Search apps, sessions, messages, and actions…"),
      "gibberish-with-no-match"
    );
    // The sessions answered, so only the group that still searches holds the offer back.
    expect(await screen.findByText("Search all projects")).toBeVisible();
    expect(screen.queryByTestId("os-palette-agent-fallback")).not.toBeInTheDocument();

    paletteMocks.domainSections = [{ ...loops, loading: false }];
    rendered.rerender(
      <PaletteHarness>
        <OsCommandPalette open dispatch={paletteDispatch} onOpenChange={vi.fn()} />
      </PaletteHarness>
    );
    expect(screen.getByTestId("os-palette-agent-fallback")).toBeInTheDocument();
  });

  it("Should identify root session results by owner under the aggregate profile lens", async () => {
    const user = userEvent.setup();
    paletteMocks.profileAggregate = true;
    paletteMocks.rankSignals = TEST_RANK_SIGNALS;
    paletteMocks.sessions = [
      paletteSession({
        id: "s-marketing",
        name: "Campaign plan",
        profile_id: "01J9MARKETING00000000000000",
        profile_name: "marketing",
        profile_color: "#c26ad6",
        profile_icon: "megaphone",
      }),
    ];

    renderPalette();
    await user.type(
      screen.getByPlaceholderText("Search apps, sessions, messages, and actions…"),
      "Campaign plan"
    );

    const row = await screen.findByTestId("os-palette-session-s-marketing");
    const ownerTag = within(row).getByTestId("profile-owner-tag");
    expect(ownerTag).toHaveAttribute("aria-label", "marketing");
    expect(ownerTag).toHaveAttribute("title", "marketing");
  });

  it("Should remove the agent fallback row when its effective setting is disabled [UT-151]", async () => {
    const user = userEvent.setup();
    paletteMocks.fallbackAgentEnabled = true;
    const rendered = renderPalette();

    await user.type(
      screen.getByPlaceholderText("Search apps, sessions, messages, and actions…"),
      "gibberish-with-no-match"
    );
    expect(await screen.findByTestId("os-palette-agent-fallback")).toHaveTextContent(
      "Ask agent: 'gibberish-with-no-match'"
    );

    paletteMocks.fallbackAgentEnabled = false;
    rendered.rerender(
      <PaletteHarness>
        <OsCommandPalette open dispatch={paletteDispatch} onOpenChange={vi.fn()} />
      </PaletteHarness>
    );
    expect(screen.queryByTestId("os-palette-agent-fallback")).not.toBeInTheDocument();
  });

  it("Should scope the picker to the destination tab and release it on close [UT-081, UT-082]", () => {
    paletteMocks.paletteIntent = { kind: "destination", windowId: "window:new-tab" };
    paletteMocks.desktop = desktopFixture({}, null);
    const { result, rerender } = renderRoot();

    expect(result.current.destinationWindowId).toBe("window:new-tab");
    rerender({ open: false });
    // Dismissing the palette abandons the intent without destroying the tab.
    expect(result.current.destinationWindowId).toBeNull();
    expect(paletteMocks.closeWindow).not.toHaveBeenCalled();
  });

  it("Should hand the empty tab's place to the picked session [UT-080]", async () => {
    paletteMocks.paletteIntent = { kind: "destination", windowId: "window:new-tab" };
    paletteMocks.desktop = desktopFixture({ "window:new-tab": newTabWindowFixture() }, null);
    const { result } = renderRoot();

    await act(async () => {
      result.current.openSession({
        sessionId: "session:one",
        title: "One",
        agentName: "codex",
        workspaceId: "workspace:alpha",
        route: { pathname: "/agents/codex/sessions/session%3Aone", search: {} },
      });
    });

    expect(paletteMocks.paletteIntentCleared).toHaveBeenCalledOnce();
    expect(paletteMocks.coordinator.userOpen).toHaveBeenCalledWith({
      app: "session",
      instanceKey: "session:one",
      route: { pathname: "/agents/codex/sessions/session%3Aone", search: {} },
      afterWindowId: "window:new-tab",
    });
    await waitFor(() => expect(paletteMocks.closeWindow).toHaveBeenCalledWith("window:new-tab"));
    // BR-20: destination picking is not a landing, so the shared jump stays out.
    expect(paletteMocks.jumpToSession).not.toHaveBeenCalled();
  });

  it.each([
    { name: "an empty desktop", windowId: null },
    { name: "a New Tab another client already closed", windowId: "window:new-tab" },
  ])("Should open the pick unanchored for $name (#1799)", async ({ windowId }) => {
    paletteMocks.paletteIntent = { kind: "destination", windowId };
    paletteMocks.desktop = desktopFixture({}, null);
    const { result } = renderRoot();
    expect(result.current.destination).toBe(true);
    const command = PALETTE_REGISTRY.byId.get("app.open.terminal");
    if (command === undefined) throw new Error("Expected the Terminal command fixture.");

    await act(async () => {
      result.current.runCommand(command);
    });

    expect(paletteMocks.paletteIntentCleared).toHaveBeenCalledOnce();
    expect(paletteMocks.coordinator.userOpen).toHaveBeenCalledExactlyOnceWith({ app: "terminal" });
    await act(async () => {});
    expect(paletteMocks.closeWindow).not.toHaveBeenCalled();
  });

  it("Should hand the empty tab's place to a fresh app instance [UT-080]", async () => {
    paletteMocks.paletteIntent = { kind: "destination", windowId: "window:new-tab" };
    paletteMocks.desktop = desktopFixture(
      {
        "window:loops": windowFixture({ id: "window:loops", app: "loops" }),
        "window:new-tab": newTabWindowFixture(),
      },
      "window:new-tab"
    );
    const { result } = renderRoot();
    const command = PALETTE_REGISTRY.byId.get("app.open.loops");
    if (command === undefined) throw new Error("Expected the Loops command fixture.");

    await act(async () => {
      result.current.runCommand(command);
    });

    expect(paletteMocks.paletteIntentCleared).toHaveBeenCalledOnce();
    expect(paletteMocks.coordinator.userOpen).toHaveBeenCalledWith({
      app: "loops",
      afterWindowId: "window:new-tab",
    });
    await waitFor(() => expect(paletteMocks.closeWindow).toHaveBeenCalledWith("window:new-tab"));
  });

  it("Should hand a split pane's place to the pick instead of opening a separate tab", async () => {
    paletteMocks.paletteIntent = { kind: "destination", windowId: "window:new-tab" };
    paletteMocks.desktop = desktopFixture(
      {
        "window:loops": windowFixture({ id: "window:loops", app: "loops", inSplit: true }),
        "window:new-tab": { ...newTabWindowFixture(), inSplit: true, tabId: "tab:loops" },
      },
      "window:new-tab"
    );
    const { result } = renderRoot();
    const command = PALETTE_REGISTRY.byId.get("app.open.terminal");
    if (command === undefined) throw new Error("Expected the Terminal command fixture.");

    await act(async () => {
      result.current.runCommand(command);
    });

    await waitFor(() => expect(paletteMocks.closeWindow).toHaveBeenCalledWith("window:new-tab"));
    expect(paletteMocks.coordinator.userFocus).toHaveBeenCalledWith("window:new-tab");
    expect(paletteMocks.coordinator.userOpen).toHaveBeenCalledExactlyOnceWith({
      app: "terminal",
      forceNewInstance: true,
      placement: "split",
    });
    expect(paletteMocks.coordinator.userFocus.mock.invocationCallOrder[0]).toBeLessThan(
      paletteMocks.coordinator.userOpen.mock.invocationCallOrder[0] ?? 0
    );
  });

  it("Should open Terminal through userOpen and not land a session", async () => {
    paletteMocks.paletteIntent = { kind: "destination", windowId: "window:new-tab" };
    paletteMocks.desktop = desktopFixture(
      {
        "window:loops": windowFixture({ id: "window:loops", app: "loops" }),
        "window:new-tab": newTabWindowFixture(),
      },
      "window:new-tab"
    );
    const { result } = renderRoot();
    const command = PALETTE_REGISTRY.byId.get("app.open.terminal");
    if (command === undefined) throw new Error("Expected the Terminal command fixture.");

    await act(async () => {
      result.current.runCommand(command);
    });

    expect(paletteMocks.paletteIntentCleared).toHaveBeenCalledOnce();
    expect(paletteMocks.coordinator.userOpen).toHaveBeenCalledExactlyOnceWith({
      app: "terminal",
      afterWindowId: "window:new-tab",
    });
    expect(paletteMocks.jumpToSession).not.toHaveBeenCalled();
    await waitFor(() => expect(paletteMocks.closeWindow).toHaveBeenCalledWith("window:new-tab"));
  });

  it("Should open the Automations editor with the chosen start [UT-112, IT-020]", async () => {
    paletteMocks.paletteIntent = { kind: "destination", windowId: "window:new-tab" };
    paletteMocks.desktop = desktopFixture(
      {
        "window:loops": windowFixture({ id: "window:loops", app: "loops" }),
        "window:new-tab": newTabWindowFixture(),
      },
      "window:new-tab"
    );
    const { result } = renderRoot();
    const command = paletteCommand({
      id: "automation.create.event",
      title: "New automation on an event",
      section: "Apps",
      action: {
        kind: "navigate",
        app: "automations",
        args: { pathname: "/automations", create: "1", start: "event" },
      },
      execution: { retry_safe: true, single_flight: false },
    });

    await act(async () => {
      result.current.runCommand(command);
    });

    expect(paletteMocks.coordinator.userOpen).toHaveBeenCalledExactlyOnceWith({
      app: "automations",
      route: { pathname: "/automations", search: { create: "1", start: "event" } },
      afterWindowId: "window:new-tab",
    });
  });

  it("Should land a prompt-fallback session as a new session through the shared jump", () => {
    const onOpenChange = vi.fn();
    renderRoot(true, onOpenChange);

    act(() =>
      paletteMocks.fallbackOnCreated?.({
        id: "session:new",
        agent_name: "codex",
        workspace_id: "workspace:alpha",
      })
    );

    expect(onOpenChange).toHaveBeenCalledWith(false);
    // A created session prefers the operator's existing Session window (#825).
    expect(paletteMocks.jumpToSession).toHaveBeenCalledExactlyOnceWith({
      sessionId: "session:new",
      agentName: "codex",
      workspaceId: "workspace:alpha",
      reuseSessionWindow: true,
    });
  });

  it("Should land on a session through the shared attention jump [BR-20]", async () => {
    const { result } = renderRoot();

    await act(async () => {
      result.current.openSession({
        sessionId: "session:one",
        title: "One",
        agentName: "codex",
        workspaceId: "workspace:alpha",
        route: { pathname: "/agents/codex/sessions/session%3Aone", search: {} },
      });
    });

    expect(paletteMocks.jumpToSession).toHaveBeenCalledExactlyOnceWith({
      sessionId: "session:one",
      agentName: "codex",
      workspaceId: "workspace:alpha",
    });
    // The root must not keep a second landing implementation of its own.
    expect(paletteMocks.coordinator.userOpen).not.toHaveBeenCalled();
  });

  it("Should drop a choose-held quote when the session picker is dismissed", async () => {
    const held = stageSessionTerminalQuote({
      sessionId: "session:held",
      terminalId: "term-4f21c9a03b7e",
      fromLine: 1,
      lines: ["stale choose quote"],
    });
    clearSessionTerminalQuote("session:held");
    holdChooseSessionTerminalQuote(held);

    const first = renderRoot(true, vi.fn());
    first.rerender({ open: false });
    expect(peekChooseSessionTerminalQuote()).toBeNull();

    const later = renderRoot(true, vi.fn());
    await act(async () => {
      later.result.current.openSession({
        sessionId: "session:later",
        title: "Later",
        agentName: "codex",
        workspaceId: "workspace:alpha",
        route: { pathname: "/agents/codex/sessions/session%3Alater", search: {} },
      });
    });

    expect(peekSessionTerminalQuote("session:later")).toBeNull();
    expect(peekChooseSessionTerminalQuote()).toBeNull();
  });

  it.each([undefined, "cmp_remote"])(
    "Should stage a choose-held quote exactly once on %s",
    async computerId => {
      const held = stageSessionTerminalQuote({
        sessionId: "session:held",
        terminalId: "term-4f21c9a03b7e",
        fromLine: 1,
        lines: ["chosen quote"],
      });
      clearSessionTerminalQuote("session:held");
      holdChooseSessionTerminalQuote(held);

      const { result } = renderRoot();
      await act(async () => {
        result.current.openSession({
          sessionId: "session:one",
          title: "One",
          agentName: "codex",
          workspaceId: "workspace:alpha",
          ...(computerId ? { computerId } : {}),
          route: {
            pathname: "/agents/codex/sessions/session%3Aone",
            search: computerId ? { computer: computerId } : {},
          },
        });
      });

      const sessionKey = sessionRowKey({
        sessionId: "session:one",
        computerId: computerId ?? "local",
      });
      expect(peekSessionTerminalQuote(sessionKey)?.text).toBe(held.text);
      if (computerId) expect(peekSessionTerminalQuote("session:one")).toBeNull();
      expect(peekChooseSessionTerminalQuote()).toBeNull();
      clearSessionTerminalQuote(sessionKey);
    }
  );

  it("Should open a concrete domain row on its identity route", async () => {
    paletteMocks.commandAvailable = true;
    paletteMocks.desktop = {
      ...desktopFixture({ "window:loops": windowFixture() }, "window:loops"),
      snapshot: commandSnapshot("workspace:alpha"),
    };
    const onOpenChange = vi.fn();
    const { result } = renderRoot(true, onOpenChange);

    await act(async () => {
      result.current.openDomainRow({
        app: "loops",
        key: "loop:task-42",
        label: "Review release",
        route: { pathname: "/loops/task-42", search: {} },
        workspaceId: "workspace:alpha",
      });
    });

    // A task row takes the one item path, bound to its own project, so under All
    // projects it opens in place instead of switching project.
    expect(onOpenChange).toHaveBeenCalledExactlyOnceWith(false);
    expect(paletteMocks.openItem).toHaveBeenCalledExactlyOnceWith(
      {
        app: "loops",
        binding: { kind: "project", workspaceId: "workspace:alpha" },
        route: { pathname: "/loops/task-42", search: {} },
      },
      "Couldn't open Review release. Try again."
    );
    expect(paletteMocks.coordinator.userOpen).not.toHaveBeenCalled();
    expect(paletteMocks.setActiveWorkspaceId).not.toHaveBeenCalled();
  });

  // Agents: under All projects a project agent opens in place bound to its project; a
  // user-layer agent (no project) opens unbound and reads the user layer.
  it("Should open an All projects agent row in place, and a user-layer agent unbound", async () => {
    paletteMocks.scope = "global";
    paletteMocks.commandAvailable = true;
    paletteMocks.desktop = {
      ...desktopFixture({ "window:loops": windowFixture() }, "window:loops"),
      snapshot: commandSnapshot("global"),
    };
    const { result } = renderRoot(true);

    await act(async () => {
      result.current.openDomainRow({
        app: "agents",
        key: "agent:workspace:alpha:reviewer",
        label: "reviewer",
        route: { pathname: "/agents/reviewer", search: {} },
        workspaceId: "workspace:alpha",
      });
    });
    expect(paletteMocks.openItem).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({
        app: "agents",
        binding: { kind: "project", workspaceId: "workspace:alpha" },
      }),
      "Couldn't open reviewer. Try again."
    );
    expect(paletteMocks.setActiveWorkspaceId).not.toHaveBeenCalled();

    await act(async () => {
      result.current.openDomainRow({
        app: "agents",
        key: "agent:global:general",
        label: "general",
        route: { pathname: "/agents/general", search: {} },
      });
    });
    expect(paletteMocks.coordinator.userOpen).toHaveBeenCalledWith(
      expect.objectContaining({ app: "agents", route: { pathname: "/agents/general", search: {} } })
    );
    expect(paletteMocks.openItem).toHaveBeenCalledTimes(1);
  });

  it("Should bind a User loop row to the User scope", async () => {
    paletteMocks.scope = "global";
    const { result } = renderRoot(true);

    await act(async () => {
      result.current.openDomainRow({
        app: "loops",
        key: "loop:task-user",
        label: "User loop",
        route: { pathname: "/loops/task-user", search: {} },
      });
    });

    expect(paletteMocks.openItem).toHaveBeenCalledWith(
      expect.objectContaining({ binding: { kind: "user" } }),
      expect.any(String)
    );
  });

  it("Should open a terminal catalog row as that instance, not a session", async () => {
    paletteMocks.commandAvailable = true;
    paletteMocks.desktop = {
      ...desktopFixture({ "window:loops": windowFixture() }, "window:loops"),
      snapshot: commandSnapshot("workspace:alpha"),
    };
    const { result } = renderRoot(true);

    await act(async () => {
      result.current.openDomainRow({
        app: "terminal",
        key: "terminal:term-4f21c9a03b7e",
        label: "dev server",
        detail: "running · agent claude-code",
        status: "running",
        route: { pathname: "/terminal/term-4f21c9a03b7e", search: {} },
      });
    });

    expect(paletteMocks.coordinator.userOpen).toHaveBeenCalledExactlyOnceWith({
      app: "terminal",
      instanceKey: "term-4f21c9a03b7e",
      route: { pathname: "/terminal/term-4f21c9a03b7e", search: {} },
    });
    expect(paletteMocks.jumpToSession).not.toHaveBeenCalled();
  });

  it("Should report when the coordinator refuses a concrete domain target", async () => {
    paletteMocks.commandAvailable = true;
    paletteMocks.desktop = {
      ...desktopFixture({ "window:loops": windowFixture() }, "window:loops"),
      snapshot: commandSnapshot("workspace:alpha"),
    };
    paletteMocks.coordinator.userOpen.mockResolvedValueOnce(null);
    const onOpenChange = vi.fn();
    const { result } = renderRoot(true, onOpenChange);

    await act(async () => {
      result.current.openDomainRow({
        app: "vault",
        key: "vault:unreachable",
        label: "Unavailable secret",
        route: { pathname: "/vault", search: { ref: "unreachable" } },
      });
    });

    await waitFor(() =>
      expect(paletteMocks.notifyUser).toHaveBeenCalledWith({
        message: "Couldn't open Unavailable secret. Try again.",
        tone: "error",
      })
    );
  });

  it("Should switch to a global row's owning workspace before opening it", async () => {
    paletteMocks.scope = "global";
    paletteMocks.commandAvailable = true;
    paletteMocks.desktop = {
      ...desktopFixture({ "window:loops": windowFixture() }, "window:loops"),
      snapshot: commandSnapshot("workspace:alpha"),
    };
    const onOpenChange = vi.fn();
    const rendered = renderRoot(true, onOpenChange);

    act(() => {
      rendered.result.current.openDomainRow({
        app: "automations",
        key: "job:job-beta",
        label: "Beta job",
        route: { pathname: "/automations/jobs/job-beta", search: {} },
        workspaceId: "workspace:beta",
      });
    });

    expect(paletteMocks.setActiveWorkspaceId).toHaveBeenCalledExactlyOnceWith("workspace:beta");
    expect(paletteMocks.coordinator.userOpen).not.toHaveBeenCalled();

    paletteMocks.activeWorkspaceId = "workspace:beta";
    paletteMocks.desktop = {
      ...paletteMocks.desktop,
      snapshot: commandSnapshot("workspace:beta"),
    };
    rendered.rerender({ open: true });

    await waitFor(() =>
      expect(paletteMocks.coordinator.userOpen).toHaveBeenCalledExactlyOnceWith({
        app: "automations",
        route: { pathname: "/automations/jobs/job-beta", search: {} },
      })
    );
  });

  it("Should retain a foreign target after the pushed palette view closes", async () => {
    paletteMocks.scope = "global";
    paletteMocks.commandAvailable = true;
    paletteMocks.desktop = {
      ...desktopFixture({ "window:loops": windowFixture() }, "window:loops"),
      snapshot: commandSnapshot("workspace:alpha"),
    };
    const onOpenChange = vi.fn();
    const rendered = renderRoot(true, onOpenChange);

    act(() => {
      rendered.result.current.openDomainRow({
        app: "automations",
        key: "job:job-beta",
        label: "Beta job",
        route: { pathname: "/automations/jobs/job-beta", search: {} },
        workspaceId: "workspace:beta",
      });
    });

    expect(onOpenChange).toHaveBeenCalledExactlyOnceWith(false);
    expect(paletteMocks.coordinator.userOpen).not.toHaveBeenCalled();

    rendered.rerender({ open: false });
    paletteMocks.activeWorkspaceId = "workspace:beta";
    paletteMocks.desktop = {
      ...paletteMocks.desktop,
      snapshot: commandSnapshot("workspace:beta"),
    };
    rendered.rerender({ open: false });

    await waitFor(() =>
      expect(paletteMocks.coordinator.userOpen).toHaveBeenCalledExactlyOnceWith({
        app: "automations",
        route: { pathname: "/automations/jobs/job-beta", search: {} },
      })
    );
  });

  it("Should wait for the window manager workspace after the runtime is ready", async () => {
    paletteMocks.commandAvailable = true;
    paletteMocks.desktop = {
      ...desktopFixture({ "window:loops": windowFixture() }, "window:loops"),
      snapshot: commandSnapshot("workspace:stale"),
    };
    const onOpenChange = vi.fn();
    const rendered = renderRoot(true, onOpenChange);

    act(() => {
      rendered.result.current.openDomainRow({
        app: "automations",
        key: "job:job-alpha",
        label: "Alpha job",
        route: { pathname: "/automations/jobs/job-alpha", search: {} },
        workspaceId: "workspace:alpha",
      });
    });

    expect(paletteMocks.setActiveWorkspaceId).not.toHaveBeenCalled();
    expect(paletteMocks.coordinator.userOpen).not.toHaveBeenCalled();

    paletteMocks.desktop = {
      ...paletteMocks.desktop,
      snapshot: commandSnapshot("workspace:alpha"),
    };
    rendered.rerender({ open: true });

    await waitFor(() =>
      expect(paletteMocks.coordinator.userOpen).toHaveBeenCalledExactlyOnceWith({
        app: "automations",
        route: { pathname: "/automations/jobs/job-alpha", search: {} },
      })
    );
  });

  it("Should offer only navigable targets in destination mode and stay honest when none are eligible [UT-107, UT-108]", () => {
    paletteMocks.paletteIntent = { kind: "destination", windowId: "window:new-tab" };
    paletteMocks.desktop = desktopFixture({}, null);
    const { result } = renderRoot();

    expect(result.current.destination).toBe(true);
    const offered = result.current.sections.flatMap(section =>
      section.commands.map(command => command.action.kind)
    );
    expect(offered.length).toBeGreaterThan(0);
    expect(new Set(offered)).toEqual(new Set(["navigate"]));
    // Tabs and worktrees are absent in destination mode, not disabled.
    expect(result.current.entities.tabs).toHaveLength(0);
    expect(result.current.entities.worktrees).toHaveLength(0);

    act(() => result.current.setQuery("zzzz"));
    expect(result.current.sections).toHaveLength(0);
  });

  it("Should preserve the selected tab route by activating its existing window [UT-090]", async () => {
    paletteMocks.desktop = desktopFixture(
      {
        "window:deep-loop": windowFixture({
          id: "window:deep-loop",
          navStack: [{ pathname: "/loops", search: {} }],
          route: { pathname: "/loops/task-42", search: { pane: "activity" } },
        }),
      },
      "window:deep-loop"
    );
    const { result } = renderRoot();

    await act(async () => {
      result.current.goToTab("window:deep-loop");
    });

    expect(paletteMocks.coordinator.userActivateWindow).toHaveBeenCalledWith("window:deep-loop");
  });

  // Invariant: the link command reaches the focused session's one dialog, only once asked for.
  it("Should offer linking for the focused session and open its dialog", () => {
    const focused = windowFixture({
      app: "session",
      id: "window:session",
      instanceKey: "session:focused",
      route: { pathname: "/agents/codex/sessions/session%3Afocused", search: {} },
    });
    paletteMocks.desktop = desktopFixture({ [focused.id]: focused }, focused.id);
    const onOpenChange = vi.fn();
    const { result } = renderRoot(true, onOpenChange);
    expect(result.current.entities.linkSessionId).toBeNull();

    act(() => result.current.setQuery("link"));
    expect(result.current.entities.linkSessionId).toBe("session:focused");

    act(() => result.current.linkSession("session:focused"));
    expect(onOpenChange).toHaveBeenCalledWith(false);
    expect(sessionLinkDialogStore.getSnapshot().context.sessionId).toBe("session:focused");
    sessionLinkDialogStore.trigger.closed();
  });

  // Invariant: Move under… reaches the focused session's parent picker, only once asked for.
  it("Should offer Move under for the focused session and open its parent picker", () => {
    const focused = windowFixture({
      app: "session",
      id: "window:session",
      instanceKey: "session:focused",
      route: { pathname: "/agents/codex/sessions/session%3Afocused", search: {} },
    });
    paletteMocks.desktop = desktopFixture({ [focused.id]: focused }, focused.id);
    paletteMocks.fallbackAgentEnabled = true;
    const onOpenChange = vi.fn();
    const { result } = renderRoot(true, onOpenChange);
    expect(result.current.entities.moveSessionId).toBeNull();

    act(() => result.current.setQuery("parent"));
    expect(result.current.entities.moveSessionId).toBe("session:focused");
    // A matched focused-session command is a direct result: no agent fallback ahead of it.
    expect(result.current.fallback).toBeNull();

    act(() => result.current.moveSession("session:focused"));
    expect(onOpenChange).toHaveBeenCalledWith(false);
    expect(sessionParentPickerStore.getSnapshot().context.sessionId).toBe("session:focused");
    sessionParentPickerStore.trigger.closed();
  });

  // Invariant: New session with same setup (#1769) is offered only when the focused session's
  // window listens for it (a live, local user session), only once asked for, and reaches that window.
  it("Should offer New session with same setup for the focused session and request it", () => {
    const focused = windowFixture({
      app: "session",
      id: "window:session",
      instanceKey: "session:focused",
      route: { pathname: "/agents/codex/sessions/session%3Afocused", search: {} },
    });
    paletteMocks.desktop = desktopFixture({ [focused.id]: focused }, focused.id);
    const onOpenChange = vi.fn();
    const { result } = renderRoot(true, onOpenChange);

    // No window listens (a remote, archived or subagent session): the palette offers nothing.
    act(() => result.current.setQuery("same setup"));
    expect(result.current.entities.sameSetupSessionId).toBeNull();

    // The window starts listening while the palette is open: the row follows without a new query.
    const requested = vi.fn();
    let unsubscribe = () => {};
    act(() => {
      unsubscribe = subscribeSessionSameSetup("session:focused", requested);
    });
    try {
      expect(result.current.entities.sameSetupSessionId).toBe("session:focused");

      act(() => result.current.setQuery(""));
      expect(result.current.entities.sameSetupSessionId).toBeNull();

      act(() => result.current.setQuery("same setup"));
      expect(result.current.entities.sameSetupSessionId).toBe("session:focused");

      act(() => result.current.newSessionSameSetup("session:focused"));
      expect(onOpenChange).toHaveBeenCalledWith(false);
      expect(requested).toHaveBeenCalledOnce();
    } finally {
      act(() => unsubscribe());
    }
    // The window stops listening (the session was archived): the row leaves at once.
    expect(result.current.entities.sameSetupSessionId).toBeNull();
  });

  it("Should offer Rewind to checkpoint in This session only while a rewind-eligible window listens [S5]", () => {
    const focused = windowFixture({
      app: "session",
      id: "window:session",
      instanceKey: "session:focused",
      route: { pathname: "/agents/codex/sessions/session%3Afocused", search: {} },
    });
    paletteMocks.desktop = desktopFixture({ [focused.id]: focused }, focused.id);
    const onOpenChange = vi.fn();
    const { result } = renderRoot(true, onOpenChange);

    act(() => result.current.setQuery("rewind"));
    expect(result.current.entities.rewindSessionId).toBeNull();

    const requested = vi.fn();
    let unsubscribe = () => {};
    act(() => {
      unsubscribe = subscribeSessionRewindPicker("session:focused", requested);
    });
    try {
      expect(result.current.entities.rewindSessionId).toBe("session:focused");
      act(() => result.current.rewindSession("session:focused"));
      expect(onOpenChange).toHaveBeenCalledWith(false);
      expect(requested).toHaveBeenCalledOnce();
    } finally {
      act(() => unsubscribe());
    }
    expect(result.current.entities.rewindSessionId).toBeNull();
  });

  it("Should render contextual Go to tab results, attention, and no empty group [UT-100]", async () => {
    const alpha = windowFixture({ id: "window:alpha" });
    const beta = windowFixture({ desktopId: "desktop:beta", id: "window:beta" });
    const waiting = windowFixture({
      app: "session",
      desktopId: "desktop:beta",
      id: "window:waiting",
      instanceKey: "session:waiting",
      route: { pathname: "/agents/codex/sessions/session%3Awaiting", search: {} },
    });
    paletteMocks.sessions = [
      {
        agent_name: "codex",
        badge: "running",
        id: "session:waiting",
        name: "Needs input",
        updated_at: "2026-08-16T10:00:00Z",
      },
    ];
    paletteMocks.isWaiting.mockImplementation(
      (sessionId: string) => sessionId === "session:waiting"
    );
    paletteMocks.desktop = desktopFixture(
      { [alpha.id]: alpha, [beta.id]: beta, [waiting.id]: waiting },
      alpha.id
    );

    const rendered = renderPalette();

    expect(screen.getByText("Go to tab")).toBeInTheDocument();
    expect(screen.getByTestId("os-palette-tab-window:alpha")).toHaveTextContent("LoopsAlpha");
    expect(screen.getByTestId("os-palette-tab-window:beta")).toHaveTextContent("LoopsBeta");

    paletteMocks.rankSignals = TEST_RANK_SIGNALS;
    fireEvent.change(screen.getByPlaceholderText("Search apps, sessions, messages, and actions…"), {
      target: { value: "Needs input" },
    });
    expect(await screen.findByTestId("os-palette-tab-window:waiting")).toHaveTextContent(
      "Needs input1Beta"
    );

    paletteMocks.desktop = desktopFixture({}, null);
    rendered.rerender(
      <PaletteHarness>
        <OsCommandPalette open dispatch={paletteDispatch} onOpenChange={vi.fn()} />
      </PaletteHarness>
    );
    expect(screen.queryByText("Go to tab")).not.toBeInTheDocument();
  });

  it("Should activate a background tab on its desktop through the single activation action [UT-101]", async () => {
    paletteMocks.desktop = desktopFixture(
      {
        "window:background": windowFixture({
          desktopId: "desktop:beta",
          id: "window:background",
          shown: false,
          tabActive: false,
        }),
      },
      null
    );
    const { result } = renderRoot();

    await act(async () => {
      result.current.goToTab("window:background");
    });

    expect(paletteMocks.coordinator.userActivateWindow).toHaveBeenCalledWith("window:background");
  });
});

function paletteSession(
  overrides: Partial<PaletteSessionFixture> & { id: string }
): PaletteSessionFixture {
  return {
    name: null,
    agent_name: "claude",
    badge: "idle",
    workspace_id: "workspace:alpha",
    updated_at: "2026-08-16T10:00:00Z",
    ...overrides,
  };
}

function workspaceGroup(
  workspaceId: string,
  name: string,
  sessions: PaletteSessionFixture[],
  overrides: Partial<{ loading: boolean; failed: boolean }> = {}
) {
  return {
    workspaceId,
    workspaceName: name,
    sessions,
    total: sessions.length,
    loading: false,
    failed: false,
    retry: () => undefined,
    ...overrides,
  };
}

async function pushSessionsView(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByTestId("os-palette-command-palette.view.sessions"));
  return screen.getByPlaceholderText("Search titles and messages…");
}

/**
 * A linked computer that has one project. `null`: it did not send its projects yet. With `stale`, the
 * palette reads them again.
 */
function linkComputer(
  project: { id: string; name: string; repository_key: string } | null,
  { stale = false } = {}
) {
  paletteQueryClient.setQueryData(computersListOptions(true).queryKey, {
    computers: [
      {
        id: LINKED_COMPUTER_ID,
        name: "studio",
        platform: "darwin_arm64",
        version: "1.0.0",
        status: "connected",
        enabled: true,
        scopes: ["sessions:operate", "settings:write"],
        diagnosis: null,
        account_id: "acct_1",
        added_at: "2026-08-15T00:00:00Z",
        last_connected_at: "2026-08-15T10:00:00Z",
        load_balancing_weight: 1,
        plan_state: "ok",
        protocol: { min: 1, max: 1 },
        route_in_use: null,
        routes: [],
      },
    ],
    local: LOCAL_COMPUTER,
  } as never);
  if (project === null) return;
  paletteQueryClient.setQueryData(
    computerWorkspacesOptions(LINKED_COMPUTER_ID).queryKey,
    [project] as never,
    stale ? { updatedAt: 1 } : undefined
  );
}

describe("palette nested views", () => {
  beforeEach(() => {
    resetPaletteHarness();
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it("Should push a view, keep editing text, and pop only on an empty query [UT-059]", async () => {
    const user = userEvent.setup();
    paletteMocks.sessions = [paletteSession({ id: "s-1", name: "Refactor session store" })];
    renderPalette();
    expect(screen.queryByTestId("os-palette-back")).not.toBeInTheDocument();

    const input = await pushSessionsView(user);
    expect(screen.getByTestId("os-palette-back")).toHaveAccessibleName("Back to commands");

    await user.type(input, "ref");
    expect(input).toHaveValue("ref");
    await user.keyboard("{Backspace}");
    expect(input).toHaveValue("re");
    expect(screen.getByTestId("os-palette-back")).toBeInTheDocument();

    await user.clear(input);
    await user.keyboard("{Backspace}");
    expect(screen.queryByTestId("os-palette-back")).not.toBeInTheDocument();
    expect(screen.getByTestId("os-palette-command-palette.view.sessions")).toBeInTheDocument();
  });

  it("Should make a chip of a finished filter or of an accepted value, and drop it before the view", async () => {
    const user = userEvent.setup();
    renderPalette();
    const input = await pushSessionsView(user);

    await user.type(input, "webhook from:me ");
    expect(input).toHaveValue("webhook ");
    await waitFor(() =>
      expect(paletteMocks.searches).toHaveBeenCalledWith(
        expect.objectContaining({ text: "from:me webhook" })
      )
    );
    // The chips show the filters, so the message quotes only the words.
    expect(await screen.findByText("No sessions match “webhook”")).toBeVisible();

    await user.type(input, "project:");
    expect(screen.getByTestId("os-palette-filter-suggestion-project-Alpha")).toBeInTheDocument();
    // The search is in one project, so no other one can be the value.
    expect(
      screen.queryByTestId("os-palette-filter-suggestion-project-Beta")
    ).not.toBeInTheDocument();
    await user.keyboard("{Tab}");
    expect(input).toHaveValue("webhook ");
    await waitFor(() =>
      expect(paletteMocks.searches).toHaveBeenCalledWith(
        expect.objectContaining({ text: "from:me project:Alpha webhook" })
      )
    );
    // The space stays, so the next word does not join the last one.
    await user.type(input, "retries");
    await waitFor(() =>
      expect(paletteMocks.searches).toHaveBeenCalledWith(
        expect.objectContaining({ text: "from:me project:Alpha webhook retries" })
      )
    );

    await user.clear(input);
    await user.keyboard("{Backspace}");
    expect(screen.getByTestId("session-search-filter-clear")).toBeInTheDocument();
    await user.keyboard("{Backspace}");
    expect(screen.queryByTestId("session-search-filter-clear")).not.toBeInTheDocument();
    expect(screen.getByTestId("os-palette-back")).toBeInTheDocument();
    await user.keyboard("{Backspace}");
    expect(screen.queryByTestId("os-palette-back")).not.toBeInTheDocument();
  });

  it("Should make one chip of a quoted value with spaces, and keep a quote without its pair", async () => {
    const user = userEvent.setup();
    renderPalette();
    const input = await pushSessionsView(user);

    await user.type(input, 'cmd:"make gate from:me');
    expect(input).toHaveValue('cmd:"make gate from:me');
    expect(screen.queryByTestId("session-search-filter-clear")).not.toBeInTheDocument();
    expect(screen.queryByTestId("os-palette-filter-suggestion-from-me")).not.toBeInTheDocument();
    await waitFor(() =>
      expect(paletteMocks.searches).toHaveBeenCalledWith(
        expect.objectContaining({ text: 'cmd:"make gate from:me' })
      )
    );

    await user.clear(input);
    await user.type(input, 'cmd:"make gate"');
    expect(input).toHaveValue('cmd:"make gate"');
    await user.type(input, " lint");
    expect(input).toHaveValue("lint");
    expect(screen.getByTestId("session-search-filter-clear")).toBeInTheDocument();
    await waitFor(() =>
      expect(paletteMocks.searches).toHaveBeenCalledWith(
        expect.objectContaining({ text: 'cmd:"make gate" lint' })
      )
    );
  });

  it("Should open the Sessions view with a quote without its pair as text", () => {
    const { result } = renderHook(() =>
      useOsPaletteSessionsField({
        query: 'from:me cmd:"make gate',
        searchAllProjects: false,
      })
    );

    expect(result.current.text).toBe('cmd:"make gate');
    expect(result.current.query).toBe('from:me cmd:"make gate');
  });

  it.each([
    ["after:30d", "after:7d"],
    ["after:7d", "after:30d"],
  ])("Should search with both typed dates %s and %s, until the menu sets one", (first, second) => {
    const { result } = renderHook(() =>
      useOsPaletteSessionsField({ query: "", searchAllProjects: false })
    );

    act(() => result.current.change(`${first} ${second} migration`));
    expect(result.current.query).toBe(`${first} ${second} migration`);

    // With two values, the list of the chip adds the one that the operator selects.
    act(() =>
      result.current.setChips(
        result.current.chips.map(chip => ({ ...chip, values: [...chip.values, "after:1d"] }))
      )
    );
    expect(result.current.query).toBe("after:1d migration");
  });

  it.each([
    {
      key: "project",
      values: ["Alpha", "Beta", "Home", "user"],
      load: (names: readonly string[]) => {
        paletteMocks.registeredWorkspaces = names
          .filter(name => name !== "user")
          .map(name => ({ id: `workspace:${name}`, name }));
      },
      early: ["user"],
    },
    {
      key: "agent",
      values: ["claude", "codex", "reviewer", "writer"],
      load: (names: readonly string[]) => {
        paletteMocks.agentOptions = names.map(name => ({ name, label: name }));
      },
      early: ["writer"],
    },
  ])(
    "Should keep the first value of $key: selected while the values load, and the chosen one after a move",
    async ({ key, values, load, early }) => {
      const user = userEvent.setup();
      paletteMocks.scope = "global";
      load(early);
      const rendered = renderPalette();
      const show = (names: readonly string[]) => {
        load(names);
        rendered.rerender(
          <PaletteHarness>
            <OsCommandPalette open dispatch={paletteDispatch} onOpenChange={vi.fn()} />
          </PaletteHarness>
        );
      };
      const suggestion = (value: string | undefined) =>
        screen.getByTestId(`os-palette-filter-suggestion-${key}-${value}`);
      const [first, second, third, last] = values;

      await user.type(await pushSessionsView(user), `${key}:`);
      expect(suggestion(last)).toHaveAttribute("aria-selected", "true");
      show(values.slice(1));
      expect(suggestion(second)).toHaveAttribute("aria-selected", "true");

      await user.keyboard("{ArrowDown}");
      expect(suggestion(third)).toHaveAttribute("aria-selected", "true");
      show(values);
      expect(suggestion(first)).toHaveAttribute("aria-selected", "false");
      expect(suggestion(third)).toHaveAttribute("aria-selected", "true");
    }
  );

  it.each([
    { values: ["ME"], from: ["me"] },
    { values: ["Agent"], from: ["agent"] },
    { values: ["AGENT", "Me", "ME"], from: ["me", "agent"] },
  ])("Should preview the matches of from: $values in any letter case", async options => {
    const user = userEvent.setup();
    paletteMocks.previewSequence = 1;
    paletteMocks.searchFilters = options.values.map(value => ({
      key: "from",
      value,
      status: "applied",
    }));
    paletteMocks.messages = [
      {
        session: paletteSession({ id: "said", name: "Storage" }),
        sequence: 1,
        text: "Move the store to sqlite.",
      },
    ];
    renderPalette();
    const input = await pushSessionsView(user);

    await user.type(input, `${options.values.map(value => `from:${value}`).join(" ")} sqlite`);
    await screen.findByTestId("os-palette-message-view-said");
    await waitFor(() => expect(paletteMocks.previewAuthor).toHaveBeenLastCalledWith(options.from));
  });

  it.each([
    { typed: "project:nope ", shown: "No project named “nope”" },
    { typed: "agent:nope ", shown: "No agent named “nope”" },
    { typed: "before:yesterdayish ", shown: /yesterdayish/ },
    { typed: "project:nope is:archived ", shown: "No project named “nope”" },
    { typed: "project:ALPH from:ME after:7d ", shown: /^Add a word to search/ },
  ])("Should read the filters $typed without a word", async ({ typed, shown }) => {
    const user = userEvent.setup();
    paletteMocks.agentOptions = [{ name: "claude", label: "Claude" }];
    renderPalette();

    await user.type(await pushSessionsView(user), typed);
    expect(await screen.findByRole("heading", { name: shown })).toBeVisible();
    expect(screen.getByTestId("os-palette-session-clear-filters")).toBeInTheDocument();
  });

  it.each([
    { name: "no session of another project", repository: "acme/other", linked: null },
    {
      name: "only the same project",
      repository: "acme/alpha",
      linked: { all_workspaces: true, workspace_ids: ["workspace:studio"], all_profiles: true },
    },
    {
      name: "every project after Search all projects",
      repository: "acme/other",
      widen: true,
      linked: { all_workspaces: true, all_profiles: true },
    },
    {
      name: "only User sessions in User",
      repository: "acme/alpha",
      scope: "user" as const,
      linked: { workspace_id: "@user", all_profiles: true },
    },
  ])(
    "Should search $name on a linked computer, in the root, the Sessions view and its suggestions",
    async ({ repository, linked, widen = false, scope = "workspace" as const }) => {
      const user = userEvent.setup();
      paletteMocks.rankSignals = TEST_RANK_SIGNALS;
      paletteMocks.scope = scope;
      paletteMocks.registeredWorkspaces = [
        { id: "workspace:alpha", name: "Alpha", repository_key: "acme/alpha" },
      ];
      paletteMocks.sessions = [paletteSession({ id: "s-gateway", name: "Gateway timeout" })];
      linkComputer({ id: "workspace:studio", name: "Studio", repository_key: repository });
      renderPalette();

      await user.type(
        screen.getByPlaceholderText("Search apps, sessions, messages, and actions…"),
        "gateway"
      );
      if (widen) await user.click(await screen.findByText("Search all projects"));
      await waitFor(() =>
        expect(paletteMocks.linkedSearches).toHaveBeenLastCalledWith({ text: "gateway", linked })
      );

      await user.click(await screen.findByRole("option", { name: /Show all results in Sessions/ }));
      const input = screen.getByPlaceholderText("Search titles and messages…");
      paletteMocks.linkedSearches.mockClear();
      await user.type(input, " timeout");
      await waitFor(() =>
        expect(paletteMocks.linkedSearches).toHaveBeenCalledWith({
          text: "gateway timeout",
          linked,
        })
      );

      await user.type(input, " from:");
      expect(paletteMocks.linkedCounts).toHaveBeenLastCalledWith(linked);
    }
  );

  // Invariant: a failed read of the projects is not "this computer does not have the project". The
  // search leaves the computer out, and it says so. An earlier list decides only with the project.
  it.each([
    { name: "no computer that did not send its projects", project: null, noted: true },
    {
      name: "no computer without the project",
      project: { id: "workspace:studio", name: "Studio", repository_key: "acme/other" },
      noted: false,
    },
    {
      name: "no computer whose earlier list does not have the project",
      project: { id: "workspace:studio", name: "Studio", repository_key: "acme/other" },
      stale: true,
      noted: true,
    },
    {
      name: "the project of an earlier list",
      project: { id: "workspace:studio", name: "Studio", repository_key: "acme/alpha" },
      stale: true,
      noted: false,
      linked: { all_workspaces: true, workspace_ids: ["workspace:studio"], all_profiles: true },
    },
  ])(
    "Should search $name after a failed read, with a note only for a computer left out by it",
    async ({ project, noted, stale = false, linked = null }) => {
      const user = userEvent.setup();
      const fetcher = vi
        .spyOn(globalThis, "fetch")
        .mockImplementation(async () => Response.json({ error: "unavailable" }, { status: 503 }));
      onTestFinished(() => fetcher.mockRestore());
      const note = "studio didn't answer. These results don't include its sessions.";
      const expectNote = async () => {
        if (noted) expect(await screen.findByText(note)).toBeVisible();
        else expect(screen.queryByText(note)).not.toBeInTheDocument();
      };
      paletteMocks.rankSignals = TEST_RANK_SIGNALS;
      paletteMocks.suggestionCount = 3;
      paletteMocks.registeredWorkspaces = [
        { id: "workspace:alpha", name: "Alpha", repository_key: "acme/alpha" },
      ];
      paletteMocks.sessions = [paletteSession({ id: "s-gateway", name: "Gateway timeout" })];
      linkComputer(project, { stale });
      renderPalette();

      await user.type(
        screen.getByPlaceholderText("Search apps, sessions, messages, and actions…"),
        "gateway"
      );
      await waitFor(() =>
        expect(paletteMocks.linkedSearches).toHaveBeenLastCalledWith({
          text: "gateway",
          linked,
        })
      );
      if (stale) {
        const { queryKey } = computerWorkspacesOptions(LINKED_COMPUTER_ID);
        await waitFor(() =>
          expect(paletteQueryClient.getQueryState(queryKey)?.status).toBe("error")
        );
      }
      await expectNote();

      await user.click(await screen.findByRole("option", { name: /Show all results in Sessions/ }));
      const input = screen.getByPlaceholderText("Search titles and messages…");
      await user.type(input, " backlog");
      expect(await screen.findByRole("heading", { name: /^No sessions match/ })).toBeVisible();
      await expectNote();

      await user.type(input, " from:");
      expect(screen.getByTestId("os-palette-filter-suggestion-from-me")).toHaveTextContent(
        noted ? /3\+/ : /3(?!\+)/
      );
      expect(paletteMocks.linkedCounts).toHaveBeenLastCalledWith(linked);
    }
  );

  it.each([
    {
      name: "its own session",
      stepped: false,
      opened: { sessionId: "parent", agentName: "claude" },
    },
    {
      name: "the child at the match that the operator went to",
      stepped: true,
      opened: {
        sessionId: "child",
        agentName: "reviewer",
        find: { text: "payments", sequence: 7 },
      },
    },
  ])(
    "Should preview the child that has the match of a title and open $name",
    async ({ stepped, opened }) => {
      const user = userEvent.setup();
      paletteMocks.previewSequence = 7;
      paletteMocks.previewStepped = stepped;
      paletteMocks.sessions = [paletteSession({ id: "parent", name: "Payments" })];
      paletteMocks.titleMatch = {
        session_id: "child",
        session_title: "Refund worker",
        agent_name: "reviewer",
        sequence: 7,
      };
      renderPalette();
      await user.type(await pushSessionsView(user), "payments");

      await waitFor(() =>
        expect(paletteMocks.previewTarget).toHaveBeenLastCalledWith(
          expect.objectContaining({ sessionId: "child", sequence: 7 })
        )
      );
      expect(screen.getByRole("region", { name: "Preview of Refund worker" })).toBeInTheDocument();
      await user.keyboard("{Enter}");
      expect(paletteMocks.jumpToSession).toHaveBeenCalledExactlyOnceWith({
        ...opened,
        workspaceId: "workspace:alpha",
      });
    }
  );

  it("Should step the matches from the end of the text and open the session at the match on screen", async () => {
    const user = userEvent.setup();
    paletteMocks.previewSequence = 9;
    paletteMocks.messages = ["1", "2"].map(id => ({
      session: paletteSession({ id: `said-${id}`, name: `Billing ${id}` }),
      sequence: Number(id),
      text: "The webhook retries three times.",
    }));
    renderPalette();
    const input = await pushSessionsView(user);
    await user.type(input, "webhook");
    const first = await screen.findByTestId("os-palette-message-view-said-1");
    await waitFor(() => expect(first).toHaveAttribute("aria-selected", "true"));

    await user.keyboard("{ArrowRight}");
    expect(paletteMocks.nextMatch).toHaveBeenCalledOnce();
    expect(first).toHaveAttribute("aria-selected", "true");

    // At the first match the left arrow is the caret's, and inside the text both are.
    await user.keyboard("{ArrowLeft}{ArrowRight}");
    expect(paletteMocks.previousMatch).not.toHaveBeenCalled();
    expect(paletteMocks.nextMatch).toHaveBeenCalledOnce();

    await user.keyboard("{ArrowDown}");
    expect(screen.getByTestId("os-palette-message-view-said-2")).toHaveAttribute(
      "aria-selected",
      "true"
    );
    await user.keyboard("{Enter}");
    expect(paletteMocks.jumpToSession).toHaveBeenCalledWith(
      expect.objectContaining({ sessionId: "said-2", find: { text: "webhook", sequence: 9 } })
    );
  });

  it("Should enable the All projects Sessions view without a project workspace", async () => {
    const user = userEvent.setup();
    paletteMocks.scope = "global";
    paletteMocks.activeWorkspaceId = null;
    paletteMocks.sessions = [paletteSession({ id: "s-global", name: "Global session" })];
    renderPalette();

    await pushSessionsView(user);

    expect(paletteMocks.sessionsWorkspaceId).toHaveBeenLastCalledWith(null);
    expect(paletteMocks.sessionsEnabled).toHaveBeenLastCalledWith(true);
    expect(screen.getByTestId("os-palette-session-view-s-global")).toBeInTheDocument();
  });

  it("Should render only the active view's results and name its own empty state [UT-060]", async () => {
    const user = userEvent.setup();
    paletteMocks.sessions = [paletteSession({ id: "s-1", name: "Refactor session store" })];
    const rendered = renderPalette();
    expect(screen.getByTestId("os-palette-command-app.open.loops")).toBeInTheDocument();

    await pushSessionsView(user);
    expect(screen.getByTestId("os-palette-session-view-s-1")).toBeInTheDocument();
    // No root row bleeds into the level (BR-32): the view owns the surface.
    expect(screen.queryByTestId("os-palette-command-app.open.loops")).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("os-palette-command-palette.view.sessions")
    ).not.toBeInTheDocument();
    expect(screen.getByTestId("os-palette-footer")).toHaveTextContent("move");

    paletteMocks.sessions = [];
    rendered.rerender(
      <PaletteHarness>
        <OsCommandPalette open dispatch={paletteDispatch} onOpenChange={vi.fn()} />
      </PaletteHarness>
    );
    expect(screen.getByText("No sessions in this project yet.")).toBeInTheDocument();
    expect(screen.getByTestId("os-palette-back")).toBeInTheDocument();
    // The footer names only the keys that do something here.
    expect(screen.getByTestId("os-palette-footer")).not.toHaveTextContent(/move|open/);
    expect(screen.getByTestId("os-palette-footer")).toHaveTextContent("back");
  });

  it("Should say that the search failed and send the same text again from the field", async () => {
    const user = userEvent.setup();
    paletteMocks.searchFailed = true;
    renderPalette();
    const field = await pushSessionsView(user);
    await user.type(field, "webhook");

    expect(await screen.findByRole("heading", { name: "Couldn’t load sessions" })).toBeVisible();
    await user.click(screen.getByTestId("os-palette-session-search-retry"));

    expect(paletteMocks.retrySearch).toHaveBeenCalledOnce();
    expect(field).toHaveFocus();
    expect(field).toHaveValue("webhook");
  });

  it("Should name each session owner under the aggregate profile lens", async () => {
    const user = userEvent.setup();
    paletteMocks.profileAggregate = true;
    paletteMocks.sessions = [
      paletteSession({
        id: "s-marketing",
        name: "Campaign plan",
        profile_id: "01J9MARKETING00000000000000",
        profile_name: "marketing",
        profile_color: "#c26ad6",
        profile_icon: "megaphone",
        profile_archived: false,
      }),
    ];

    renderPalette();
    await pushSessionsView(user);

    const ownerTag = screen.getByTestId("profile-owner-tag");
    expect(ownerTag).toHaveAttribute("aria-label", "marketing");
    expect(ownerTag).toHaveAttribute("title", "marketing");
    expect(ownerTag).not.toHaveAttribute("data-archived");
  });

  it("Should request a state beyond the first 50 text matches", async () => {
    const user = userEvent.setup();
    paletteMocks.searchTruncated = true;
    paletteMocks.sessions = Array.from({ length: 50 }, (_, index) =>
      paletteSession({ id: `s-${index}`, name: `Deployment ${index}`, badge: "idle" })
    );
    renderPalette();
    const field = await pushSessionsView(user);
    await user.type(field, "deployment");
    await waitFor(() =>
      expect(screen.getByTestId("os-palette-session-filter-all")).toHaveTextContent(/50\+/)
    );
    await user.click(screen.getByTestId("os-palette-session-filter-working"));
    expect(paletteMocks.searches).toHaveBeenCalledWith(
      expect.objectContaining({ text: "deployment", badge: "running" })
    );
    expect(screen.getByTestId("os-palette-session-filter-working")).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    await user.click(screen.getByTestId("os-palette-session-filter-needs-you"));
    expect(paletteMocks.searches).toHaveBeenCalledWith(
      expect.objectContaining({
        text: "deployment",
        badge: expect.stringContaining("waiting-for-input"),
      })
    );
  });

  it("Should narrow by chip, name a zero match, and clear it in one keystroke [UT-061]", async () => {
    const user = userEvent.setup();
    paletteMocks.sessions = [
      paletteSession({ id: "s-needs", name: "Chargeback flow", badge: "waiting-for-input" }),
      paletteSession({ id: "s-running", name: "Fix payment retries", badge: "running" }),
    ];
    const rendered = renderPalette();
    const input = await pushSessionsView(user);

    expect(screen.getByTestId("os-palette-session-filter-all")).toHaveTextContent(/All\s*2/);
    expect(screen.queryByTestId("os-palette-session-filter-finished")).not.toBeInTheDocument();

    await user.click(screen.getByTestId("os-palette-session-filter-needs-you"));
    expect(screen.getByTestId("os-palette-session-view-s-needs")).toBeInTheDocument();
    expect(screen.queryByTestId("os-palette-session-view-s-running")).not.toBeInTheDocument();

    paletteMocks.sessions = [
      paletteSession({ id: "s-needs", name: "Chargeback flow", badge: "running" }),
      paletteSession({ id: "s-running", name: "Fix payment retries", badge: "running" }),
    ];
    rendered.rerender(
      <PaletteHarness>
        <OsCommandPalette open dispatch={paletteDispatch} onOpenChange={vi.fn()} />
      </PaletteHarness>
    );
    expect(screen.getByText("No session needs you right now.")).toBeInTheDocument();

    await user.click(input);
    await user.keyboard("{Backspace}");
    expect(screen.getByTestId("os-palette-session-view-s-needs")).toBeInTheDocument();
    expect(screen.getByTestId("os-palette-session-view-s-running")).toBeInTheDocument();
    expect(screen.getByTestId("os-palette-back")).toBeInTheDocument();
  });

  it("Should follow the topbar breadth across projects [UT-099]", async () => {
    const user = userEvent.setup();
    paletteMocks.scope = "global";
    paletteMocks.sessions = [
      paletteSession({ id: "s-alpha", name: "Refactor session store" }),
      paletteSession({
        id: "s-beta",
        name: "Chargeback flow",
        workspace_id: "workspace:beta",
        badge: "waiting-for-input",
      }),
    ];
    const rendered = renderPalette();
    await pushSessionsView(user);

    expect(paletteMocks.sessionsWorkspaceId).toHaveBeenLastCalledWith(null);
    expect(screen.getByTestId("os-palette-session-view-s-beta")).toHaveTextContent("Beta");
    // Attention-first survives the union: the needs-you row from the foreign
    // project outranks the idle row from this one.
    const rows = screen.getAllByTestId(/^os-palette-session-view-/);
    expect(rows.map(row => row.dataset.testid)).toEqual([
      "os-palette-session-view-s-beta",
      "os-palette-session-view-s-alpha",
    ]);

    paletteMocks.sessions = [];
    rendered.rerender(
      <PaletteHarness>
        <OsCommandPalette open dispatch={paletteDispatch} onOpenChange={vi.fn()} />
      </PaletteHarness>
    );
    expect(screen.getByText("No sessions across projects yet.")).toBeInTheDocument();
  });

  it("Should read the archive through its own toggle without touching the breadth [UT-061]", async () => {
    const user = userEvent.setup();
    paletteMocks.sessions = [paletteSession({ id: "s-alpha", name: "Refactor session store" })];
    renderPalette();
    await pushSessionsView(user);

    const archived = screen.getByTestId("os-palette-session-archived");
    expect(archived).toHaveAccessibleName("Archived");
    expect(archived).toHaveAttribute("aria-pressed", "false");
    expect(paletteMocks.sessionsFilters).toHaveBeenLastCalledWith(
      expect.not.objectContaining({ archive: expect.anything() })
    );

    await user.click(archived);

    expect(screen.getByTestId("os-palette-session-archived")).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    expect(paletteMocks.sessionsFilters).toHaveBeenLastCalledWith(
      expect.objectContaining({ archive: "only" })
    );
  });

  it("Should land on a session through the shared attention jump [UT-060]", async () => {
    const user = userEvent.setup();
    const onOpenChange = vi.fn();
    paletteMocks.sessions = [
      paletteSession({ id: "s-1", name: "Refactor session store", agent_name: "codex" }),
    ];
    render(
      <PaletteHarness>
        <OsCommandPalette open dispatch={paletteDispatch} onOpenChange={onOpenChange} />
      </PaletteHarness>
    );
    await pushSessionsView(user);

    await user.click(screen.getByTestId("os-palette-session-view-s-1"));

    expect(onOpenChange).toHaveBeenCalledWith(false);
    expect(paletteMocks.jumpToSession).toHaveBeenCalledWith({
      sessionId: "s-1",
      agentName: "codex",
      workspaceId: "workspace:alpha",
    });
    expect(paletteMocks.coordinator.userOpen).not.toHaveBeenCalled();
  });

  it("Should keep the keyboard selection while the session catalog moves underneath it [UT-076]", async () => {
    const user = userEvent.setup();
    const stamped = (id: string, minute: string) =>
      paletteSession({ id, name: id, attention_changed_at: `2026-08-16T10:0${minute}:00Z` });
    paletteMocks.sessions = [stamped("s-a", "3"), stamped("s-b", "2"), stamped("s-c", "1")];
    const rendered = renderPalette();
    await pushSessionsView(user);

    await waitFor(() => {
      expect(screen.getByTestId("os-palette-session-view-s-a")).toHaveAttribute(
        "aria-selected",
        "true"
      );
    });
    await user.keyboard("{ArrowDown}");
    expect(screen.getByTestId("os-palette-session-view-s-b")).toHaveAttribute(
      "aria-selected",
      "true"
    );

    paletteMocks.sessions = [
      stamped("s-new", "4"),
      stamped("s-a", "3"),
      stamped("s-b", "2"),
      stamped("s-c", "1"),
    ];
    rendered.rerender(
      <PaletteHarness>
        <OsCommandPalette open dispatch={paletteDispatch} onOpenChange={vi.fn()} />
      </PaletteHarness>
    );
    expect(screen.getByTestId("os-palette-session-view-s-b")).toHaveAttribute(
      "aria-selected",
      "true"
    );

    paletteMocks.sessions = [stamped("s-new", "4"), stamped("s-a", "3"), stamped("s-c", "1")];
    rendered.rerender(
      <PaletteHarness>
        <OsCommandPalette open dispatch={paletteDispatch} onOpenChange={vi.fn()} />
      </PaletteHarness>
    );
    expect(screen.getByTestId("os-palette-session-view-s-c")).toHaveAttribute(
      "aria-selected",
      "true"
    );
  });

  it("Should keep the selected domain row when an earlier async domain arrives [UT-114]", async () => {
    const user = userEvent.setup();
    const loopRows = ["alpha", "beta"].map(id => ({
      key: `loop:${id}`,
      label: `Loop ${id}`,
      app: "loops" as const,
      route: { pathname: "/loops", search: { q: id } },
    }));
    paletteMocks.domainSections = [
      { title: "Loops", rows: loopRows, total: loopRows.length, loading: false, error: null },
    ];
    const rendered = renderPalette();

    const selectedLoop = screen.getByTestId("os-palette-domain-row-loop:beta");
    await user.hover(selectedLoop);
    expect(selectedLoop).toHaveAttribute("aria-selected", "true");

    paletteMocks.domainSections = [
      {
        title: "Agents",
        rows: [
          {
            key: "agent:codex",
            label: "Codex",
            app: "agents",
            route: { pathname: "/agents", search: {} },
          },
        ],
        total: 1,
        loading: false,
        error: null,
      },
      { title: "Loops", rows: loopRows, total: loopRows.length, loading: false, error: null },
    ];
    rendered.rerender(
      <PaletteHarness>
        <OsCommandPalette open dispatch={paletteDispatch} onOpenChange={vi.fn()} />
      </PaletteHarness>
    );

    expect(screen.getByTestId("os-palette-domain-row-loop:beta")).toHaveAttribute(
      "aria-selected",
      "true"
    );
  });

  it("Should page bounded results while exact chips and server search include older history", async () => {
    const user = userEvent.setup();
    paletteMocks.sessions = Array.from({ length: 212 }, (_, index) =>
      paletteSession({
        id: `s-${index}`,
        name: `Session ${index}`,
        ...(index === 211 ? { badge: "running", updated_at: "2020-01-01T00:00:00Z" } : {}),
      })
    );
    renderPalette();
    const input = await pushSessionsView(user);
    expect(screen.getAllByTestId(/^os-palette-session-view-/)).toHaveLength(100);
    expect(screen.getAllByTestId(/^os-palette-session-view-/)[0]).toHaveAttribute(
      "data-testid",
      "os-palette-session-view-s-211"
    );
    expect(paletteMocks.sessionsFilters).toHaveBeenLastCalledWith(
      expect.objectContaining({ sort: "navigator", limit: 100 })
    );
    expect(screen.getByTestId("os-palette-session-filter-all")).toHaveTextContent(/All\s*212/);
    expect(screen.getByText("100 sessions loaded.")).toBeInTheDocument();
    await user.click(screen.getByTestId("os-palette-sessions-load-more"));
    expect(paletteMocks.nextCatalogPage).toHaveBeenCalledTimes(1);
    await user.click(input);
    await user.paste("Session 211");
    await waitFor(() =>
      expect(paletteMocks.searches).toHaveBeenLastCalledWith(
        expect.objectContaining({ text: "Session 211" })
      )
    );
    expect(screen.getAllByTestId(/^os-palette-session-view-/)).toEqual([
      screen.getByTestId("os-palette-session-view-s-211"),
    ]);
  });

  it("Should show session rows' shape, not a sentence, while the first Sessions read is out", async () => {
    const user = userEvent.setup();
    paletteMocks.sessions = [];
    paletteMocks.sessionsLoading = true;
    renderPalette();
    await pushSessionsView(user);

    const region = screen.getByText("Loading sessions").closest('[role="status"]');
    expect(region).not.toBeNull();
    expect(screen.queryByText("Loading sessions…")).not.toBeInTheDocument();
  });

  it("Should gate every domain read by the daemon query bounds [UT-110, UT-111]", () => {
    expect(isPaletteDomainSearchEnabled(true, "ab", TEST_WEIGHTS)).toBe(true);
    expect(isPaletteDomainSearchEnabled(true, "a", TEST_WEIGHTS)).toBe(false);
    expect(
      isPaletteDomainSearchEnabled(
        true,
        "x".repeat(TEST_WEIGHTS.max_query_length + 1),
        TEST_WEIGHTS
      )
    ).toBe(false);
    expect(isPaletteDomainSearchEnabled(false, "ab", TEST_WEIGHTS)).toBe(false);
  });

  it("Should project Vault names and metadata without any secret value [UT-112]", () => {
    type HasValue = "value" extends keyof ReturnType<typeof projectVaultRows>[number]
      ? true
      : false;
    const hasValue: HasValue = false;
    const rows = projectVaultRows(
      [
        {
          ref: "vault:providers/codex/api_key",
          namespace: "providers",
          kind: "api_key",
          present: true,
          created_at: "2026-08-19T12:00:00Z",
          updated_at: "2026-08-19T12:00:00Z",
          value: "must-never-cross-the-projection",
        } as never,
      ],
      { kind: "project", workspaceId: "ws-a" },
      new Map(),
      "en"
    );

    expect(hasValue).toBe(false);
    expect(rows).toEqual([
      expect.objectContaining({ label: "api_key", namespace: "providers", kind: "api_key" }),
    ]);
    expect(rows[0]).not.toHaveProperty("value");
  });

  it("Should render a prepared domain section's cap, overflow, error, and labels [UT-113, UT-115, UT-116]", () => {
    paletteMocks.domainSections = [
      {
        title: "Loops",
        rows: Array.from({ length: TEST_WEIGHTS.entity_section_visible_cap }, (_, index) => ({
          key: `loop:${index}`,
          label: `Loop ${index}`,
          workspaceLabel: "Alpha",
          app: "loops" as const,
          route: { pathname: "/loops", search: { q: `Loop ${index}` } },
        })),
        total: TEST_WEIGHTS.entity_section_visible_cap + 4,
        loading: false,
        error: null,
      },
      {
        title: "Jobs",
        rows: [],
        total: 0,
        loading: false,
        error: "Jobs: transport offline",
      },
    ];
    renderPalette();

    expect(screen.getAllByTestId(/^os-palette-domain-row-loop:/)).toHaveLength(
      TEST_WEIGHTS.entity_section_visible_cap
    );
    expect(
      screen.getByText(
        `${TEST_WEIGHTS.entity_section_visible_cap} of ${TEST_WEIGHTS.entity_section_visible_cap + 4} shown`
      )
    ).toBeInTheDocument();
    expect(screen.getByTestId("os-palette-domain-error-jobs")).toHaveTextContent(
      "Jobs: transport offline"
    );
    for (const row of screen.getAllByTestId(/^os-palette-domain-row-loop:/)) {
      expect(within(row).getByText("Alpha")).toBeInTheDocument();
    }
  });

  it("Should keep a worktree owner tag under every profile lens", () => {
    paletteMocks.domainSections = [
      {
        title: "Worktrees",
        rows: [
          {
            key: "worktree:agent-comms",
            label: "agent-comms",
            detail: "agent-comms",
            status: "ready",
            owner: {
              id: "00000000000000000000000000",
              name: "default",
              color: "#8E8EB5",
              icon: "circle",
              emoji: null,
              archived: false,
            },
            app: "dashboard",
            route: { pathname: "/", search: {} },
          },
        ],
        total: 1,
        loading: false,
        error: null,
      },
    ];

    renderPalette();

    const row = screen.getByTestId("os-palette-domain-row-worktree:agent-comms");
    expect(within(row).getByTestId("profile-owner-tag")).toHaveTextContent("default");
  });

  it("Should keep matching commands and settings destinations in separate groups [UT-117]", async () => {
    const user = userEvent.setup();
    paletteMocks.rankSignals = TEST_RANK_SIGNALS;
    paletteMocks.domainSections = [
      {
        title: "Settings",
        rows: [
          {
            key: "settings:shortcuts",
            label: "Keyboard shortcuts",
            app: "settings",
            route: { pathname: "/settings/shortcuts", search: {} },
          },
        ],
        total: 1,
        loading: false,
        error: null,
      },
    ];
    const shortcut = paletteCommand({
      ...PALETTE_REGISTRY.commands[0],
      id: "cheatsheet.shortcuts",
      title: "Keyboard shortcuts",
      section: "Commands",
    });
    const registry = {
      ...PALETTE_REGISTRY,
      commands: [...PALETTE_REGISTRY.commands, shortcut],
      byId: new Map([...PALETTE_REGISTRY.byId, [shortcut.id, shortcut]]),
    };
    render(
      <CmdPaletteRegistryProvider registry={registry}>
        <OsCommandPalette open dispatch={paletteDispatch} onOpenChange={vi.fn()} />
      </CmdPaletteRegistryProvider>
    );

    await user.type(
      screen.getByPlaceholderText("Search apps, sessions, messages, and actions…"),
      "shortcuts"
    );
    expect(screen.getByTestId("os-palette-section-commands")).toBeInTheDocument();
    expect(screen.getByTestId("os-palette-domain-settings")).toBeInTheDocument();
  });

  it("Should render and accept a casing-preserving ghost only at the input end [UT-118, UT-119]", async () => {
    const user = userEvent.setup();
    paletteMocks.rankSignals = TEST_RANK_SIGNALS;
    renderPalette();
    const input = screen.getByPlaceholderText(
      "Search apps, sessions, messages, and actions…"
    ) as HTMLInputElement;

    await user.type(input, "Ne");
    expect(screen.getByTestId("os-palette-ghost")).toHaveTextContent("w tab");
    await user.keyboard("{ArrowRight}");
    expect(input).toHaveValue("New tab");

    await user.clear(input);
    await user.type(input, "Ne");
    input.setSelectionRange(1, 1);
    await user.keyboard("{ArrowRight}");
    expect(input).toHaveValue("Ne");
  });
});

describe("palette execution surfaces", () => {
  function renderExecutionPalette(onOpenChange = vi.fn()) {
    // A fresh element per pass: re-rendering the identical element lets React
    // bail out, and these cases are about the palette reacting to a catalog that
    // moved underneath it.
    const tree = () => (
      <ExecutionHarness>
        <OsCommandPalette open dispatch={paletteDispatch} onOpenChange={onOpenChange} />
      </ExecutionHarness>
    );
    const result = render(tree());
    return { ...result, onOpenChange, refresh: () => result.rerender(tree()) };
  }

  /** The root offers a session only for a text. */
  async function searchExecutionPalette(user: ReturnType<typeof userEvent.setup>, text: string) {
    paletteMocks.rankSignals = TEST_RANK_SIGNALS;
    const rendered = renderExecutionPalette();
    await user.type(
      screen.getByPlaceholderText("Search apps, sessions, messages, and actions…"),
      text
    );
    return rendered;
  }

  beforeEach(() => {
    resetPaletteHarness();
    paletteMocks.desktop = desktopFixture({}, null);
  });

  afterEach(async () => {
    cleanup();
    await act(async () => {
      resetPaletteExecutionEntry();
      cmdPaletteExecutionStore.trigger.pendingSettled({ commandId: CAPTURE_COMMAND.id });
    });
  });

  it("Should keep an approval dialog open when denying fails", async () => {
    const user = userEvent.setup();
    const getApproval = vi
      .spyOn(cmdPaletteAPI, "getPendingToolApproval")
      .mockResolvedValue({ approval_status: "pending" });
    const resolveApproval = vi
      .spyOn(cmdPaletteAPI, "resolvePendingToolApproval")
      .mockRejectedValue(new Error("Decision unavailable"));
    const onOpenChange = vi.fn();
    requestPaletteApproval(CAPTURE_COMMAND, { id: "apr_editorial", profile: "editorial" });
    try {
      render(
        <PaletteHarness>
          <OsCommandPalette open dispatch={paletteDispatch} onOpenChange={onOpenChange} />
        </PaletteHarness>
      );
      await waitFor(() => expect(screen.getByRole("button", { name: "Deny" })).toBeEnabled());

      await user.click(screen.getByRole("button", { name: "Deny" }));

      expect(await screen.findByText("Decision unavailable")).toBeInTheDocument();
      expect(onOpenChange).not.toHaveBeenCalledWith(false, expect.anything());
      expect(onOpenChange).not.toHaveBeenCalledWith(false);
      expect(screen.getByRole("dialog", { name: CAPTURE_COMMAND.title })).toBeInTheDocument();
    } finally {
      getApproval.mockRestore();
      resolveApproval.mockRestore();
    }
  });

  it.each([false, true])(
    "Should retain a row and its actions when ranking arrives in the same batch %s",
    batchRanking => {
      let registry: PaletteRegistry = { ...EXECUTION_REGISTRY, commands: [], byId: new Map() };
      const { result, rerender } = renderHook(
        () => useOsPaletteSurface({ open: true, onOpenChange: vi.fn(), dispatch: paletteDispatch }),
        {
          wrapper: ({ children }: { children: ReactNode }) => (
            <CmdPaletteRegistryProvider registry={registry}>{children}</CmdPaletteRegistryProvider>
          ),
        }
      );
      expect(result.current.selected).toBe("");
      registry = EXECUTION_REGISTRY;
      rerender();
      const selected = result.current.selected;
      expect(selected).not.toBe("");
      expect(selected).not.toBe("settings.layouts");
      act(() => {
        result.current.execution.setPanelOpen(true);
        if (batchRanking) {
          paletteMocks.rankSignals = { ...TEST_RANK_SIGNALS, pins: ["settings.layouts"] };
          rerender();
        }
      });
      expect(result.current.execution.panel.open).toBe(true);
      paletteMocks.rankSignals = { ...TEST_RANK_SIGNALS, pins: ["settings.layouts"] };
      rerender();
      expect(result.current.values[0]).toBe("settings.layouts");
      expect(result.current.selected).toBe(selected);
      expect(result.current.execution.panel.open).toBe(true);
    }
  );

  it("Should keep an untouched highlight on the top row while ranking arrives", () => {
    const { result, rerender } = renderHook(
      () => useOsPaletteSurface({ open: true, onOpenChange: vi.fn(), dispatch: paletteDispatch }),
      {
        wrapper: ({ children }: { children: ReactNode }) => (
          <CmdPaletteRegistryProvider registry={EXECUTION_REGISTRY}>
            {children}
          </CmdPaletteRegistryProvider>
        ),
      }
    );
    expect(result.current.selected).toBe(result.current.values[0]);
    // Recents and pins land after the palette opens and reorder the list; an
    // automatic highlight left on the old first row would now sit off-screen.
    paletteMocks.rankSignals = { ...TEST_RANK_SIGNALS, pins: ["settings.layouts"] };
    rerender();
    expect(result.current.values[0]).toBe("settings.layouts");
    expect(result.current.selected).toBe("settings.layouts");
  });

  it("Should start at the top result when the palette opens or the query changes", () => {
    const { result, rerender } = renderHook(
      ({ open }: { open: boolean }) =>
        useOsPaletteSurface({ open, onOpenChange: vi.fn(), dispatch: paletteDispatch }),
      {
        initialProps: { open: false },
        wrapper: ({ children }: { children: ReactNode }) => (
          <CmdPaletteRegistryProvider registry={EXECUTION_REGISTRY}>
            {children}
          </CmdPaletteRegistryProvider>
        ),
      }
    );
    // A row picked while the overlay is closed must not survive into the next open.
    const stale = result.current.values.at(-1) ?? "";
    expect(stale).not.toBe(result.current.values[0]);
    act(() => result.current.onSelectionChange(stale));
    expect(result.current.selected).toBe(stale);
    rerender({ open: true });
    expect(result.current.selected).toBe(result.current.values[0]);

    // A new query re-ranks the list, so the highlight moves to its top result.
    act(() => result.current.onSelectionChange(stale));
    act(() => result.current.root.setQuery("capture"));
    expect(result.current.selected).not.toBe("");
    expect(result.current.selected).toBe(result.current.values[0]);
  });

  it("Should toggle the action panel on the selected row, filter it, and close it [UT-125]", async () => {
    const user = userEvent.setup();
    renderExecutionPalette();

    await user.keyboard("{Meta>}k{/Meta}");
    const panel = await screen.findByTestId("os-palette-action-panel");
    expect(within(panel).getByTestId("os-palette-action-primary.run")).toHaveTextContent(
      "Command palette"
    );
    expect(within(panel).getByTestId("os-palette-action-meta.pin")).toHaveTextContent("Pin");

    await user.type(screen.getByPlaceholderText("Filter actions…"), "pin");
    expect(within(panel).getByTestId("os-palette-action-meta.pin")).toBeInTheDocument();
    expect(within(panel).queryByTestId("os-palette-action-primary.run")).not.toBeInTheDocument();

    await user.clear(screen.getByPlaceholderText("Filter actions…"));
    await user.type(screen.getByPlaceholderText("Filter actions…"), "xyz");
    expect(screen.getByTestId("os-palette-action-empty")).toHaveTextContent("No actions match");
    expect(screen.getByTestId("os-palette-action-panel")).toBeInTheDocument();

    await user.keyboard("{Meta>}k{/Meta}");
    await waitFor(() =>
      expect(screen.queryByTestId("os-palette-action-panel")).not.toBeInTheDocument()
    );
  });

  it("Should render a command's alias beside its title [UT-149]", () => {
    // The alias is the operator's own word for the command, so the row shows it
    // where they will look for it rather than hiding it behind a search match.
    renderExecutionPalette();

    expect(screen.getByTestId("os-palette-command-ext.notes.capture")).toHaveTextContent(
      "Capture note (cap)"
    );
  });

  it("Should pin through the seam and deep-link alias and shortcut to the settings table [UT-126]", async () => {
    const user = userEvent.setup();
    renderExecutionPalette();
    await user.keyboard("{Meta>}k{/Meta}");
    await screen.findByTestId("os-palette-action-panel");
    await user.click(screen.getByTestId("os-palette-action-meta.pin"));
    expect(paletteDispatch.setPinned).toHaveBeenCalledWith(
      expect.objectContaining({ id: "palette.open" }),
      true
    );

    await user.keyboard("{Meta>}k{/Meta}");
    await screen.findByTestId("os-palette-action-panel");
    await user.click(screen.getByTestId("os-palette-action-meta.alias"));
    // The deep link carries the command, so the whole-registry table lands on
    // that row instead of on a list the operator has to search again.
    expect(paletteMocks.coordinator.userOpen).toHaveBeenCalledWith({
      app: "settings",
      route: { pathname: "/settings/shortcuts", search: { command: "palette.open" } },
    });

    await user.keyboard("{Meta>}k{/Meta}");
    await screen.findByTestId("os-palette-action-panel");
    await user.click(screen.getByTestId("os-palette-action-meta.shortcut"));
    expect(paletteMocks.coordinator.userOpen).toHaveBeenLastCalledWith({
      app: "settings",
      route: { pathname: "/settings/shortcuts", search: { command: "palette.open" } },
    });
  });

  it("Should list only meta-actions plus the verbatim reason on an unavailable row [UT-128]", async () => {
    renderExecutionPalette();
    const row = screen.getByTestId("os-palette-command-ext.notes.recent");
    expect(row).not.toHaveAttribute("aria-disabled", "true");
    expect(row).toHaveAccessibleName(/Recent notes/);
    expect(row).not.toHaveAccessibleName(/extension notes is unhealthy \(crash loop\)/);
    expect(row).toHaveAccessibleDescription("extension notes is unhealthy (crash loop)");

    // The unavailable primary action does not disable the composite option:
    // after filtering, Home reaches it through cmdk's keyboard model, then
    // Enter reaches the one dispatch seam that refuses the run with the
    // runtime's reason.
    const input = screen.getByPlaceholderText("Search apps, sessions, messages, and actions…");
    await act(async () => fireEvent.change(input, { target: { value: "Recent notes" } }));
    await act(async () => fireEvent.keyDown(input, { key: "Home", code: "Home" }));
    expect(row).toHaveAttribute("data-selected", "true");
    await act(async () => fireEvent.keyDown(input, { key: "Enter", code: "Enter" }));
    await waitFor(() =>
      expect(paletteDispatch.run).toHaveBeenCalledWith(
        expect.objectContaining({ id: "ext.notes.recent", available: false }),
        { query: "Recent notes" }
      )
    );
    expect(row).toBeInTheDocument();
    await act(async () => fireEvent.keyDown(input, { key: "k", code: "KeyK", metaKey: true }));
    const panel = await screen.findByTestId("os-palette-action-panel");

    expect(within(panel).queryByTestId("os-palette-action-primary.run")).not.toBeInTheDocument();
    expect(within(panel).getByTestId("os-palette-action-meta.pin")).toBeInTheDocument();
    expect(within(panel).getByTestId("os-palette-action-reason")).toHaveTextContent(
      "extension notes is unhealthy (crash loop)"
    );
  });

  it("Should close the panel and fire nothing when its row leaves the list [UT-127]", async () => {
    const user = userEvent.setup();
    paletteMocks.sessions = [
      paletteSession({ id: "session:one", name: "Refactor session store" }),
      paletteSession({ id: "session:two", name: "Fix payment retries" }),
    ];
    const { refresh } = await searchExecutionPalette(user, "claude");

    await user.hover(await screen.findByTestId("os-palette-session-session:one"));
    await user.keyboard("{Meta>}k{/Meta}");
    expect(await screen.findByTestId("os-palette-action-session.land")).toBeInTheDocument();

    paletteMocks.sessions = [paletteSession({ id: "session:two", name: "Fix payment retries" })];
    refresh();

    await waitFor(() =>
      expect(screen.queryByTestId("os-palette-action-panel")).not.toBeInTheDocument()
    );
    expect(paletteMocks.jumpToSession).not.toHaveBeenCalled();
    expect(screen.getByTestId("os-palette-session-session:two")).toHaveAttribute(
      "data-selected",
      "true"
    );
  });

  it("Should enter argument mode, traverse fields and run once every required argument is filled [UT-120, UT-122]", async () => {
    const user = userEvent.setup();
    requestPaletteArgs(CAPTURE_COMMAND);
    renderExecutionPalette();

    expect(screen.getByTestId("os-palette-args")).toHaveTextContent("Capture note");
    expect(screen.getByTestId("os-palette-arg-title")).toHaveValue("");
    expect(screen.getByTestId("os-palette-arg-title")).toHaveAttribute("placeholder", "Note title");
    expect(
      screen.queryByPlaceholderText("Search apps, sessions, messages, and actions…")
    ).toBeNull();

    await user.type(screen.getByTestId("os-palette-arg-title"), "Standup follow-ups");
    await user.tab();
    expect(screen.getByTestId("os-palette-arg-tag")).toHaveFocus();
    await user.keyboard("inbox");
    // ⏎ with the option list open picks the highlighted option; the next one
    // submits the bar.
    await user.keyboard("{Enter}");
    await user.keyboard("{Enter}");

    expect(paletteDispatch.run).toHaveBeenCalledWith(
      expect.objectContaining({ id: "ext.notes.capture" }),
      { args: { title: "Standup follow-ups", tag: "inbox" } }
    );
  });

  it("Should block on the empty required field and restore search on Escape [UT-121]", async () => {
    const user = userEvent.setup();
    requestPaletteArgs(CAPTURE_COMMAND);
    renderExecutionPalette();

    const footer = screen.getByTestId("os-palette-footer");
    expect(footer).toHaveTextContent("run");
    expect(footer).toHaveTextContent("back");
    expect(footer).not.toHaveTextContent("close");
    await user.click(screen.getByTestId("os-palette-arg-title"));
    await user.keyboard("{Enter}");
    expect(screen.getByTestId("os-palette-arg-error-title")).toHaveTextContent("required");
    expect(screen.getByTestId("os-palette-arg-title")).toHaveFocus();
    expect(paletteDispatch.run).not.toHaveBeenCalled();

    await user.type(screen.getByTestId("os-palette-arg-title"), "Standup");
    await user.keyboard("{Escape}");
    expect(screen.queryByTestId("os-palette-args")).toBeNull();
    expect(
      screen.getByPlaceholderText("Search apps, sessions, messages, and actions…")
    ).toBeInTheDocument();

    // Re-entering starts clean: the discarded value never comes back.
    await act(async () => requestPaletteArgs(CAPTURE_COMMAND));
    await waitFor(() => expect(screen.getByTestId("os-palette-arg-title")).toHaveValue(""));
  });

  it("Should type-to-filter a dropdown argument [UT-120]", async () => {
    const user = userEvent.setup();
    requestPaletteArgs(CAPTURE_COMMAND);
    renderExecutionPalette();

    await user.click(screen.getByTestId("os-palette-arg-tag"));
    const options = screen.getByTestId("os-palette-arg-options-tag");
    expect(
      within(options)
        .getAllByRole("option")
        .map(node => node.textContent)
    ).toEqual(["inbox", "idea"]);
    await user.keyboard("in");
    expect(
      within(screen.getByTestId("os-palette-arg-options-tag"))
        .getAllByRole("option")
        .map(node => node.textContent)
    ).toEqual(["inbox"]);
  });

  it("Should keep dropdown options out of the Tab order while the field owns focus [UT-120]", async () => {
    const user = userEvent.setup();
    requestPaletteArgs(CAPTURE_COMMAND);
    renderExecutionPalette();

    const field = screen.getByTestId("os-palette-arg-tag");
    await user.click(field);
    for (const option of within(screen.getByTestId("os-palette-arg-options-tag")).getAllByRole(
      "option"
    )) {
      expect(option).toHaveAttribute("tabindex", "-1");
    }
    // ⇥ leaves the field entirely rather than stepping into its own option list;
    // options are reached with the arrows through aria-activedescendant.
    await user.tab();
    expect(field).not.toHaveFocus();
    expect(document.activeElement).not.toHaveAttribute("role", "option");
  });

  it("Should let Escape reach the argument step even with a dropdown open [UT-121]", async () => {
    const user = userEvent.setup();
    requestPaletteArgs(CAPTURE_COMMAND);
    const { onOpenChange } = renderExecutionPalette();

    await user.type(screen.getByTestId("os-palette-arg-title"), "Standup follow-ups");
    await user.click(screen.getByTestId("os-palette-arg-tag"));
    expect(screen.getByTestId("os-palette-arg-options-tag")).toBeInTheDocument();

    // The open list is not a rung of the ladder: one Escape leaves argument mode
    // outright and discards what was typed, rather than only dismissing options.
    await user.keyboard("{Escape}");
    expect(screen.queryByTestId("os-palette-args")).toBeNull();
    expect(
      screen.getByPlaceholderText("Search apps, sessions, messages, and actions…")
    ).toBeInTheDocument();
    expect(onOpenChange).not.toHaveBeenCalledWith(false);
    expect(paletteDispatch.run).not.toHaveBeenCalled();
  });

  it("Should render the declared confirmation with Cancel focused and Esc backing out [UT-123]", async () => {
    const user = userEvent.setup();
    requestPaletteConfirmation(PURGE_COMMAND, {});
    renderExecutionPalette();

    expect(screen.getByTestId("os-palette-confirmation")).toHaveTextContent(
      "Purge archived notes?"
    );
    expect(screen.getByTestId("os-palette-confirmation")).toHaveTextContent(
      "Permanently deletes every archived note in this workspace."
    );
    await waitFor(() => expect(screen.getByTestId("os-palette-confirm-cancel")).toHaveFocus());
    expect(screen.getByTestId("os-palette-confirm-accept")).toHaveTextContent("Purge");

    await user.keyboard("{Escape}");
    expect(screen.queryByTestId("os-palette-confirmation")).toBeNull();
    expect(paletteDispatch.run).not.toHaveBeenCalled();
  });

  it("Should absorb the triggering keystroke instead of confirming with it [UT-124]", async () => {
    const user = userEvent.setup();
    renderExecutionPalette();
    await user.hover(screen.getByTestId("os-palette-command-ext.notes.purge"));
    await user.keyboard("{Enter}");
    expect(await screen.findByTestId("os-palette-confirmation")).toBeInTheDocument();
    expect(paletteDispatch.run).toHaveBeenCalledWith(
      expect.objectContaining({ id: "ext.notes.purge" }),
      expect.not.objectContaining({ confirmed: true })
    );
    await waitFor(() => expect(screen.getByTestId("os-palette-confirm-cancel")).toHaveFocus());
    // The Enter that opened the step must not also dismiss or confirm it.
    expect(screen.getByTestId("os-palette-confirmation")).toBeInTheDocument();

    await user.keyboard("{Enter}");
    expect(paletteDispatch.run).not.toHaveBeenCalledWith(
      expect.anything(),
      expect.objectContaining({ confirmed: true })
    );
    expect(screen.queryByTestId("os-palette-confirmation")).toBeNull();
  });

  it("Should confirm only through a deliberate activation of the confirm control [UT-124]", async () => {
    const user = userEvent.setup();
    requestPaletteConfirmation(PURGE_COMMAND, { scope: "workspace" });
    renderExecutionPalette();

    await user.click(screen.getByTestId("os-palette-confirm-accept"));
    expect(paletteDispatch.run).toHaveBeenCalledWith(
      expect.objectContaining({ id: "ext.notes.purge" }),
      { args: { scope: "workspace" }, confirmed: true }
    );
  });

  it("Should show the honest message instead of executing when the target changed [UT-124]", async () => {
    const user = userEvent.setup();
    // The command the operator triggered is no longer the command the catalog
    // carries — the confirmation must not run against the difference.
    requestPaletteConfirmation(
      paletteCommand({ ...UNHEALTHY_COMMAND, confirmation: PURGE_COMMAND.confirmation }),
      {}
    );
    renderExecutionPalette();

    expect(screen.getByTestId("os-palette-confirm-invalid")).toHaveTextContent(
      "extension notes is unhealthy (crash loop)"
    );
    expect(screen.queryByTestId("os-palette-confirm-accept")).toBeNull();
    await user.click(screen.getByTestId("os-palette-confirm-cancel"));
    expect(paletteDispatch.run).not.toHaveBeenCalled();
  });

  it("Should close on a synchronous command and stay open while one is pending [UT-159]", async () => {
    const user = userEvent.setup();
    const { onOpenChange, refresh } = renderExecutionPalette();

    await user.click(screen.getByTestId("os-palette-command-settings.layouts"));
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false));

    await act(async () => {
      cmdPaletteExecutionStore.trigger.pendingStarted({
        pending: { commandId: CAPTURE_COMMAND.id, title: CAPTURE_COMMAND.title },
      });
    });
    refresh();
    const row = screen.getByTestId("os-palette-command-ext.notes.capture");
    expect(row).toHaveAttribute("aria-busy", "true");
    expect(within(row).getByTestId("os-palette-pending-ext.notes.capture")).toHaveTextContent(
      "Running…"
    );
  });

  it("Should name the workspace a session landing switched to [UT-159]", async () => {
    const user = userEvent.setup();
    paletteMocks.sessions = [
      paletteSession({
        id: "session:foreign",
        name: "Fix payment retries",
        workspace_id: "workspace:beta",
      }),
    ];
    await searchExecutionPalette(user, "payment");

    await user.click(await screen.findByTestId("os-palette-session-session:foreign"));
    expect(paletteMocks.notifyUser).toHaveBeenCalledWith({
      message: "Switched to Beta to open Fix payment retries",
      tone: "info",
      retryable: false,
    });
    expect(paletteMocks.jumpToSession).toHaveBeenCalledWith({
      sessionId: "session:foreign",
      agentName: "claude",
      workspaceId: "workspace:beta",
    });
  });

  it("Should open another project's session in place under All projects without a switch", async () => {
    const user = userEvent.setup();
    paletteMocks.scope = "global";
    paletteMocks.sessions = [
      paletteSession({
        id: "session:foreign",
        name: "Fix payment retries",
        workspace_id: "workspace:beta",
      }),
    ];
    await searchExecutionPalette(user, "payment");

    await user.click(await screen.findByTestId("os-palette-session-session:foreign"));
    expect(paletteMocks.notifyUser).not.toHaveBeenCalledWith(
      expect.objectContaining({ message: expect.stringContaining("Switched to") })
    );
    expect(paletteMocks.jumpToSession).toHaveBeenCalledWith({
      sessionId: "session:foreign",
      agentName: "claude",
      workspaceId: "workspace:beta",
    });
  });

  it("Should not announce a switch for a landing inside the current workspace [UT-159]", async () => {
    const user = userEvent.setup();
    paletteMocks.sessions = [
      paletteSession({ id: "session:local", name: "Refactor session store" }),
    ];
    await searchExecutionPalette(user, "refactor");

    await user.click(await screen.findByTestId("os-palette-session-session:local"));
    expect(paletteMocks.notifyUser).not.toHaveBeenCalled();
    expect(paletteMocks.jumpToSession).toHaveBeenCalledOnce();
  });

  it("Should climb the Escape ladder panel first, then the step, then the palette [ladder]", async () => {
    const user = userEvent.setup();
    const { onOpenChange } = renderExecutionPalette();

    await user.keyboard("{Meta>}k{/Meta}");
    await screen.findByTestId("os-palette-action-panel");
    await user.keyboard("{Escape}");
    await waitFor(() =>
      expect(screen.queryByTestId("os-palette-action-panel")).not.toBeInTheDocument()
    );
    expect(onOpenChange).not.toHaveBeenCalledWith(false);

    await act(async () => requestPaletteArgs(CAPTURE_COMMAND));
    await waitFor(() => expect(screen.getByTestId("os-palette-args")).toBeInTheDocument());
    await user.keyboard("{Escape}");
    expect(screen.queryByTestId("os-palette-args")).toBeNull();
    expect(onOpenChange).not.toHaveBeenCalledWith(false);

    await user.keyboard("{Escape}");
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });
});
