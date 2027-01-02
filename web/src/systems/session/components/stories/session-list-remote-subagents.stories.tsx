import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse } from "msw";
import { fn } from "storybook/test";

import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import { CenteredSurface } from "@/storybook/story-layout";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import { primaryWorkspaceFixture } from "@/systems/workspace/mocks";

import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import { sessionListViewFixture } from "../../mocks/session-list-view-fixtures";
import { sessionLifecycleActionsFixture } from "../../mocks/session-row-fixtures";
import type { SessionPayload } from "../../types";
import { SessionListTogetherFlatBody } from "../session-list/session-list-computer-groups";
import { minutesAgo, sidebarSession } from "./session-sidebar-fixtures";

const STUDIO_ID = "cmp_studio";
const PARENT = { id: "sess-release", title: "Billing release" };

const LOCAL_ROWS: SessionPayload[] = [
  minutesAgo(sidebarSession(PARENT.id, PARENT.title, "claude", "running"), 1),
  minutesAgo(sidebarSession("sess-notes", "Write the release notes", "writer", "done"), 6),
];

const remoteSubagent = minutesAgo(
  sidebarSession("sess-suite", "Run the full browser suite", "claude", "running", "unused"),
  2
);
const STUDIO_ROWS: SessionPayload[] = [
  {
    ...remoteSubagent,
    lineage: {
      ...remoteSubagent.lineage!,
      parent_session_id: undefined,
      root_session_id: remoteSubagent.id,
      kind: "spawn",
      spawn_role: "subagent",
    },
    started_by: {
      kind: "computer",
      computer_id: "cmp_laptop",
      computer_name: LOCAL_COMPUTER.name,
      session_id: PARENT.id,
      workspace_id: "ws-product",
      title: PARENT.title,
    },
  },
  minutesAgo(sidebarSession("sess-nightly", "Check the nightly build", "qa", "done"), 9),
];

const PROJECTS = [{ ...primaryWorkspaceFixture, id: "ws-product", name: "Product" }];

function sourceFixture(
  overrides: Partial<ComputerSessionsSource> & Pick<ComputerSessionsSource, "key" | "name">
): ComputerSessionsSource {
  return {
    isLocal: overrides.key === "local",
    computer: LOCAL_COMPUTER,
    read: "ok",
    detail: "",
    canOperate: true,
    canCreate: true,
    facets: undefined,
    count: 2,
    needsYou: 0,
    working: 1,
    laterCount: 0,
    workspaces: PROJECTS,
    workspacesLoading: false,
    workspacesError: false,
    matchedWorkspaceIds: null,
    retry: fn(),
    ...overrides,
  };
}

const SOURCES: ComputerSessionsSource[] = [
  sourceFixture({ key: "local", name: LOCAL_COMPUTER.name }),
  sourceFixture({
    key: STUDIO_ID,
    name: "studio",
    detail: "via LAN",
    computer: makeComputerFixture({ id: STUDIO_ID, name: "studio", status: "connected" }),
  }),
];

const rows = {
  collapsedThreads: new Set<string>(),
  subagentThreads: { has: () => false },
  onSelectSession: fn(),
  onThreadBranchChange: fn(),
  sessionActions: sessionLifecycleActionsFixture(),
  testIdPrefix: "story",
};

/** A subagent on another computer, in the two views of a list with several computers. */
const meta: Meta = {
  title: "systems/session/components/SessionListRemoteSubagents",
  parameters: {
    layout: "fullscreen",
    ...storybookMswParameters({
      session: [
        compozyApiMock.get("/api/sessions", ({ request }) => {
          const sessions = request.url.includes(STUDIO_ID) ? STUDIO_ROWS : LOCAL_ROWS;
          const page = { has_more: false, limit: 50, total: sessions.length };
          return HttpResponse.json({ sessions, page } as never);
        }),
      ],
    }),
  },
  decorators: [
    Story => (
      <CenteredSurface>
        <div className="flex w-80 min-w-0 flex-col gap-2 rounded-lg border border-line-strong bg-sunken p-2.5">
          <Story />
        </div>
      </CenteredSurface>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

const List = ({ sources }: { sources: readonly ComputerSessionsSource[] }) => (
  <SessionListTogetherFlatBody
    {...rows}
    emptyMessage={null}
    filtering={false}
    scope={{ kind: "all" }}
    sources={sources}
    view={sessionListViewFixture({ allProjects: true, computers: "together" })}
  />
);

/** The subagent is below its parent, with the name of its computer. */
export const Together: Story = { render: () => <List sources={SOURCES} /> };

/** The list of its computer does not have the parent, so the row names it. */
export const Separate: Story = { render: () => <List sources={SOURCES.slice(1)} /> };
