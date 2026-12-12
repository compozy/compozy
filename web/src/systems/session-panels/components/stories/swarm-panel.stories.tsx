import type { Meta, StoryObj } from "@storybook/react-vite";
import { http, HttpResponse } from "msw";
import { useState } from "react";
import { expect, fn, userEvent, within } from "storybook/test";

import { compozyApiMock } from "@/storybook/openapi-msw";

import { PANEL_FRAME_EVENT } from "../../adapters/session-panels-api";
import { PANEL_FOCUS_HANDLER } from "../../lib/panel-events";
import { releaseMessages, releaseActivity, type GraphFocus } from "../../mocks/swarm-activity";
import { memberActivityHandlers } from "../../mocks/member-activity";
import { releaseOverview } from "../../mocks/swarm-overview";
import { releaseMembers } from "../../mocks/swarm-members";
import { releaseProgress, captureHandler } from "../../mocks/swarm-progress";
import { fullFrame } from "../../mocks/panel-fixtures";
import {
  releaseHeader,
  type MemberName,
  releaseSession,
  sessionId,
  workspaceId,
} from "../../mocks/swarm-release";
import type { PanelOpenResponse } from "../../types";
import { SUPPORTED_PANEL_BLOCKS } from "../blocks/panel-block-registry";
import { SessionPanelHost } from "../session-panel-host";
import { SessionPanelLinksContext } from "../session-panel-links";

interface ReleaseSelection {
  graph?: GraphFocus;
  member?: MemberName;
}

function releaseTabs(selection: ReleaseSelection = {}) {
  return [
    releaseOverview,
    releaseMessages,
    releaseMembers(selection.member),
    releaseActivity(selection.graph),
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
const scope = { workspaceId, sessionId: sessionId("lead"), profile: "default" };
const attachment = { current: { workspace: workspaceId, token: "storybook" } };
const links = { onOpenSession: fn() };
const onClose = fn();

function releaseFrame(session: string, seq: number, selection?: ReleaseSelection) {
  const frame = fullFrame("pix-release-" + seq, {
    protocol_version: 1,
    header: releaseHeader,
    tabs: releaseTabs(selection),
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

const streams = new Map<string, { stream: EventTarget; selection: ReleaseSelection }>();

function snapshotStream(url: string) {
  const session = new URL(url, window.location.origin).searchParams.get("token");
  if (!session) throw new Error("Missing panel stream token");
  const stream = new EventTarget();
  streams.set(session, { stream, selection: {} });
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
  args?: (GraphFocus & { member?: MemberName })[];
}

const eventHandler = http.post<{ session: string }, StoryEvent>(
  "*/api/cmd-palette/view-sessions/:session/events",
  async ({ request, params }) => {
    const event = await request.json();
    const focus = event.args?.[0];
    const view = streams.get(params.session);
    if (view && event.handler === PANEL_FOCUS_HANDLER && focus) {
      if (focus.block === "activity-graph") view.selection.graph = focus;
      else if (focus.block === "swarm-members") view.selection.member = focus.member;
      else return new HttpResponse(null, { status: 204 });
      const frame = releaseFrame(params.session, event.seq, view.selection);
      view.stream.dispatchEvent(
        new MessageEvent(PANEL_FRAME_EVENT, { data: JSON.stringify(frame) })
      );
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
        ...memberActivityHandlers,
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

export const ReportedWaits: Story = {
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const map = within(await canvas.findByRole("region", { name: "Reported waits" }));
    await userEvent.click(map.getByRole("button", { name: "Follow docs" }));
    await expect(map.getByRole("button", { name: "#17" })).toBeVisible();
    await expect(map.queryByText(/Cycle detected/)).not.toBeInTheDocument();
    await userEvent.click(map.getByRole("button", { name: "Follow ledger" }));
    await expect(map.getByRole("button", { name: "#19" })).toBeVisible();
    await expect(map.getByText(/Cycle detected/)).toHaveTextContent("ledger, qa");
  },
};

export const Messages: Story = { args: { tab: "messages" } };
export const CitationTrace: Story = {
  args: { tab: "messages" },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole("button", { name: "Trace citations for #18" }));
    const trace = within(canvas.getByRole("region", { name: "Citation trace" }));
    await expect(trace.getByRole("button", { name: "Trace #10 from ledger" })).toBeVisible();
    await expect(trace.getByRole("button", { name: "Trace #11 from qa" })).toBeVisible();
    await userEvent.click(trace.getByRole("button", { name: "Trace #19 from ledger" }));
    await expect(trace.getByRole("button", { name: "Trace #20 from lead" })).toBeVisible();
    await userEvent.click(trace.getByRole("button", { name: "Back" }));
    await expect(trace.getByRole("button", { name: "Trace #19 from ledger" })).toBeVisible();
  },
};
export const Members: Story = { args: { tab: "members" } };

async function showFailedCallContext(canvasElement: HTMLElement) {
  const canvas = within(canvasElement);
  const recent = within(await canvas.findByRole("region", { name: "Recent activity" }));
  await userEvent.click(await recent.findByRole("button", { name: "Errors" }));
  await expect(recent.getByText("Failed")).toBeVisible();
  await userEvent.click(recent.getByRole("button", { name: "Show context" }));
  return recent;
}

export const WaitInspector: Story = {
  args: { width: 520 },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const waits = within(await canvas.findByRole("region", { name: "Reported waits" }));
    const outgoing = within(waits.getByRole("group", { name: "Waits on" }));
    await userEvent.click(outgoing.getByRole("button", { name: "Follow qa" }));
    await userEvent.click(waits.getByRole("button", { name: "Inspect qa" }));
    const recent = await showFailedCallContext(canvasElement);
    await expect(recent.getByText(/Three callbacks appear twice/)).toBeVisible();
  },
};
export const Activity: Story = {
  args: { tab: "activity" },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole("button", { name: /^deploy: Turn, Failed/ }));
    const details = within(canvas.getByRole("region", { name: "Event details" }));
    await expect(details.getByRole("button", { name: "Unpin event" })).toBeVisible();
  },
};
export const MemberInspector: Story = {
  args: { tab: "activity", width: 520 },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole("button", { name: /^deploy: Turn, Failed/ }));
    const details = within(canvas.getByRole("region", { name: "Event details" }));
    await userEvent.click(details.getByRole("button", { name: "Inspect deploy" }));
    await expect(await canvas.findByRole("button", { name: "Open full session" })).toBeVisible();
    const recent = await showFailedCallContext(canvasElement);
    await expect(recent.getByText(/The deployment lock is still held/)).toBeVisible();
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
