/**
 * Screen 04 — Send to session (`transcript-components-04-send-to-session`, surface S5).
 *
 * All 7 states inside the real CompozyOS session window chrome:
 * 1. `dialog` — `ConfirmDialog` ("Send this message?") over the full session window
 * 2. `long-text` — 40-line mono message scrolling cleanly at whole lines with bottom fade & hairline
 * 3. `sending` — Send pending (solid primary button holds exact width with spinner)
 * 4. `busy-dialog` — busy confirmation dialog open with the "will queue" warning note (F28)
 * 5. `busy-session` — session running with queued input strip above the composer
 * 6. `stale` — newer live frame arrived (1 failed → 2 failed) with "Updated just now" warning note
 * 7. `sent` — bottom-anchored transcript showing sent bubble, `"via CI run"` chip, and agent reply
 */
import { definePrototype, protoHref, setParam, type PrototypeProps } from "@protohq/cli";
import { useState } from "react";

import { ComponentBlockView } from "../transcript-components-shared/component-block-view";
import {
  DraftSessionQueueStrip,
  type DraftQueuedPrompt,
} from "../transcript-components-shared/draft-queue-strip";
import {
  CI_FAILURE_SUMMARY_TEXT,
  CI_RUN_TIMELINE,
  GITHUB_PROVENANCE,
} from "../transcript-components-shared/fixtures";
import { SendToSessionDialog } from "../transcript-components-shared/send-to-session-dialog";
import {
  AgentTurn,
  TranscriptSessionFrame,
  TranscriptToolRow,
  UserTurn,
  UserTurnWithProvenance,
  WorkingLine,
} from "../transcript-components-shared/session-transcript-frame";
import type { TranscriptAction } from "../transcript-components-shared/types";
import {
  GITHUB_GET_RUN_INPUT,
  GITHUB_GET_RUN_RESULT,
} from "../transcript-components-01-tool-cards/tool-payloads";
import { LONG_CI_FAILURE_MESSAGE } from "./long-message";

export const meta = definePrototype({
  title: "Send to session",
  spec: "transcript-components",
  surface: "S5",
  route: "/sessions/sess-checkout-flake",
  states: [
    { id: "dialog", label: "Confirm dialog" },
    { id: "long-text", label: "Long message (scrolls at 240 px)" },
    { id: "sending", label: "Sending pending" },
    { id: "busy-dialog", label: "Busy session (confirm dialog)" },
    { id: "busy-session", label: "Busy session (queued)" },
    { id: "stale", label: "Stale live frame" },
    { id: "sent", label: "Sent with provenance chip" },
  ],
});

const INITIAL_QUEUED_PROMPTS: readonly DraftQueuedPrompt[] = [
  {
    id: "in_ci_4821",
    position: 1,
    text: CI_FAILURE_SUMMARY_TEXT,
  },
];

function BusyDialogTurn() {
  return (
    <TranscriptSessionFrame
      isRunning
      overlay={
        <SendToSessionDialog
          busy
          message={CI_FAILURE_SUMMARY_TEXT}
          onCancel={() =>
            window.location.assign(
              protoHref("transcript-components-03-live-and-actions", "live-updated")
            )
          }
          onConfirm={() => setParam("state", "busy-session")}
          open
          sourceLabel="CI run"
        />
      }
      prFacts={CI_RUN_TIMELINE.settledFailed.prFacts}
    >
      <UserTurn>
        Check CI run #4821 on fix/checkout-flake and inspect the Playwright shard timing.
      </UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <TranscriptToolRow
          attached={
            <ComponentBlockView
              block={CI_RUN_TIMELINE.settledFailed.block}
              live={{ status: "connected" }}
              provenance={GITHUB_PROVENANCE}
            />
          }
          extensionId="github"
          extensionTitle="GitHub Actions"
          input={GITHUB_GET_RUN_INPUT}
          preview="github.get_run · #4821"
          result={GITHUB_GET_RUN_RESULT}
          toolName="ext__github__get_run"
          verb="Fetched"
        />
        <WorkingLine who="Claude" />
      </div>
    </TranscriptSessionFrame>
  );
}

