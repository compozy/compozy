import { baseArgs } from "./session-thread-story-runtime";
import { primarySessionFixture } from "@/systems/session/mocks";
import { continuedSessionFixture } from "@/systems/session/mocks/derive-fixtures";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { SessionThread } from "@/components/assistant-ui/session-thread";
import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import { HttpResponse } from "msw";
import { expect, userEvent, within } from "storybook/test";
import { SessionOriginContext, sessionInheritedView } from "@/systems/session";
import { SessionChatRuntimeProvider } from "@/systems/session/components/session-chat-runtime-provider";
import type { SessionPayload, TranscriptMessage } from "@/systems/session/types";

import { transcriptPayload } from "./session-thread-story-transcripts";

const storyWorkspaceId = primarySessionFixture.workspace_id ?? "ws_alpha";

function textMessage(id: string, role: "user" | "assistant", text: string): TranscriptMessage {
  return { id, role, parts: [{ type: "text", text, state: "done" }] };
}

/** The newest entries the move copied: the copy budget left the older ones out. */
const copiedTranscript: TranscriptMessage[] = [
  textMessage(
    "story_moved_user_1",
    "user",
    "The checkout spec still fails one run in five. Find out why."
  ),
  textMessage(
    "story_moved_assistant_1",
    "assistant",
    "The spec waits on a fixed timeout before the payment frame loads. On a slow run the frame is not ready yet, so the click lands on nothing."
  ),
  textMessage(
    "story_moved_user_2",
    "user",
    "Replace the timeout with a wait for the frame, then run the e2e suite on the devbox."
  ),
];

/** The first turn on the target, after the move. */
const ownTranscript: TranscriptMessage[] = [
  textMessage(
    "story_moved_assistant_2",
    "assistant",
    "The spec now waits for the payment frame. The full e2e suite passed 20 runs in a row on devbox."
  ),
];

/**
 * A moved copy on the target (`_uiux.md` S7): target registration writes `derivation.kind = "move"`
 * and a transcript the copy budget cut, so `sessionInheritedView` reads the omitted count.
 */
const movedCopy: SessionPayload = (() => {
  const base = continuedSessionFixture();
  return {
    ...base,
    id: primarySessionFixture.id,
    lineage: {
      ...base.lineage!,
      kind: "move",
      parent_session_id: "",
      root_session_id: "",
      origin_agent_name: "",
    },
    derivation: {
      kind: "move",
      source_session_id: "sess_on_macbook",
      seed: "replay",
      first_prompt: "",
      inherited_message_count: copiedTranscript.length,
      replay_message_count: copiedTranscript.length,
      replay_omitted_count: 0,
      copy_omitted_count: 128,
    },
  };
})();

/**
 * The moved copy's earlier conversation: the session reads the transcript the move copied into it,
 * so the block always loads, and says how many older items the copy left out.
 */
const meta: Meta<typeof SessionThread> = {
  title: "systems/session/components/assistant-ui/SessionThreadMovedCopy",
  component: SessionThread,
  parameters: {
    layout: "fullscreen",
    ...storybookMswParameters({
      session: [
        compozyApiMock.get("/api/workspaces/{workspace_id}/sessions/{session_id}/transcript", () =>
          HttpResponse.json(transcriptPayload(ownTranscript))
        ),
        compozyApiMock.get(
          "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/inherited",
          () => HttpResponse.json(transcriptPayload(copiedTranscript))
        ),
      ],
    }),
    docs: {
      description: {
        component:
          "A session that moved to another computer reads its earlier conversation from the copy it received (`_uiux.md` S7). Over the transcript budget, the block says how many earlier items were not copied.",
      },
    },
  },
  decorators: [
    Story => (
      <SessionChatRuntimeProvider sessionId={movedCopy.id} workspaceId={storyWorkspaceId}>
        <SessionOriginContext
          value={{
            origin: null,
            onOpenSource: () => undefined,
            inherited: sessionInheritedView(movedCopy, storyWorkspaceId),
          }}
        >
          <div className="flex h-[640px] w-full flex-col border border-line bg-background">
            <Story />
          </div>
        </SessionOriginContext>
      </SessionChatRuntimeProvider>
    ),
  ],
};

export default meta;

type Story = StoryObj<typeof meta>;

/** Truncated copy, expanded: the copied rows under the line that counts what was left out. */
export const EarlierItemsNotCopied: Story = {
  args: baseArgs,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByTestId("session-inherited-toggle"));
    await expect(await canvas.findByTestId("session-inherited-not-copied")).toHaveTextContent(
      "128 earlier items were not copied."
    );
    await expect(await canvas.findByTestId("session-inherited-messages")).toBeVisible();
  },
};
