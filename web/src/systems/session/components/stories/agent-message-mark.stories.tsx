import { useState, type ReactNode } from "react";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, userEvent, within } from "storybook/test";

import { TooltipProvider } from "@compozy/ui";

import {
  AgentMessageMarkView,
  type AgentMessageMarkFaceItem,
  type AgentMessageMarkViewProps,
} from "../agent-messages/agent-message-mark";
import type { SessionMessageParty } from "../session-messages/session-message-party";
import {
  STORY_WORKSPACE_ID,
  billingReviewer,
  crossWorkspaceSender,
  deletedSender,
  refactorBilling,
} from "../session-messages/stories/session-message-story-fixtures";

function Cell({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-2">
      <span className="font-mono text-mono-id text-faint">{label}</span>
      {children}
    </div>
  );
}

function peerParty(id: string, title: string, agentName: string): SessionMessageParty {
  return {
    sessionId: id,
    workspaceId: STORY_WORKSPACE_ID,
    title,
    agentName,
  };
}

const singleFace: readonly AgentMessageMarkFaceItem[] = [
  { key: "billing", party: refactorBilling, count: 1, firstItemKey: "item-1" },
];

const severalFaces: readonly AgentMessageMarkFaceItem[] = [
  { key: "billing", party: refactorBilling, count: 3, firstItemKey: "item-1" },
  { key: "reviewer", party: billingReviewer, count: 2, firstItemKey: "item-2" },
  { key: "docs", party: crossWorkspaceSender, count: 1, firstItemKey: "item-3" },
];

const cappedFaces: readonly AgentMessageMarkFaceItem[] = [
  { key: "s-1", party: refactorBilling, count: 4, firstItemKey: "item-1" },
  { key: "s-2", party: billingReviewer, count: 2, firstItemKey: "item-2" },
  { key: "s-3", party: crossWorkspaceSender, count: 1, firstItemKey: "item-3" },
  {
    key: "s-4",
    party: peerParty("sess-4", "API tests", "claude"),
    count: 1,
    firstItemKey: "item-4",
  },
  {
    key: "s-5",
    party: peerParty("sess-5", "Migration audit", "codex"),
    count: 1,
    firstItemKey: "item-5",
  },
  {
    key: "s-6",
    party: peerParty("sess-6", "Release notes", "gemini"),
    count: 1,
    firstItemKey: "item-6",
  },
];

const deletedFaces: readonly AgentMessageMarkFaceItem[] = [
  { key: "deleted", party: deletedSender, count: 2, firstItemKey: "item-deleted" },
  { key: "reviewer", party: billingReviewer, count: 1, firstItemKey: "item-reviewer" },
];

function MarkStatesGallery() {
  const [openAnchor, setOpenAnchor] = useState<string | null>("open");
  const toggle = (anchor: string) => setOpenAnchor(current => (current === anchor ? null : anchor));

  return (
    <TooltipProvider>
      <div className="mx-auto flex max-w-2xl flex-col gap-6 p-8">
        <Cell label="one session · 1 message">
          <AgentMessageMarkView
            anchor="one"
            firstItemKey="item-1"
            faces={singleFace}
            total={1}
            open={openAnchor === "one"}
            onToggle={() => toggle("one")}
            onSelectFace={() => setOpenAnchor("one")}
          />
        </Cell>
        <Cell label="several sessions · dots reflect message count">
          <AgentMessageMarkView
            anchor="several"
            firstItemKey="item-1"
            faces={severalFaces}
            total={6}
            open={openAnchor === "several"}
            onToggle={() => toggle("several")}
            onSelectFace={() => setOpenAnchor("several")}
          />
        </Cell>
        <Cell label="more than 6 sessions · capped at 6 faces with +2 overflow">
          <AgentMessageMarkView
            anchor="overflow"
            firstItemKey="item-1"
            faces={cappedFaces}
            total={12}
            overflowCount={2}
            open={openAnchor === "overflow"}
            onToggle={() => toggle("overflow")}
            onSelectFace={() => setOpenAnchor("overflow")}
          />
        </Cell>
        <Cell label="open · lit label and stronger rule">
          <AgentMessageMarkView
            anchor="open"
            firstItemKey="item-1"
            faces={severalFaces}
            total={6}
            open={openAnchor === "open"}
            onToggle={() => toggle("open")}
            onSelectFace={() => setOpenAnchor("open")}
          />
        </Cell>
        <Cell label="not sent · failed send stays visible">
          <AgentMessageMarkView
            anchor="not-sent"
            firstItemKey="item-1"
            faces={severalFaces}
            total={4}
            failedCount={1}
            open={openAnchor === "not-sent"}
            onToggle={() => toggle("not-sent")}
            onSelectFace={() => setOpenAnchor("not-sent")}
          />
        </Cell>
        <Cell label="deleted sender · neutral face and deleted session label">
          <AgentMessageMarkView
            anchor="deleted"
            firstItemKey="item-deleted"
            faces={deletedFaces}
            total={3}
            open={openAnchor === "deleted"}
            onToggle={() => toggle("deleted")}
            onSelectFace={() => setOpenAnchor("deleted")}
          />
        </Cell>
      </div>
    </TooltipProvider>
  );
}

const meta: Meta<typeof AgentMessageMarkView> = {
  title: "systems/session/components/AgentMessageMark",
  component: AgentMessageMarkView,
  parameters: { layout: "padded" },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const AllStates: Story = {
  render: () => <MarkStatesGallery />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByText("1 message")).toBeInTheDocument();
    await expect(canvas.getByText("+2 · 12 messages")).toBeInTheDocument();
    await expect(canvas.getByText("1 not sent")).toBeInTheDocument();
    await expect(
      canvas.getByRole("button", { name: "a deleted session, 2 messages" })
    ).toBeInTheDocument();
  },
};

function InteractiveMarkStory(args: AgentMessageMarkViewProps) {
  const [open, setOpen] = useState(args.open);
  return (
    <TooltipProvider>
      <div className="mx-auto max-w-2xl p-8">
        <AgentMessageMarkView
          {...args}
          open={open}
          onToggle={() => {
            setOpen(current => !current);
            args.onToggle();
          }}
          onSelectFace={itemKey => {
            setOpen(true);
            args.onSelectFace(itemKey);
          }}
        />
      </div>
    </TooltipProvider>
  );
}

export const InteractiveToggle: Story = {
  args: {
    anchor: "interactive",
    firstItemKey: "item-1",
    faces: severalFaces,
    total: 6,
    overflowCount: 0,
    failedCount: 0,
    open: false,
    onToggle: fn(),
    onSelectFace: fn(),
  },
  render: args => <InteractiveMarkStory {...args} />,
  play: async ({ canvasElement, args }) => {
    const canvas = within(canvasElement);
    const countButton = canvas.getByTestId("agent-message-count");
    await expect(countButton).toHaveAttribute("aria-expanded", "false");
    await userEvent.click(countButton);
    await expect(countButton).toHaveAttribute("aria-expanded", "true");
    await expect(args.onToggle).toHaveBeenCalledTimes(1);
    await userEvent.click(canvas.getByRole("button", { name: "Billing reviewer, 2 messages" }));
    await expect(args.onSelectFace).toHaveBeenCalledWith("item-2");
  },
};
