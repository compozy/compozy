import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, within } from "storybook/test";

import { AgentAvatar } from "../agent-avatar";
import {
  CriticalPath,
  type CriticalPathLane,
  type CriticalPathSpan,
  type CriticalPathSpanStatus,
} from "../critical-path";
import { HelpTip } from "../help-tip";

const MIN = 60_000;

const LANES: readonly CriticalPathLane[] = [
  { id: "backend", label: "Backend" },
  { id: "frontend", label: "Interface" },
  { id: "docs", label: "Guide" },
];

function owner(name: string) {
  return <AgentAvatar appearance={{ avatar: "generated", seed: name }} label={name} size={14} />;
}

const SPANS: readonly CriticalPathSpan[] = [
  {
    id: "schema",
    code: "S1",
    label: "Export schema",
    shortLabel: "Schema",
    lane: "backend",
    status: "done",
    durationMs: 14 * MIN,
    owner: owner("Builder one"),
    ownerName: "Builder one",
  },
  {
    id: "writer",
    code: "S2",
    label: "Export file writer",
    shortLabel: "Writer",
    lane: "backend",
    status: "done",
    durationMs: 18 * MIN,
    deps: ["schema"],
  },
  {
    id: "queue",
    code: "S5",
    label: "Background export queue",
    shortLabel: "Queue",
    lane: "backend",
    status: "running",
    durationMs: 12 * MIN,
    deps: ["writer"],
    detail: "Writing retry tests for the queue.",
    owner: owner("Builder two"),
    ownerName: "Builder two",
  },
  {
    id: "dialog",
    code: "S6",
    label: "Export dialog",
    shortLabel: "Dialog",
    lane: "frontend",
    status: "running",
    durationMs: 8 * MIN,
    deps: ["schema"],
  },
  {
    id: "history",
    code: "S7",
    label: "Export history list",
    shortLabel: "History",
    lane: "frontend",
    status: "queued",
    deps: ["queue", "dialog"],
  },
  {
    id: "guide",
    code: "S9",
    label: "Export guide",
    shortLabel: "Guide",
    lane: "docs",
    status: "queued",
    deps: ["history"],
  },
];

function withStatus(id: string, status: CriticalPathSpanStatus, detail?: string) {
  return SPANS.map(span => (span.id === id ? { ...span, status, detail } : span));
}

const VOLUME_LANES: readonly CriticalPathLane[] = [
  { id: "l1", label: "Data" },
  { id: "l2", label: "Service" },
  { id: "l3", label: "Interface" },
  { id: "l4", label: "Guide" },
];

const VOLUME_SPANS: readonly CriticalPathSpan[] = Array.from({ length: 24 }, (_, index) => {
  const lane = VOLUME_LANES[index % VOLUME_LANES.length]!;
  const status: CriticalPathSpanStatus = index < 9 ? "done" : index < 13 ? "running" : "queued";
  return {
    id: `p${index + 1}`,
    code: `S${index + 1}`,
    label: `Part ${index + 1} with a deliberately long readable title`,
    shortLabel: `Part ${index + 1}`,
    lane: lane.id,
    status,
    durationMs: status === "queued" ? undefined : (6 + (index % 5) * 3) * MIN,
    deps: index < 4 ? [] : [`p${index - 3}`, ...(index % 3 === 0 ? [`p${index - 1}`] : [])],
  };
});

const meta: Meta<typeof CriticalPath> = {
  title: "components/custom/CriticalPath",
  component: CriticalPath,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Dependency lane plot. Bars sit after their dependencies on one time axis. The longest chain draws solid links. Unstarted spans omit `durationMs` and take a nominal slot without an invented duration. Click a bar to inspect it and jump to what it waits on or unblocks. One tab stop moves with the arrow keys.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="w-[480px] bg-background p-4">
        <Story />
      </div>
    ),
  ],
  args: {
    title: "Path to finish",
    headerAccessory: (
      <HelpTip label="About the path">The longest chain of dependent work sets the finish.</HelpTip>
    ),
    lanes: LANES,
    spans: SPANS,
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Running: Story = {};

export const Inspected: Story = {
  args: { defaultSelectedId: "queue", inspectActionLabel: "Open part", onInspectAction: () => {} },
};

export const Blocked: Story = {
  args: {
    spans: withStatus("queue", "attention", "Waits on a missing data source."),
    defaultSelectedId: "queue",
  },
};

export const Failed: Story = {
  args: { spans: withStatus("queue", "failed", "Stopped after the retry limit.") },
};

export const AllDone: Story = {
  args: {
    spans: SPANS.map(span => ({ ...span, status: "done", durationMs: span.durationMs ?? 9 * MIN })),
  },
};

export const ManyParts: Story = {
  args: { lanes: VOLUME_LANES, spans: VOLUME_SPANS },
  parameters: {
    docs: {
      description: {
        story: "Above ten spans the plot starts on the critical chain. The toggle shows all.",
      },
    },
  },
};

export const Empty: Story = {
  args: { spans: [], emptyMessage: "No parts planned yet." },
};

export const InspectAndFollow: Story = {
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: /^S5 Background export queue:/ }));
    await expect(canvas.getByRole("status")).toHaveTextContent("Writing retry tests");
    await userEvent.click(within(canvas.getByRole("status")).getByRole("button", { name: "S7" }));
    await expect(canvas.getByRole("status")).toHaveTextContent("Export history list");
    await userEvent.click(canvas.getByRole("button", { name: "Close path detail" }));
    await expect(canvas.queryByRole("status")).toBeNull();
  },
};
