import * as m from "@compozy/i18n/messages/mobile_list";
import * as shell from "@compozy/i18n/messages/mobile_shell";
import { useLocale } from "@compozy/i18n/react";
import type { Meta, StoryObj } from "@storybook/react-native";
import { useState } from "react";
import { View } from "react-native";

import { SearchField } from "@/components/ui";
import { fixtureAlwaysOnSessions } from "@/data/fixture-always-on";
import { fixtureLabelCatalog } from "@/data/fixture-session-details";
import {
  fixtureHomeSessions,
  fixtureLabels,
  fixtureManySessions,
  fixturePullRequest,
  fixtureQuestion,
  fixtureSessionSummary,
  fixtureStudioSessions,
} from "@/data/fixture-sessions";
import { FIXTURE_NOW, fixtureComputersByStatus, minutesAgo } from "@/data/fixtures";
import type { SessionSummary } from "@/data/sessions";
import { TabScreenFrame } from "@/gallery/screen-frames";

import { filterGroups } from "./session-filter-options";
import {
  ALL_PROFILES,
  NO_FILTER,
  filteredComputers,
  matchFilter,
  toggleFilter,
  type SessionListFilter,
} from "./session-list-filter";
import { CHILD_LIMIT, DEFAULT_FOLDS, foldsAt, toggleFold } from "./session-list-items";
import type { ComputerSessions } from "./session-list-model";
import { viewChoices } from "./session-sections";
import { DEFAULT_VIEW, type SessionView } from "./session-view";
import { SessionsHeaderActions } from "./sessions-header-actions";
import { SessionsList, type SessionsListProps } from "./sessions-list";

const noop = () => undefined;

const studio: ComputerSessions = {
  computer: fixtureComputersByStatus.online,
  sessions: fixtureStudioSessions,
  live: true,
  loaded: true,
  nextCursor: null,
  labelCatalog: fixtureLabelCatalog,
};
const home: ComputerSessions = {
  computer: fixtureComputersByStatus.offline,
  sessions: fixtureHomeSessions,
  live: false,
  loaded: true,
  nextCursor: null,
};

const ready = (...computers: ComputerSessions[]) => ({ status: "ready" as const, computers });
const onComputer = ({ computer }: ComputerSessions): SessionListFilter =>
  toggleFilter(NO_FILTER, "computer", computer.computer.id);

/** Needs you, Working, and Recent of every computer. */
const STATUS_VIEW: SessionView = { ...DEFAULT_VIEW, groupBy: "status", computers: "together" };

/** The fixture sessions with a change to one of them. */
const studioWith = (id: string, change: Partial<SessionSummary>): ComputerSessions => ({
  ...studio,
  sessions: fixtureStudioSessions.map(session =>
    session.id === id ? { ...session, ...change } : session
  ),
});

const withAgents: ComputerSessions = {
  ...studio,
  sessions: [...fixtureAlwaysOnSessions, ...fixtureStudioSessions],
};
const studioVersion = (version: string): ComputerSessions => ({
  ...withAgents,
  computer: {
    ...studio.computer,
    computer: { ...studio.computer.computer, version },
  },
});
const PLATFORM_GROUP = `${studio.computer.computer.id}/project:is:platform`;

const REPLAY = `${studio.computer.computer.id}:ses_replay`;

const LONG_TITLE =
  "Compare the settlement totals of every Mexico partner with the archive and explain each gap";

const longSession = (id: string, change: Partial<SessionSummary>) =>
  fixtureSessionSummary({
    id,
    name: LONG_TITLE,
    agent_name: "regional-settlement-investigator",
    workspace_id: "ws_long",
    workspace_name: "partner-settlement-reconciliation-service",
    updated_at: minutesAgo(125),
    ...change,
  });

/** The view, the filter, the search, and the folds change in the gallery. */
function SessionsScreen(initial: SessionsListProps) {
  const locale = useLocale();
  const { state } = initial;
  const [filter, setFilter] = useState(initial.filter ?? NO_FILTER);
  const [search, setSearch] = useState(initial.search ?? "");
  const [view, setView] = useState(initial.view ?? DEFAULT_VIEW);
  const [shelf, setShelf] = useState(initial.shelf ?? false);
  const [folds, setFolds] = useState(initial.folds ?? foldsAt(view.folds));
  const computers = state.status === "ready" ? state.computers : [];
  const blocked =
    initial.blockedComputer?.computer.id === filter.facets.computer?.values[0]
      ? initial.blockedComputer
      : undefined;
  return (
    <TabScreenFrame
      title={shell.mobile_shell_sessions({}, { locale })}
      tab="sessions"
      actions={
        <SessionsHeaderActions
          ready={computers.length > 0}
          groups={filterGroups(computers, filter, locale, blocked)}
          filter={filter}
          onFilterChange={setFilter}
          view={view}
          choices={viewChoices(filteredComputers(computers, filter), locale)}
          onViewChange={change => {
            setView({ ...view, ...change });
            if (change.folds) setFolds(foldsAt(change.folds));
          }}
          shelf={shelf}
          onShelfChange={setShelf}
          onNewSession={noop}
        />
      }
    >
      {/* Stands in for the search field of the native header. */}
      <View className="px-4 pb-1">
        <SearchField
          value={search}
          onChangeText={setSearch}
          onClear={() => setSearch("")}
          placeholder={m.mobile_list_search_sessions({}, { locale })}
        />
      </View>
      <SessionsList
        {...initial}
        blockedComputer={blocked}
        filter={filter}
        search={search}
        view={view}
        folds={folds}
        shelf={shelf}
        onShelfChange={setShelf}
        onFilterChange={setFilter}
        onFoldsChange={setFolds}
      />
    </TabScreenFrame>
  );
}

