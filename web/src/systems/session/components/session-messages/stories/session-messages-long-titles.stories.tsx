import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, within } from "storybook/test";

import { SessionDirectiveText } from "@/components/assistant-ui/session-directive-text";

import { SessionMessageCard } from "../session-message-card";
import { SessionReplyCard } from "../session-reply-card";
import { SessionSentCard } from "../session-sent-card";
import {
  ANSWER,
  QUESTION,
  at,
  longTitleCrossWorkspace,
  longTitleTarget,
  refactorBilling,
} from "./session-message-story-fixtures";

const onOpen = fn();

function Text({ children }: { children: string }) {
  return <SessionDirectiveText text={children} directives={[]} />;
}

function Width({ label, className, testId }: { label: string; className: string; testId: string }) {
  return (
    <div className="flex flex-col gap-2">
      <span className="font-mono text-mono-id text-faint">{label}</span>
      <div className={`flex flex-col gap-3 ${className}`} data-testid={testId}>
        <LongTitleCards />
      </div>
    </div>
  );
}

/** #1097: a long title ellipsizes in the middle column; chips, reply state and time stay whole. */
function LongTitleCards() {
  return (
    <>
      <SessionSentCard
        target={longTitleTarget}
        callState="sent"
        mode="steer"
        text="Converse em português brasileiro; artefatos em inglês."
        error={null}
        reply="waiting"
        timestampMs={at(0)}
        onOpenTarget={onOpen}
      />
      <SessionSentCard
        target={{ ...longTitleTarget, title: null }}
        callState="sent"
        mode="queue"
        text={QUESTION}
        error={null}
        reply="completed"
        timestampMs={at(0)}
        onOpenTarget={onOpen}
      />
      <SessionMessageCard
        sender={longTitleCrossWorkspace}
        delivery="steered"
        replyRequested
        timestampMs={at(1)}
        onOpenSender={onOpen}
      >
        <Text>{QUESTION}</Text>
      </SessionMessageCard>
      <SessionMessageCard
        sender={longTitleTarget}
        delivery={null}
        replyRequested={false}
        timestampMs={at(2)}
      >
        <Text>{QUESTION}</Text>
      </SessionMessageCard>
      <SessionReplyCard
        target={longTitleTarget}
        outcome="completed"
        text={ANSWER}
        truncated={false}
        timestampMs={at(3)}
        onOpenTarget={onOpen}
      />
    </>
  );
}

function LongTitleStates() {
  return (
    <div className="flex flex-col gap-8 p-8">
      <Width label="narrow · 360px" className="w-[360px]" testId="long-title-narrow" />
      <Width
        label="wide · 720px column, card at its 560px max"
        className="w-[720px]"
        testId="long-title-wide"
      />
    </div>
  );
}

const meta: Meta = {
  title: "systems/session/components/session-messages/SessionMessages/LongTitles",
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "#1097: a session title longer than the card's middle column ellipsizes on the Sent to, From and Reply from cards; the verb, chips, reply state and time keep their size.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const LongTitles: Story = {
  tags: ["play-fn"],
  render: () => <LongTitleStates />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    for (const width of ["long-title-narrow", "long-title-wide"]) {
      const column = within(canvas.getByTestId(width));
      const card = column.getByRole("article", {
        name: `Message from ${longTitleCrossWorkspace.title}`,
      });
      const header = within(card);
      const link = header.getByTestId("session-message-party-link");
      const title = within(link).getByText(longTitleCrossWorkspace.title!);
      const linkBounds = link.getBoundingClientRect();
      const workspace = header
        .getByTestId("session-message-party-workspace")
        .getBoundingClientRect();
      const cardBounds = card.getBoundingClientRect();
      // A zero-width link can still have an accessible name and report overflow.
      await expect(title.clientWidth).toBeGreaterThan(0);
      await expect(title.scrollWidth).toBeGreaterThan(title.clientWidth);
      await expect(linkBounds.right).toBeLessThanOrEqual(workspace.left);
      for (const item of [
        header.getByText("Steered"),
        header.getByText("Reply requested"),
        header.getByTestId("session-message-time"),
      ]) {
        const bounds = item.getBoundingClientRect();
        await expect(bounds.right).toBeLessThanOrEqual(cardBounds.right);
        await expect(bounds.top >= linkBounds.bottom || bounds.left >= workspace.right).toBe(true);
      }
    }
  },
};

const sendError =
  "Cannot reach session sess_6bd41cd3712b4acf92af23aab4c861d8. Check the session ID and try again.";

/** The sender must stay actionable when delivery, reply request and time all compete for space. */
export const CompactHeaders: Story = {
  tags: ["play-fn"],
  render: () => (
    <div className="flex w-full max-w-80 flex-col gap-3 p-2">
      {(["steered", "interrupted"] as const).map(delivery => (
        <SessionMessageCard
          key={delivery}
          sender={refactorBilling}
          delivery={delivery}
          replyRequested
          timestampMs={at(4)}
          onOpenSender={onOpen}
        >
          <Text>{QUESTION}</Text>
        </SessionMessageCard>
      ))}
      <div className="flex flex-col gap-3" dir="rtl">
        <LongTitleCards />
        <SessionSentCard
          target={longTitleTarget}
          callState="failed"
          mode="queue"
          text={QUESTION}
          error={sendError}
          reply="none"
          timestampMs={at(5)}
          onOpenTarget={onOpen}
        />
      </div>
    </div>
  ),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await canvasElement.ownerDocument.fonts.ready;
    const senders = canvas.getAllByRole("button", { name: "Refactor billing" });
    await expect(senders).toHaveLength(2);
    const failure = canvas.getByText(sendError);
    await expect(getComputedStyle(failure).direction).toBe("ltr");
    await expect(failure.scrollWidth).toBeLessThanOrEqual(failure.clientWidth);
    await expect(failure.scrollHeight).toBeLessThanOrEqual(failure.clientHeight);
    for (const card of canvas.getAllByRole("article")) {
      const header = within(card);
      const link = header.queryByTestId("session-message-party-link")?.getBoundingClientRect();
      if (link) {
        await expect(link.width).toBeGreaterThanOrEqual(24);
        await expect(link.height).toBeGreaterThanOrEqual(24);
      }
      const bounds = card.getBoundingClientRect();
      const time = header.getByTestId("session-message-time");
      const labels = header.queryAllByTestId(
        /^session-(message-chip|sent-reply-state|reply-outcome)$/
      );
      for (const item of [time, ...labels]) {
        await expect(item).toBeVisible();
        const rect = item.getBoundingClientRect();
        await expect(rect.left).toBeGreaterThanOrEqual(bounds.left);
        await expect(rect.right).toBeLessThanOrEqual(bounds.right);
        if (link && rect.top < link.bottom && rect.bottom > link.top) {
          await expect(rect.right <= link.left || rect.left >= link.right).toBe(true);
        }
      }
    }
  },
};
