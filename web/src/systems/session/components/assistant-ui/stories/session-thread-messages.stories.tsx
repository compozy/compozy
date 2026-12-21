import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse } from "msw";
import { expect, fn, within } from "storybook/test";

import { SessionThread } from "@/components/assistant-ui/session-thread";
import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import { SessionChatRuntimeProvider } from "@/systems/session/components/session-chat-runtime-provider";
import { primarySessionFixture } from "@/systems/session/mocks";
import {
  billingPeer,
  sentRepliesTranscript,
  interleavedExchangesTranscript,
  swarmAndOperatorTranscript,
} from "@/systems/session/mocks/session-message-transcripts";
import type { TranscriptMessage } from "@/systems/session/types";
import { baseArgs } from "./session-thread-story-runtime";
import { transcriptPayload } from "./session-thread-story-transcripts";

const workspaceId = primarySessionFixture.workspace_id ?? "ws_alpha";

const meta = {
  title: "systems/session/components/assistant-ui/SessionThreadMessages",
  component: SessionThread,
  args: { ...baseArgs, workspaceId, statusSession: primarySessionFixture },
  parameters: { layout: "fullscreen" },
  decorators: [
    Story => (
      <SessionChatRuntimeProvider sessionId={primarySessionFixture.id} workspaceId={workspaceId}>
        <div className="flex h-dvh w-full flex-col bg-background">
          <Story />
        </div>
      </SessionChatRuntimeProvider>
    ),
  ],
} satisfies Meta<typeof SessionThread>;

export default meta;
type Story = StoryObj<typeof meta>;

function messages(transcript: TranscriptMessage[]) {
  return storybookMswParameters({
    session: [
      compozyApiMock.get("/api/workspaces/{workspace_id}/sessions/{session_id}/transcript", () =>
        HttpResponse.json(transcriptPayload(transcript))
      ),
      compozyApiMock.get("/api/workspaces/{workspace_id}/sessions/{session_id}", ({ params }) =>
        HttpResponse.json({
          session: params.session_id === billingPeer.id ? billingPeer : primarySessionFixture,
        })
      ),
    ],
  });
}

export const SwarmAndOperator: Story = {
  parameters: messages(swarmAndOperatorTranscript),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByRole("article", { name: "Automated message from Swarm" })
    ).toBeVisible();
    await expect(canvas.getAllByTestId("user-message-bubble")).toHaveLength(1);
    await expect(canvas.getAllByTestId("user-message-steer-meta")).toHaveLength(1);
  },
};

export const InterleavedExchanges: Story = {
  parameters: messages(interleavedExchangesTranscript),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByRole("article", { name: "Sent to Billing reviewer, replied" })
    ).toBeVisible();
    await expect(
      await canvas.findByRole("article", { name: "Message from Billing reviewer" })
    ).toBeVisible();
    await expect(
      await canvas.findByRole("article", { name: "Reply from Billing reviewer, completed" })
    ).toBeVisible();
  },
};

export const SentReplies: Story = {
  args: { subagentNavigation: { openSession: fn() } },
  parameters: messages(sentRepliesTranscript),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(await canvas.findByText("Interim reply")).toBeVisible();
    await expect(canvas.getAllByTestId("session-sent-replies")).toHaveLength(2);
  },
};
