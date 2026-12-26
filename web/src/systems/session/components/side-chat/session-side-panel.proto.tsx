import { Eyebrow, PageContent } from "@compozy/ui";

import { definePrototype, type PrototypeProps } from "@protohq/cli";
import type { ReactNode } from "react";

import { SessionThreadSkeleton } from "@/components/assistant-ui/session-thread-skeleton";
import { UserMessageBubble } from "@/components/assistant-ui/user-message-bubble";

import { sideChatPanelToggle } from "../../lib/session-side";
import {
  sideChatAnsweringFixture,
  sideChatHeaderModelFixture,
  sideChatListFixture,
  sideChatLongListFixture,
  sideChatMainSessionFixture,
  sideChatPermissionFixture,
  sideChatQuestionFixture,
  sideChatStoppedFixture,
} from "../../mocks/side-chat-fixtures";
import { SessionPanelToggle } from "../session-panel-toggle";
import { SessionSideCloseDialog } from "./session-side-close-dialog";
import { SessionSideDeleteDialog } from "./session-side-delete-dialog";
import { SessionSideHeader } from "./session-side-header";
import type { SessionSideHeaderModel } from "./session-side-header-model";
import { SessionSidePanelBody, type SessionSidePanelBodyState } from "./session-side-panel-body";

export const meta = definePrototype({
  title: "Side chat panel",
  spec: "side-chat-v2",
  surface: "S1",
  route: "/sessions/$id",
  roles: ["operator", "viewer"],
  states: [
    { id: "draft", label: "New side chat draft" },
    { id: "opening", label: "Question sent, side chat opening" },
    { id: "failed", label: "Open failed with Edit and Retry" },
    { id: "answering", label: "Answering" },
    { id: "permission", label: "Side permission pending" },
    { id: "rename", label: "Inline rename" },
    { id: "stopped", label: "Stopped, resumes on send" },
    { id: "empty", label: "No open side chats" },
    { id: "close-confirm", label: "Close while answering" },
    { id: "delete", label: "Delete side chat" },
    { id: "delete-conflict", label: "Delete after new subagents" },
    { id: "viewer", label: "Viewer, read-only" },
    { id: "long-switcher", label: "Long switcher" },
    { id: "toggle", label: "Head toggle states" },
  ],
});

const ignore = () => undefined;

interface Scenario {
  header: SessionSideHeaderModel;
  body: SessionSidePanelBodyState;
  closeConfirm?: boolean;
  delete?: "confirm" | "conflict";
}

const thread: SessionSidePanelBodyState = { kind: "thread", thread: <SessionThreadSkeleton /> };
const draftTab = {
  id: "draft-1",
  title: "Draft",
  agentName: sideChatMainSessionFixture.agent_name,
};
const draftHeader = sideChatHeaderModelFixture({
  drafts: [draftTab],
  current: { kind: "draft", draft: draftTab },
  onDiscardDraft: ignore,
});

/** The sent message without the transcript's directives, which reach the daemon. */
function SentQuestion({ text, notice }: { text: string; notice: ReactNode }) {
  return (
    <div className="flex w-full min-w-0 justify-end pt-1 pb-transcript-turn-gap">
      <div className="flex max-w-[80%] min-w-0 flex-col items-end gap-transcript-meta-gap">
        <UserMessageBubble>{text}</UserMessageBubble>
        {notice}
      </div>
    </div>
  );
}

function draftBody(sent: { message: string; error: string | null } | null) {
  return {
    kind: "draft",
    hero: {
      agentName: sideChatMainSessionFixture.agent_name,
      agent: undefined,
      provider: "claude",
      modelLabel: "Opus 5.5",
      quoted: false,
    },
    question: sent
      ? {
          error: sent.error,
          render: (notice: ReactNode) => <SentQuestion notice={notice} text={sent.message} />,
        }
      : null,
    onRetry: ignore,
    onEdit: ignore,
    readOnly: false,
    composer: null,
  } satisfies SessionSidePanelBodyState;
}

function sideHeader(
  side = sideChatAnsweringFixture,
  overrides: Partial<SessionSideHeaderModel> = {}
) {
  return sideChatHeaderModelFixture({ current: { kind: "side", side }, ...overrides });
}

const scenarios: Record<string, Scenario> = {
  draft: { header: draftHeader, body: draftBody(null) },
  opening: {
    header: draftHeader,
    body: draftBody({ message: sideChatQuestionFixture, error: null }),
  },
  failed: {
    header: draftHeader,
    body: draftBody({ message: sideChatQuestionFixture, error: "Couldn't open the side chat." }),
  },
  answering: { header: sideHeader(), body: thread },
  permission: {
    header: sideHeader(sideChatPermissionFixture, {
      sides: [sideChatPermissionFixture, ...sideChatListFixture],
    }),
    body: thread,
  },
  rename: { header: sideHeader(sideChatAnsweringFixture, { renaming: true }), body: thread },
  stopped: {
    header: sideHeader(sideChatStoppedFixture),
    body: { ...thread, stopped: true },
  },
  empty: {
    header: sideChatHeaderModelFixture({ sides: [], current: null }),
    body: { kind: "empty", readOnly: false, onNew: ignore },
  },
  "close-confirm": { header: sideHeader(), body: thread, closeConfirm: true },
  delete: { header: sideHeader(), body: thread, delete: "confirm" },
  "delete-conflict": { header: sideHeader(), body: thread, delete: "conflict" },
  viewer: { header: sideHeader(sideChatAnsweringFixture, { readOnly: true }), body: thread },
  "long-switcher": {
    header: sideHeader(sideChatLongListFixture[0]!, { sides: sideChatLongListFixture }),
    body: thread,
  },
};

const deleteTarget = { ...sideChatAnsweringFixture, owned_subagent_count: 3 };

function SidePanel({ scenario }: { scenario: Scenario }) {
  return (
    <PageContent
      className="flex h-[640px] max-w-md flex-col border-l border-line"
      density="compact"
    >
      <SessionSideHeader model={scenario.header} />
      <SessionSidePanelBody state={scenario.body} />
      <SessionSideCloseDialog
        closing={false}
        onConfirm={ignore}
        onOpenChange={ignore}
        open={scenario.closeConfirm === true}
      />
      <SessionSideDeleteDialog
        confirmedSubagentCount={scenario.delete === "conflict" ? 1 : null}
        deleting={false}
        hasDraft
        onConfirm={ignore}
        onOpenChange={ignore}
        side={scenario.delete ? deleteTarget : null}
      />
    </PageContent>
  );
}

export default function SessionSidePanelPrototype({ state }: PrototypeProps) {
  if (state === "toggle") {
    return (
      <PageContent className="flex max-w-sm flex-col items-start gap-3" density="compact">
        <Eyebrow>No side chats</Eyebrow>
        <SessionPanelToggle {...sideChatPanelToggle("en")} onToggle={ignore} open={false} />
        <Eyebrow>Three side chats</Eyebrow>
        <SessionPanelToggle
          {...sideChatPanelToggle("en")}
          count={3}
          onToggle={ignore}
          open={false}
        />
        <Eyebrow>A side chat needs you</Eyebrow>
        <SessionPanelToggle
          {...sideChatPanelToggle("en")}
          attention
          count={4}
          onToggle={ignore}
          open={false}
        />
        <Eyebrow>Panel open</Eyebrow>
        <SessionPanelToggle {...sideChatPanelToggle("en")} count={3} onToggle={ignore} open />
      </PageContent>
    );
  }
  return <SidePanel scenario={scenarios[state] ?? scenarios.answering!} />;
}
