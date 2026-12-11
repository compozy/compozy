import type { Meta, StoryObj } from "@storybook/react-vite";
import { http, HttpResponse } from "msw";
import { useState } from "react";
import { expect, fn, userEvent, within } from "storybook/test";

import { compozyApiMock } from "@/storybook/openapi-msw";

import { PANEL_FRAME_EVENT } from "../../adapters/session-panels-api";
import { PANEL_FOCUS_HANDLER } from "../../lib/panel-events";
import { releaseMessages, releaseActivity, type GraphFocus } from "../../mocks/swarm-activity";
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

function releaseTabs(focus?: GraphFocus) {
  return [
    releaseOverview,
    releaseMessages,
    releaseMembers,
    releaseActivity(focus),
    releaseProgress,
  ];
}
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

// Only the graph focus event needs a second frame for the inspection stories.
function releaseFrame(session: string, seq: number, focus?: GraphFocus) {
  const frame = fullFrame("pix-release-" + seq, {
    protocol_version: 1,
    header: releaseHeader,
    tabs: releaseTabs(focus),
  });
  return { ...frame, view_session: session, handlers: ["tab.select", PANEL_FOCUS_HANDLER] };
}

function openRelease(): PanelOpenResponse {
  const frame = releaseFrame(crypto.randomUUID(), 0);
  return {
    view_session: frame.view_session,
    revision: frame.revision,
    stream_token: frame.view_session,
    capabilities: {
      protocol_version: 1,
      blocks: [...SUPPORTED_PANEL_BLOCKS],
      capabilities: ["resync", "collection"],
    },
    first_frame: frame,
  };
}

const streams = new Map<string, EventTarget>();

function snapshotStream(url: string) {
  const session = new URL(url, window.location.origin).searchParams.get("token");
  if (!session) throw new Error("Missing panel stream token");
  const stream = new EventTarget();
  streams.set(session, stream);
  return Object.assign(stream, {
    onopen: null,
    onmessage: null,
    onerror: null,
    close: () => {
      streams.delete(session);
    },
  });
}

interface StoryEvent {
  seq: number;
  handler: string;
  args?: GraphFocus[];
}

const eventHandler = http.post<{ session: string }, StoryEvent>(
  "*/api/cmd-palette/view-sessions/:session/events",
  async ({ request, params }) => {
    const event = await request.json();
    const focus = event.args?.[0];
    if (event.handler === PANEL_FOCUS_HANDLER && focus?.block === "activity-graph") {
      const frame = releaseFrame(params.session, event.seq, focus);
      streams
        .get(params.session)
        ?.dispatchEvent(new MessageEvent(PANEL_FRAME_EVENT, { data: JSON.stringify(frame) }));
    }
    return new HttpResponse(null, { status: 204 });
  }
);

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
        eventHandler,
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
    tab: { control: "select", options: releaseTabs().map(tab => tab.id) },
    width: { control: { type: "range", min: 360, max: 720, step: 20 } },
  },
} satisfies Meta<typeof SwarmPanel>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Overview: Story = {};
export const NarrowOverview: Story = { args: { width: 360 } };

export const Messages: Story = { args: { tab: "messages" } };
export const Members: Story = { args: { tab: "members" } };
export const Activity: Story = {
  args: { tab: "activity" },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole("button", { name: /^deploy: Turn, Failed/ }));
    const details = within(canvas.getByRole("region", { name: "Event details" }));
    await expect(details.getByRole("button", { name: "Unpin event" })).toBeVisible();
  },
};
export const Graph: Story = {
  args: { tab: "activity" },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole("button", { name: "Graph" }));
    await expect(await canvas.findByRole("figure", { name: "Who mentioned whom" })).toBeVisible();
  },
};
export const GraphHandoff: Story = {
  args: { tab: "activity" },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole("button", { name: "Graph" }));
    const top = within(await canvas.findByRole("region", { name: "Top links" }));
    await userEvent.click(top.getByRole("button", { name: "qa to ledger, 2 mentions" }));
    const sheet = await canvas.findByRole("region", { name: "Messages where qa mentioned ledger" });
    await expect(sheet).toHaveTextContent("I can reproduce");
    await expect(sheet).toHaveTextContent("corrected journal");
    await expect(sheet).not.toHaveTextContent("Three callbacks produced duplicate rows");
  },
};
export const Progress: Story = { args: { tab: "progress" } };
