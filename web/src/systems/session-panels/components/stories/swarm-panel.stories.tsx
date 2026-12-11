import type { Meta, StoryObj } from "@storybook/react-vite";
import { http, HttpResponse } from "msw";
import { useState } from "react";
import { expect, fn, userEvent, within } from "storybook/test";

import { compozyApiMock } from "@/storybook/openapi-msw";

import { releaseMessages, releaseActivity } from "../../mocks/swarm-activity";
import { releaseMembers } from "../../mocks/swarm-members";
import { releaseProgress, captureHandler } from "../../mocks/swarm-progress";
import { fullFrame } from "../../mocks/panel-fixtures";
import {
  releaseHeader,
  releaseOverview,
  releaseSession,
  sessionId,
  workspaceId,
} from "../../mocks/swarm-release";
import type { PanelOpenResponse } from "../../types";
import { SUPPORTED_PANEL_BLOCKS } from "../blocks/panel-block-registry";
import { SessionPanelHost } from "../session-panel-host";
import { SessionPanelLinksContext } from "../session-panel-links";

const tabs = [releaseOverview, releaseMessages, releaseMembers, releaseActivity, releaseProgress];
const descriptor = {
  id: "ext.swarm.swarm",
  extension: "swarm",
  title: "Swarm",
  icon: "network",
  default_size: "45%",
  healthy: true,
};
const scope = { workspaceId, sessionId: sessionId("lead") };
const attachment = { current: { workspace: workspaceId, token: "storybook" } };
const links = { onOpenSession: fn() };
const onClose = fn();

// A single revision at the I/O boundary. The production host owns tab state, action
// confirmations, session lookups and every block, including the lazy graph renderer.
function openRelease(): PanelOpenResponse {
  const frame = fullFrame("pix-release", { protocol_version: 1, header: releaseHeader, tabs });
  return {
    view_session: frame.view_session,
    revision: frame.revision,
    stream_token: "storybook",
    capabilities: {
      protocol_version: 1,
      blocks: [...SUPPORTED_PANEL_BLOCKS],
      capabilities: ["resync", "collection"],
    },
    first_frame: frame,
  };
}

function snapshotStream() {
  return Object.assign(new EventTarget(), {
    onopen: null,
    onmessage: null,
    onerror: null,
    close: () => undefined,
  });
}

interface SwarmPanelProps {
  tab: string;
  width: number;
}

function SwarmPanel({ tab, width }: SwarmPanelProps) {
  const [activeTab, setActiveTab] = useState(tab);
  return (
    <div className="mx-auto h-screen max-w-full bg-canvas" style={{ width }}>
      <SessionPanelLinksContext value={links}>
        <SessionPanelHost
          descriptor={descriptor}
          attachment={attachment}
          scope={scope}
          activeTab={activeTab}
          onSelectTab={setActiveTab}
          onClose={onClose}
          eventSourceFactory={snapshotStream}
        />
      </SessionPanelLinksContext>
    </div>
  );
}

const meta = {
  title: "systems/session-panels/components/SwarmPanel",
  component: SwarmPanel,
  render: args => <SwarmPanel key={args.tab} {...args} />,
  parameters: {
    layout: "fullscreen",
    msw: {
      handlers: [
        captureHandler,
        compozyApiMock.post(
          "/api/workspaces/{workspace_id}/sessions/{session_id}/panels/{panel}/open",
          () => HttpResponse.json(openRelease())
        ),
        compozyApiMock.get("/api/sessions/{session_id}", ({ params }) => {
          const session = releaseSession(String(params.session_id));
          return session
            ? HttpResponse.json({ session })
            : HttpResponse.json({ error: "Session not found" }, { status: 404 });
        }),
        http.post(
          "*/api/cmd-palette/view-sessions/:session/events",
          () => new HttpResponse(null, { status: 204 })
        ),
        http.delete(
          "*/api/cmd-palette/view-sessions/:session",
          () => new HttpResponse(null, { status: 204 })
        ),
        http.post("*/api/workspaces/:workspace/sessions/:session/panels/:panel/actions", () =>
          HttpResponse.json(
            { error: { code: "read_only", message: "This story shows a saved run." } },
            { status: 403 }
          )
        ),
      ],
    },
  },
  args: { tab: "overview", width: 720 },
  argTypes: {
    tab: { control: "select", options: tabs.map(tab => tab.id) },
    width: { control: { type: "range", min: 360, max: 720, step: 20 } },
  },
} satisfies Meta<typeof SwarmPanel>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Overview: Story = {};
export const NarrowOverview: Story = { args: { width: 360 } };

export const Messages: Story = { args: { tab: "messages" } };
export const Members: Story = { args: { tab: "members" } };
export const Activity: Story = { args: { tab: "activity" } };
export const Graph: Story = {
  args: { tab: "activity" },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByText("Graph"));
    await expect(await canvas.findByRole("figure", { name: "Who mentioned whom" })).toBeVisible();
  },
};
export const Progress: Story = { args: { tab: "progress" } };