const meta = {
  title: "Screens/Sessions",
  component: SessionsList,
  args: {
    state: ready(studio, home),
    now: FIXTURE_NOW,
    onRefresh: noop,
    onOpen: noop,
    onMenu: noop,
    onAction: noop,
    onNewSession: noop,
    onShowComputers: noop,
  },
  parameters: { gallery: "screen" },
  render: args => <SessionsScreen {...args} />,
} satisfies Meta<typeof SessionsList>;

export default meta;
type Story = StoryObj<typeof meta>;

/** The default view: the projects of each computer, the newest session first, threads folded. */
export const TwoComputers: Story = {};

export const OneComputer: Story = { args: { state: ready(studio) } };

/** The sessions that need the user first, from every computer. */
export const ByStatus: Story = { args: { view: STATUS_VIEW } };

/** A session with two labels of the group shows under each one. */
export const ByLabel: Story = {
  args: { state: ready(studio), view: { ...DEFAULT_VIEW, labelGroup: "multiple:area" } },
};

export const WithoutGroups: Story = {
  args: { view: { ...DEFAULT_VIEW, groupBy: "none", computers: "together" } },
};

/** Each folded group keeps its count and its strongest state. */
export const EveryGroupFolded: Story = {
  args: { view: { ...DEFAULT_VIEW, folds: "collapsed" } },
};

export const EveryThreadOpen: Story = { args: { view: { ...DEFAULT_VIEW, folds: "expanded" } } };

export const Pinned: Story = {
  args: { state: ready(studioWith("ses_checkout", { pinned_at: minutesAgo(60) }), home) },
};

/** The folded parent takes the state of the child, and its place under "Needs you". */
export const FoldedChildNeedsYou: Story = {
  args: {
    state: ready(
      studioWith("ses_replay_early", {
        badge: "waiting-for-input",
        turn_running: true,
        pending_interactions: [{ ...fixtureQuestion, session_id: "ses_replay_early" }],
      })
    ),
    view: STATUS_VIEW,
  },
};

/** The first six children, then "Show more". */
export const ManyChildren: Story = {
  args: {
    folds: toggleFold(DEFAULT_FOLDS, REPLAY, false),
    state: ready({
      ...studio,
      sessions: [
        ...fixtureStudioSessions,
        ...Array.from({ length: CHILD_LIMIT }, (_, index) =>
          fixtureSessionSummary({
            id: `ses_replay_part_${index}`,
            name: `Replay partition ${index + 1}`,
            agent_name: "worker",
            badge: "done",
            tree_parent_session_id: "ses_replay",
            updated_at: minutesAgo(12 + index),
          })
        ),
      ],
    }),
  },
};

/** Each agent keeps its row: its name, its state, and what waits for the user. */
export const AlwaysOnInline: Story = { args: { state: ready(withAgents, home) } };

/** The agents of each group as faces above its sessions. */
export const AlwaysOnStrip: Story = {
  args: { state: ready(withAgents, home), view: { ...DEFAULT_VIEW, alwaysOn: "strip" } },
};

/** A drawer in each group, closed until the user opens it. The first one is open here. */
export const AlwaysOnDrawer: Story = {
  args: {
    state: ready(withAgents, home),
    view: { ...DEFAULT_VIEW, alwaysOn: "drawer" },
    folds: toggleFold(DEFAULT_FOLDS, `${PLATFORM_GROUP}/always-on`, false),
  },
};

/** Only the always-on agents. */
export const AlwaysOnShelf: Story = { args: { state: ready(withAgents, home), shelf: true } };

/** This computer cannot list its agents, so the shelf names it. */
export const AlwaysOnShelfOnOlderRelease: Story = {
  args: { state: ready(studioVersion("0.8.5")), shelf: true },
};

/** Every profile, and a row that names another one. */
export const AllProfiles: Story = {
  args: {
    state: ready({
      ...studioWith("ses_checkout", { profile_name: "design" }),
      profiles: ["default", "design"],
    }),
    filter: toggleFilter(NO_FILTER, "profile", ALL_PROFILES),
  },
};

