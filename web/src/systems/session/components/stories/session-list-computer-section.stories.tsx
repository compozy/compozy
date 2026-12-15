import type { Meta, StoryObj } from "@storybook/react-vite";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { expect, fn, within } from "storybook/test";

import { cn } from "@compozy/ui";

import { CenteredSurface } from "@/storybook/story-layout";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";

import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import { sessionLifecycleActionsFixture } from "../../mocks/session-row-fixtures";
import {
  SessionListOfflineNotice,
  SessionListScopeRemovedNotice,
} from "../session-list/session-list-scope-notice";
import { SessionListComputerSection } from "../session-list/session-list-computer-section";
import { SessionListTotals } from "../session-list/session-list-totals";

const SSH_DETAIL =
  "via SSH example@build-server-with-a-long-name.integration.cluster.example.com:22";
const EMPTY_SET = new Set<string>();
const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });

function sourceFixture(
  overrides: Partial<ComputerSessionsSource> & { key: string; name: string }
): ComputerSessionsSource {
  return {
    isLocal: overrides.key === "local",
    computer: LOCAL_COMPUTER,
    read: "ok",
    detail: overrides.key === "local" ? "This computer" : "via LAN",
    canOperate: true,
    canCreate: true,
    facets: undefined,
    count: 0,
    needsYou: 0,
    working: 0,
    laterCount: 0,
    workspaces: [],
    workspacesLoading: false,
    workspacesError: false,
    matchedWorkspaceIds: null,
    retry: fn(),
    ...overrides,
  };
}

const meta: Meta<typeof SessionListComputerSection> = {
  title: "systems/session/components/SessionListComputerSection",
  component: SessionListComputerSection,
  parameters: {
    layout: "fullscreen",
  },
  decorators: [
    (Story, { parameters }) => (
      <QueryClientProvider client={client}>
        <CenteredSurface>
          <div
            className={cn(
              "flex min-w-0 flex-col gap-2 rounded-lg border border-line-strong bg-sunken p-2.5",
              parameters.wideSidebar ? "w-128" : "w-72"
            )}
          >
            <Story />
          </div>
        </CenteredSurface>
      </QueryClientProvider>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

export const ComputerStates: Story = {
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    for (const text of ["workstation", "Offline · 2h ago", "Couldn't load sessions from devbox"]) {
      const label = canvas.getByText(text);
      await expect(label).toBeVisible();
      await expect(label.scrollWidth).toBeLessThanOrEqual(label.clientWidth);
      await expect(label.scrollHeight).toBeLessThanOrEqual(label.clientHeight);
    }
    const ssh = canvas.getByText(SSH_DETAIL);
    const toggle = canvas.getByTestId("story-computer-cmp_ssh-toggle");
    const create = canvas.getByTestId("story-computer-cmp_ssh-new");
    const center = (element: HTMLElement) => {
      const box = element.getBoundingClientRect();
      return box.top + box.height / 2;
    };
    await expect(toggle).toHaveAttribute("title", "build-server · " + SSH_DETAIL);
    await expect(toggle).toHaveAccessibleName(/build-server.*via SSH/);
    await expect(ssh.scrollHeight).toBeLessThanOrEqual(ssh.clientHeight);
    await expect(ssh.scrollWidth).toBeGreaterThan(ssh.clientWidth);
    await expect(Math.abs(center(canvas.getByText("build-server")) - center(ssh))).toBeLessThan(1);
    await expect(Math.abs(center(toggle) - center(create))).toBeLessThan(1);
    await expect(canvas.getByRole("button", { name: "Retry" })).toBeVisible();
    await expect(canvas.getByRole("button", { name: "Reconnect" })).toBeVisible();
  },
  render: () => {
    const sources: ComputerSessionsSource[] = [
      sourceFixture({
        key: "cmp_ssh",
        name: "build-server",
        detail: SSH_DETAIL,
        computer: makeComputerFixture({ id: "cmp_ssh", name: "build-server", status: "connected" }),
      }),
      sourceFixture({
        key: "cmp_connecting",
        name: "hetzner",
        read: "connecting",
        detail: "Connecting…",
        count: null,
        computer: makeComputerFixture({
          id: "cmp_connecting",
          name: "hetzner",
          status: "connecting",
        }),
      }),
      sourceFixture({
        key: "cmp_failed",
        name: "devbox",
        read: "failed",
        detail: "via LAN",
        count: null,
        computer: makeComputerFixture({ id: "cmp_failed", name: "devbox", status: "connected" }),
      }),
      sourceFixture({
        key: "cmp_offline",
        name: "workstation",
        read: "offline_empty",
        detail: "Offline · 2h ago",
        count: null,
        canOperate: false,
        canCreate: false,
        computer: makeComputerFixture({
          id: "cmp_offline",
          name: "workstation",
          status: "offline",
        }),
      }),
      sourceFixture({
        key: "cmp_pro",
        name: "mini-build",
        read: "needs_pro",
        detail: "Needs Pro",
        count: null,
        canOperate: false,
        canCreate: false,
        computer: makeComputerFixture({ id: "cmp_pro", name: "mini-build", status: "needs_pro" }),
      }),
      sourceFixture({
        key: "cmp_old",
        name: "gpu-vm",
        read: "incompatible",
        detail: "Update needed",
        count: null,
        canOperate: false,
        canCreate: false,
        computer: makeComputerFixture({ id: "cmp_old", name: "gpu-vm", status: "incompatible" }),
      }),
    ];
    return (
      <>
        {sources.map(source => (
          <SessionListComputerSection
            collapsedThreads={EMPTY_SET}
            groupBy="project"
            key={source.key}
            onNewSession={fn()}
            onOpenComputerDetails={fn()}
            onSelectSession={fn()}
            onThreadBranchChange={fn()}
            search=""
            sessionActions={sessionLifecycleActionsFixture()}
            source={source}
            subagentThreads={{ has: () => false }}
            testIdPrefix="story"
          />
        ))}
        <SessionListTotals
          testIdPrefix="story"
          totals={{ needsYou: 1, working: 2, idle: 4 }}
          uncountedNames={["hetzner", "devbox", "workstation", "gpu-vm"]}
        />
      </>
    );
  },
};

export const WideComputerStates: Story = {
  ...ComputerStates,
  parameters: { wideSidebar: true },
};

export const ScopeNotices: Story = {
  render: () => (
    <>
      <SessionListOfflineNotice
        computer={makeComputerFixture({
          id: "cmp_ws",
          name: "workstation",
          status: "offline",
          lastConnectedLabel: "2h ago",
        })}
        onReconnect={fn()}
      />
      <SessionListScopeRemovedNotice name="devbox" onDismiss={fn()} />
    </>
  ),
};
