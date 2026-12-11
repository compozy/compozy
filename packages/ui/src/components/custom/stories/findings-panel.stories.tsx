import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, within } from "storybook/test";

import { AgentAvatar } from "../agent-avatar";
import { FindingsPanel, type FindingRecord, type FindingsActor } from "../findings-panel";
import { HelpTip } from "../help-tip";

const ACTORS: readonly FindingsActor[] = [
  {
    id: "sec",
    name: "Security review",
    avatar: (
      <AgentAvatar
        appearance={{ avatar: "generated", seed: "sec" }}
        label="Security review"
        quietIdle
        size={22}
      />
    ),
    step: "Reading the download routes",
    done: 4,
    total: 6,
    status: "running",
  },
  {
    id: "api",
    name: "API review",
    avatar: (
      <AgentAvatar
        appearance={{ avatar: "generated", seed: "api" }}
        label="API review"
        quietIdle
        size={22}
      />
    ),
    done: 6,
    total: 6,
    status: "done",
  },
];

const FINDINGS: readonly FindingRecord[] = [
  {
    id: "f1",
    actorId: "sec",
    severity: "blocker",
    disposition: "sent_back",
    title: "Download links never expire",
    summary: "Anyone who gets a link can download the export at any time.",
    repairStatus: "Being fixed in Download endpoints since 13:20",
    evidence: "GET /exports/42/download -> 200 after 30 days",
    location: "internal/export/routes.go:88",
    reference: "Requirement 4",
    timeLabel: "13:18",
  },
  {
    id: "f2",
    actorId: "api",
    severity: "blocker",
    disposition: "open",
    title: "Signed link lifetime is unbounded",
    summary: "The signer accepts a zero expiry.",
    location: "internal/export/routes.go:88",
  },
  {
    id: "f3",
    actorId: "api",
    severity: "nit",
    disposition: "fixed",
    title: "Rename the handler to match the route",
  },
  {
    id: "f4",
    actorId: "sec",
    severity: "deferred",
    disposition: "open",
    title: "Add a per-user rate limit",
    summary: "Out of scope for the first release.",
  },
];

const meta: Meta<typeof FindingsPanel> = {
  title: "components/custom/FindingsPanel",
  component: FindingsPanel,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Actor progress rows plus a filterable findings feed. Press an actor to filter by it, filter by severity, or show only spots that several actors flagged (`overlapKey`, else `location`). A finding expands to its explanation, repair line and collapsed technical details. Read-only: no control changes a finding.",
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
    actors: ACTORS,
    findings: FINDINGS,
    headerAccessory: (
      <HelpTip label="About findings">
        When two reviewers flag the same spot on their own, it is marked as Both agree.
      </HelpTip>
    ),
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const OpenBlockers: Story = {};

export const FindingExpanded: Story = {
  args: { defaultExpandedId: "f1" },
};

export const ActorFiltered: Story = {
  args: { defaultActorId: "api" },
};

export const AgreementOnly: Story = {
  args: { defaultAgreedOnly: true },
};

export const AllVerified: Story = {
  args: {
    actors: ACTORS.map((actor): FindingsActor => ({ ...actor, status: "done", done: actor.total })),
    findings: FINDINGS.map((finding): FindingRecord => ({ ...finding, disposition: "verified" })),
  },
};

export const NotStarted: Story = {
  args: {
    actors: ACTORS.map((actor): FindingsActor => ({
      ...actor,
      status: "running",
      done: 0,
      step: undefined,
    })),
    findings: [],
  },
};

const VOLUME_FINDINGS: FindingRecord[] = Array.from({ length: 30 }, (_, idx): FindingRecord => ({
  id: `v${idx}`,
  actorId: idx % 2 === 0 ? "sec" : "api",
  severity: idx % 5 === 0 ? "blocker" : idx % 3 === 0 ? "deferred" : "nit",
  disposition: idx % 4 === 0 ? "open" : "verified",
  title:
    idx % 7 === 0
      ? `Finding ${idx} with a long plain title that needs two lines in a narrow panel`
      : `Finding ${idx}`,
  location: `internal/module/file_${idx % 9}.go:${10 + (idx % 9)}`,
}));

export const Volume: Story = {
  args: { findings: VOLUME_FINDINGS, maxVisible: 8 },
};

export const FilterBySeverity: Story = {
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "Later" }));
    const list = canvas.getByRole("list");
    await expect(within(list).getAllByRole("button")).toHaveLength(1);
    await expect(within(list).getByText("Add a per-user rate limit")).toBeVisible();
  },
};