/** The default profile is empty, and the list says where the sessions are. */
export const OnlyOtherProfiles: Story = {
  args: { state: ready({ ...studio, sessions: [], profiles: ["design"] }) },
};

export const LongText: Story = {
  args: {
    state: ready({
      ...studio,
      sessions: [
        longSession("ses_long_asks", {
          badge: "waiting-for-auth",
          board_column: "needs_you",
          turn_running: true,
          session_labels: [fixtureLabels.urgent, fixtureLabels.payments, fixtureLabels.release],
          pull_request: { ...fixturePullRequest, number: 12_418 },
        }),
        longSession("ses_long_works", {
          badge: "running",
          board_column: "working",
          turn_running: true,
        }),
        longSession("ses_long_child", {
          tree_parent_session_id: "ses_long_works",
          provider: "codex",
        }),
        ...fixtureStudioSessions.slice(-2),
      ],
    }),
  },
};

export const FiftySessions: Story = {
  args: {
    state: ready({ ...studio, sessions: [...fixtureStudioSessions, ...fixtureManySessions] }),
  },
};

/** The last computer choice and an exclusion from the filter menu. */
export const RestoredFilters: Story = {
  args: {
    filter: matchFilter(
      toggleFilter(onComputer(studio), "project", "platform"),
      "project",
      "is_not"
    ),
  },
};

/** The user opened a thread and folded the other computer by hand. */
export const RestoredFolds: Story = {
  args: {
    folds: toggleFold(
      toggleFold(DEFAULT_FOLDS, REPLAY, false),
      `computer:${home.computer.computer.id}`,
      true
    ),
  },
};

/** The cache has rows for another computer while the account request is pending. */
export const WaitingForSavedComputer: Story = {
  args: { state: ready({ ...studio, live: false }), filter: onComputer(home) },
};

export const FilteredByComputer: Story = { args: { filter: onComputer(studio) } };

export const FilteredByOfflineComputer: Story = { args: { filter: onComputer(home) } };

export const SavedComputerWithoutAccess: Story = {
  args: {
    state: ready(studio),
    blockedComputer: fixtureComputersByStatus.notAllowed,
    filter: toggleFilter(NO_FILTER, "computer", fixtureComputersByStatus.notAllowed.computer.id),
  },
};

export const BlockedWhileOthersConnect: Story = {
  args: { ...SavedComputerWithoutAccess.args, state: { status: "loading" } },
};

/** Another computer has sessions, but the selected computer has no cached rows. */
export const OfflineComputerWithoutCache: Story = {
  args: {
    state: ready(studio, { ...home, sessions: [], loaded: false }),
    filter: onComputer(home),
  },
};

export const NoComputerOnlineWithFilter: Story = {
  args: {
    state: ready({ ...home, sessions: [], loaded: false }),
    filter: toggleFilter(NO_FILTER, "project", "storefront"),
  },
};

export const NoMatchInCache: Story = {
  args: { state: ready(home), filter: toggleFilter(NO_FILTER, "project", "storefront") },
};

/** Two facets in use, one chip for each value. */
export const FilteredByProjectAndLabel: Story = {
  args: {
    filter: toggleFilter(
      toggleFilter(NO_FILTER, "project", "storefront"),
      "label:multiple:area",
      "storefront"
    ),
  },
};

/** The chip says what the filter drops. */
export const FilteredWithIsNot: Story = {
  args: {
    filter: matchFilter(toggleFilter(NO_FILTER, "project", "platform"), "project", "is_not"),
  },
};

/** The search finds a child, so its thread opens. */
export const Search: Story = { args: { search: "kiosko" } };

/** The loaded sessions match at once. The computers still look for older ones. */
export const Searching: Story = { args: { search: "partner", searching: true } };

export const NoMatch: Story = { args: { search: "invoice archive" } };

export const NoMatchWithFilters: Story = {
  args: {
    filter: toggleFilter(toggleFilter(NO_FILTER, "project", "home-lab"), "model", "cursor/*"),
  },
};

/** The account says that the computer is online, but its last read failed. */
export const LastReadFailed: Story = { args: { state: ready({ ...studio, live: false }) } };

export const NothingNeedsYou: Story = {
  args: {
    view: STATUS_VIEW,
    state: ready({
      ...studio,
      sessions: fixtureStudioSessions.filter(session => session.board_column === "done"),
    }),
  },
};

export const LoadingMore: Story = { args: { loadingMore: true } };

export const Loading: Story = { args: { state: { status: "loading" } } };

export const LoadFailed: Story = { args: { state: { status: "error" } } };

export const NoSessions: Story = { args: { state: ready({ ...studio, sessions: [] }) } };

export const NoSessionsOnThisComputer: Story = {
  args: { state: ready({ ...studio, sessions: [] }, home), filter: onComputer(studio) },
};

export const NoComputerOnline: Story = { args: { state: ready({ ...home, sessions: [] }) } };
