import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse } from "msw";
import { fn } from "storybook/test";

import { CenteredSurface } from "@/storybook/story-layout";
import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import { primarySessionFixture } from "@/systems/session/mocks";
import { billingPeer, swarmNotice } from "@/systems/session/mocks/session-message-transcripts";

import type { SessionTranscriptOutlineResponse } from "../../types";
import { SessionMessageTrail } from "../session-message-trail";

const OUTLINE_ROUTE = "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/outline";

const ASKS = [
  "Refactor the flaky manager tests — the lifecycle ones first",
  "Only touch the lifecycle tests, skip the store package",
  "Now make the same change in the store package",
  "Ship it with tests",
  "Also update the changelog",
  "Open a draft PR",
];

function outline(count: number): SessionTranscriptOutlineResponse {
  return {
    entries: Array.from({ length: count }, (_, index) => ({
      at: new Date(Date.UTC(2026, 8, 6, 14, index % 60)).toISOString(),
      preview: ASKS[index % ASKS.length]!,
      reply_preview:
        index === count - 1
          ? ""
          : "Understood — the store package is untouched. The lifecycle tests now wait on the manager's settle signal instead of sleeping; 14 updated, all green with -count=5.",
      sequence: (index + 1) * 10,
      turn_id: `turn-${index + 1}`,
    })),
  };
}

function outlineHandler(response: SessionTranscriptOutlineResponse) {
  return storybookMswParameters({
    session: [compozyApiMock.get(OUTLINE_ROUTE, () => HttpResponse.json(response))],
  });
}

/**
 * The message trail (S9): a 28px rail with one tick per sent message from the
 * daemon's outline. Layout depends only on the count and the pane height;
 * hover/focus shows what was asked and the final reply; the host owns the jump.
 */
const meta: Meta<typeof SessionMessageTrail> = {
  title: "systems/session/components/SessionMessageTrail",
  component: SessionMessageTrail,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Each tick represents a sent message. Hover or focus to see the recorded sender, the message and its final reply. Arrow keys move between ticks. Enter jumps to the message.",
      },
    },
  },
  decorators: [
    Story => (
      <CenteredSurface>
        <div className="relative flex h-80 w-full max-w-3xl items-center justify-end rounded-lg border border-line bg-canvas p-3">
          <Story />
        </div>
      </CenteredSurface>
    ),
  ],
  args: {
    onJumpToSequence: fn(),
    paneHeightPx: 300,
    sessionId: primarySessionFixture.id,
    viewportTopSequence: 25,
    visibleRange: { from: 20, to: 45 },
    workspaceId: primarySessionFixture.workspace_id!,
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** VC-04 — six sent messages: anchor on the second, the third and fourth in view. */
export const FewTicks: Story = {
  parameters: outlineHandler(outline(6)),
};

/** Focus the second tick, then move down to compare the notice with an identical manual prompt. */
export const MixedOrigins: Story = {
  parameters: outlineHandler({
    entries: [
      {
        sequence: 10,
        turn_id: "billing",
        at: "2026-12-11T19:10:00Z",
        preview: "Check how retries share the billing budget.",
        reply_preview: "I’ll ask the billing reviewer.",
        origin: {
          kind: "component",
          provenance: "component:ext.billing",
          title_at_send: "Billing report",
        },
      },
      {
        sequence: 20,
        turn_id: "budget",
        at: "2026-12-11T19:11:00Z",
        preview: "All requests share one retry budget per job.",
        reply_preview: "I’ll document that limit in the runbook.",
        origin: {
          kind: "session",
          session_id: billingPeer.id,
          title_at_send: billingPeer.name,
        },
      },
      {
        sequence: 30,
        turn_id: "notice",
        at: "2026-12-11T19:12:00Z",
        preview: swarmNotice,
        reply_preview: "The reviewer stopped. I’ll check the feed.",
        origin: { kind: "extension", provenance: "extension:swarm" },
      },
      {
        sequence: 40,
        turn_id: "manual",
        at: "2026-12-11T19:13:00Z",
        preview: swarmNotice,
        reply_preview: "",
        origin: { kind: "operator" },
      },
    ],
  }),
};

/** Twenty-four messages: the gap has shrunk, nothing is compressed yet. */
export const ManyTicks: Story = {
  parameters: outlineHandler(outline(24)),
};

/** VC-05 — sixty messages spread proportionally across the pane share; hover to magnify. */
export const Dense: Story = {
  args: { paneHeightPx: 220 },
  parameters: outlineHandler(outline(60)),
};