function BusySessionTurn() {
  const [queued, setQueued] = useState<readonly DraftQueuedPrompt[]>(INITIAL_QUEUED_PROMPTS);
  const [dialogOpen, setDialogOpen] = useState(false);

  const handleCardAction = (action: TranscriptAction) => {
    if (action.kind === "prompt_session") {
      setDialogOpen(true);
      return true;
    }
    return false;
  };

  return (
    <TranscriptSessionFrame
      composerAbove={
        <DraftSessionQueueStrip
          onClear={() => setQueued([])}
          onEdit={(id, nextText) =>
            setQueued(prev =>
              prev.map(item => (item.id === id ? { ...item, text: nextText } : item))
            )
          }
          onRemove={id =>
            setQueued(prev => {
              const next: DraftQueuedPrompt[] = [];
              for (const item of prev) {
                if (item.id !== id) next.push({ ...item, position: next.length + 1 });
              }
              return next;
            })
          }
          onSteer={() => setParam("state", "sent")}
          prompts={queued}
        />
      }
      isRunning
      overlay={
        <SendToSessionDialog
          busy
          message={CI_FAILURE_SUMMARY_TEXT}
          onCancel={() => setDialogOpen(false)}
          onConfirm={() => {
            setQueued(prev => [
              ...prev,
              {
                id: `in_ci_${prev.length + 1}`,
                position: prev.length + 1,
                text: CI_FAILURE_SUMMARY_TEXT,
              },
            ]);
            setDialogOpen(false);
          }}
          open={dialogOpen}
          sourceLabel="CI run"
        />
      }
      prFacts={CI_RUN_TIMELINE.settledFailed.prFacts}
    >
      <UserTurn>
        Check CI run #4821 on fix/checkout-flake and inspect the Playwright shard timing.
      </UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <TranscriptToolRow
          attached={
            <ComponentBlockView
              block={CI_RUN_TIMELINE.settledFailed.block}
              live={{ status: "connected" }}
              onAction={handleCardAction}
              provenance={GITHUB_PROVENANCE}
            />
          }
          extensionId="github"
          extensionTitle="GitHub Actions"
          input={GITHUB_GET_RUN_INPUT}
          preview="github.get_run · #4821"
          result={GITHUB_GET_RUN_RESULT}
          toolName="ext__github__get_run"
          verb="Fetched"
        />
        <WorkingLine who="Claude" />
      </div>
    </TranscriptSessionFrame>
  );
}

function handleSentCardAction(action: TranscriptAction) {
  if (action.kind === "prompt_session") {
    setParam("state", "dialog");
    return true;
  }
  return false;
}

function SentTurn() {
  return (
    <TranscriptSessionFrame prFacts={CI_RUN_TIMELINE.settledFailed.prFacts}>
      <UserTurn>
        Watch CI run #4821 on fix/checkout-flake and let me know when the Playwright jobs settle.
      </UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <TranscriptToolRow
          attached={
            <ComponentBlockView
              block={CI_RUN_TIMELINE.settledFailed.block}
              live={{ status: "closed", updatedLabel: "Updated 1 min ago" }}
              onAction={handleSentCardAction}
              provenance={GITHUB_PROVENANCE}
            />
          }
          extensionId="github"
          extensionTitle="GitHub Actions"
          input={GITHUB_GET_RUN_INPUT}
          preview="github.get_run · #4821"
          result={GITHUB_GET_RUN_RESULT}
          toolName="ext__github__get_run"
          verb="Fetched"
        />
      </div>
      <UserTurnWithProvenance via="CI run">{CI_FAILURE_SUMMARY_TEXT}</UserTurnWithProvenance>
      <AgentTurn>
        I see both failures in run `#4821`: `e2e-chromium` (`2m 18s`) and `e2e-webkit` (`2m 49s`)
        both hit the 15 s locator deadline on `[data-test=pay]` while shards contend on the shared
        SQLite seed file. I&apos;ll isolate fixture seeding per Playwright worker and wait
        explicitly for `POST /api/payments/intent` before asserting visibility.
      </AgentTurn>
    </TranscriptSessionFrame>
  );
}

export default function TranscriptComponentsSendToSessionPrototype({ state }: PrototypeProps) {
  if (state === "busy-dialog") {
    return <BusyDialogTurn />;
  }
  if (state === "busy-session") {
    return <BusySessionTurn />;
  }
  if (state === "sent") {
    return <SentTurn />;
  }

  const isStale = state === "stale";
  const isLong = state === "long-text";
  const isSending = state === "sending";
  const frame = CI_RUN_TIMELINE.settledFailed;
  const dialogMessage = isLong ? LONG_CI_FAILURE_MESSAGE : CI_FAILURE_SUMMARY_TEXT;

  return (
    <TranscriptSessionFrame
      overlay={
        <SendToSessionDialog
          isPending={isSending}
          message={dialogMessage}
          onCancel={() => {
            if (isLong) {
              setParam("state", "dialog");
              return;
            }
            window.location.assign(
              protoHref("transcript-components-03-live-and-actions", "live-updated")
            );
          }}
          onConfirm={() => setParam("state", "sending")}
          open
          sourceLabel="CI run"
          stale={isStale}
        />
      }
      prFacts={frame.prFacts}
    >
      <UserTurn>
        Watch CI run #4821 on fix/checkout-flake and let me know when the Playwright jobs settle.
      </UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <TranscriptToolRow
          attached={
            <ComponentBlockView
              block={frame.block}
              live={{ status: "connected" }}
              provenance={GITHUB_PROVENANCE}
            />
          }
          extensionId="github"
          extensionTitle="GitHub Actions"
          input={GITHUB_GET_RUN_INPUT}
          preview="github.get_run · #4821"
          result={GITHUB_GET_RUN_RESULT}
          toolName="ext__github__get_run"
          verb="Fetched"
        />
        <AgentTurn>
          Both Playwright jobs failed on `fix/checkout-flake` (`e2e-chromium` and `e2e-webkit`) with
          3 flaky retries.
        </AgentTurn>
      </div>
    </TranscriptSessionFrame>
  );
}
