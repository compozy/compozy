import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, within } from "storybook/test";

import { ActivityLog, type ActivityLogEntry } from "../activity-log";
import { HelpTip } from "../help-tip";

const ENTRIES: readonly ActivityLogEntry[] = [
  { id: "e1", action: "Approved the plan and started work", timeLabel: "12:50" },
  {
    id: "e2",
    actor: "API worker",
    action: "Started building",
    subject: "Endpoints",
    thread: "api",
    timeLabel: "12:52",
  },
  {
    id: "e3",
    actor: "Web worker",
    action: "Started building",
    subject: "Table",
    thread: "web",
    timeLabel: "12:53",
  },
  {
    id: "e4",
    actor: "API worker",
    action: "Finished",
    subject: "Endpoints",
    thread: "api",
    timeLabel: "13:10",
  },
  {
    id: "e5",
    action: "Combined",
    subject: "Endpoints",
    after: "into the shared branch",
    merges: ["api"],
    timeLabel: "13:12",
    detail: "Squash commit e12f94b from feat/api (3 files, +120 -8).",
  },
  {
    id: "e6",
    actor: "Security review",
    action: "Sent back for a fix:",
    subject: "Table",
    quote: "The download link never expires.",
    status: "attention",
    thread: "web",
    timeLabel: "13:20",
  },
  {
    id: "e7",
    action: "Combined",
    subject: "Table",
    merges: ["web"],
    status: "running",
    timeLabel: "13:31",
  },
];

const meta: Meta<typeof ActivityLog> = {
  title: "components/custom/ActivityLog",
  component: ActivityLog,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Plain-language activity story. Entries with `thread` fork onto a side rail from the main entry above them and join the first later main entry that lists the thread in `merges`. Entries with `detail` expand on click; the others are plain text.",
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
  args: { entries: ENTRIES, title: "History" },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  args: {
    headerAccessory: (
      <HelpTip label="About history">
        Side rails show parallel work that forks off and joins back when it is combined.
      </HelpTip>
    ),
  },
};

export const Statuses: Story = {
  args: {
    title: "Statuses",
    entries: [
      { id: "s1", action: "Finished the build", timeLabel: "09:00" },
      { id: "s2", action: "Running the checks", status: "running", timeLabel: "09:02" },
      { id: "s3", action: "Waiting for an answer", status: "attention", timeLabel: "09:04" },
      { id: "s4", action: "Stopped after 3 tries", status: "failed", timeLabel: "09:06" },
    ],
  },
};

export const ReplaySummary: Story = {
  args: { entries: ENTRIES.slice(0, 4), summary: "Up to 13:10" },
};

export const Empty: Story = {
  args: { entries: [], emptyMessage: "No activity yet." },
};

const VOLUME_ENTRIES: ActivityLogEntry[] = Array.from(
  { length: 60 },
  (_, idx): ActivityLogEntry => {
    const thread = `t${Math.floor(idx / 5)}`;
    const isMain = idx % 5 === 0;
    return isMain
      ? {
          id: `v${idx}`,
          action: idx === 0 ? "Started the run" : "Combined",
          subject: idx === 0 ? undefined : `Part with a long plain-language name ${idx / 5}`,
          merges: idx === 0 ? undefined : [`t${idx / 5 - 1}`],
          timeLabel: `${String(10 + Math.floor(idx / 6)).padStart(2, "0")}:${String((idx * 7) % 60).padStart(2, "0")}`,
        }
      : {
          id: `v${idx}`,
          actor: `Worker ${(idx % 3) + 1}`,
          action: "Updated",
          subject: `step ${idx % 5}`,
          thread,
        };
  }
);

export const Volume: Story = {
  args: { entries: VOLUME_ENTRIES, summary: "60 events" },
};

export const ExpandDetail: Story = {
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const toggle = canvas.getByRole("button", { name: /Combined\s*Endpoints/ });
    await userEvent.click(toggle);
    await expect(toggle).toHaveAttribute("aria-expanded", "true");
    await expect(canvas.getByText(/Squash commit e12f94b/)).toBeVisible();
  },
};
