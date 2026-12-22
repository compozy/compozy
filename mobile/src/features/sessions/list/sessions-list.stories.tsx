import * as m from "@compozy/i18n/messages/mobile_list";
import * as shell from "@compozy/i18n/messages/mobile_shell";
import { useLocale } from "@compozy/i18n/react";
import type { Meta, StoryObj } from "@storybook/react-native";
import { useState } from "react";
import { View } from "react-native";

import { SearchField } from "@/components/ui";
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

import {
  NO_FILTER,
  filterGroups,
  toggleFilter,
  type SessionListFilter,
} from "./session-list-filter";
import { CHILD_LIMIT, NO_FOLDS, toggleThread } from "./session-list-items";
import type { ComputerSessions } from "./session-list-model";
import { SessionsHeaderActions } from "./sessions-header-actions";
import { SessionsList, type SessionsListProps } from "./sessions-list";

const noop = () => undefined;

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

const ready = (...computers: ComputerSessions[]) => ({ status: "ready" as const, computers });
const onComputer = ({ computer }: ComputerSessions): SessionListFilter => ({
  ...NO_FILTER,
  computer: [computer.computer.id],
});

/** The fixture sessions with a change to one of them. */
const studioWith = (id: string, change: Partial<SessionSummary>): ComputerSessions => ({
  ...studio,
  sessions: fixtureStudioSessions.map(session =>
    session.id === id ? { ...session, ...change } : session
  ),
});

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

/** The filter, the search, and the folds change in the gallery. */
function SessionsScreen(initial: SessionsListProps) {
  const locale = useLocale();
  const { state } = initial;
  const [filter, setFilter] = useState(initial.filter ?? NO_FILTER);
  const [search, setSearch] = useState(initial.search ?? "");
  const clear = () => setFilter(NO_FILTER);
  return (
    <TabScreenFrame
      title={shell.mobile_shell_sessions({}, { locale })}
      tab="sessions"
      actions={
        <SessionsHeaderActions
          groups={state.status === "ready" ? filterGroups(state.computers, filter, locale) : []}
          filter={filter}
          onToggleFilter={(facet, value) => setFilter(toggleFilter(filter, facet, value))}
          onClearFilter={clear}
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
        filter={filter}
        search={search}
        onToggleFilter={(facet, value) => setFilter(toggleFilter(filter, facet, value))}
        onClearFilter={clear}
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

/** Two computers. The rows of the offline one keep their last known group. */
export const TwoComputers: Story = {};

export const OneComputer: Story = { args: { state: ready(studio) } };

export const Pinned: Story = {
  args: { state: ready(studioWith("ses_checkout", { pinned_at: minutesAgo(60) }), home) },
};

/** The folded parent takes the state of the child, and its section. */
export const FoldedChildNeedsYou: Story = {
  args: {
    state: ready(
      studioWith("ses_replay_early", {
        badge: "waiting-for-input",
        turn_running: true,
        pending_interactions: [{ ...fixtureQuestion, session_id: "ses_replay_early" }],
      })
    ),
    initialFolds: toggleThread(NO_FOLDS, REPLAY),
  },
};

/** The first six children, then "Show more". */
export const ManyChildren: Story = {
  args: {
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

export const FilteredByComputer: Story = { args: { filter: onComputer(studio) } };

export const FilteredByOfflineComputer: Story = { args: { filter: onComputer(home) } };

/** Two facets in use, one chip for each value. */
export const FilteredByProjectAndLabel: Story = {
  args: { filter: { ...NO_FILTER, project: ["storefront"], label: ["storefront", "release"] } },
};

/** The search finds a child, so its thread opens. */
export const Search: Story = { args: { search: "kiosko" } };

/** The loaded sessions match at once. The computers still look for older ones. */
export const Searching: Story = { args: { search: "partner", searching: true } };

export const NoMatch: Story = { args: { search: "invoice archive" } };

export const NoMatchWithFilters: Story = {
  args: { filter: { ...NO_FILTER, project: ["home-lab"], provider: ["cursor"] } },
};

/** The account says that the computer is online, but its last read failed. */
export const LastReadFailed: Story = { args: { state: ready({ ...studio, live: false }) } };

export const NothingNeedsYou: Story = {
  args: {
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
