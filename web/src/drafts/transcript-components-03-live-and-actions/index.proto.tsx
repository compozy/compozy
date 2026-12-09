/**
 * Screen 03 — Live cards and actions (`transcript-components-03-live-and-actions`, surface S4).
 *
 * All 10 states from `visualization-map.md` §2 inside the real CompozyOS session window chrome.
 * Every CI state derives BOTH the card tree and the window topbar PR chip from one unified
 * `CI_RUN_TIMELINE` (F09):
 * 1. `live-ci-run` — mid-flight: 4 passed, e2e-chromium Running, e2e-webkit Queued ("2 running")
 * 2. `live-updated` — e2e-chromium completes Failed (retry 3), e2e-webkit advances to Running
 * 3. `live-paused` — circuit broke: `Live updates paused` still pill, frozen at frame 2
 * 4. `live-closed` — stream stopped: frozen snapshot with "Stream closed · Updated 2 min ago"
 * 5. `action-pending` — settled failed run: "Re-run failed jobs" clicked (holds width + spinner)
 * 6. `action-done` — "Re-run started · just now" + jobs queued + remaining valid actions stay
 * 7. `action-failed` — rate-limit error toast through canvas `Toaster` with truthful Retry action
 * 8. `extension-inactive` — owner actions absent, "Open run ↗" stays, footer intact (US-006.EC-1)
 * 9. `extension-removed` — owner actions absent, "Open run ↗" stays, footer "From GitHub Actions · removed"
 * 10. `table-overflow` — Sentry CHECKOUT-7Q with 100 releases summing exactly to 1,284 / 312
 */
import { definePrototype, protoHref, setParam, type PrototypeProps } from "@protohq/cli";
import { useEffect } from "react";

import { toast } from "@compozy/ui";

import type { SessionPullRequestFacts } from "@/systems/session/lib/session-pull-request";

import { ComponentBlockView } from "../transcript-components-shared/component-block-view";
import {
  CI_RUN_TIMELINE,
  GITHUB_PROVENANCE,
  SENTRY_ERROR_BLOCK,
  SENTRY_PROVENANCE,
} from "../transcript-components-shared/fixtures";
import {
  AgentTurn,
  TranscriptSessionFrame,
  TranscriptToolRow,
  UserTurn,
} from "../transcript-components-shared/session-transcript-frame";
import type {
  ComponentActionFeedback,
  ComponentLiveState,
  ComponentProvenance,
  TranscriptAction,
  TranscriptBlock,
} from "../transcript-components-shared/types";
import {
  GITHUB_GET_RUN_INPUT,
  GITHUB_GET_RUN_RESULT,
  SENTRY_GET_ISSUE_INPUT,
  SENTRY_GET_ISSUE_RESULT,
} from "../transcript-components-01-tool-cards/tool-payloads";

export const meta = definePrototype({
  title: "Live cards and actions",
  spec: "transcript-components",
  surface: "S4",
  route: "/sessions/sess-checkout-flake",
  states: [
    { id: "live-ci-run", label: "Live CI run" },
    { id: "live-updated", label: "Live updated (frame 2)" },
    { id: "live-paused", label: "Live updates paused" },
    { id: "live-closed", label: "Live closed (snapshot)" },
    { id: "action-pending", label: "Action pending" },
    { id: "action-done", label: "Action resolved" },
    { id: "action-failed", label: "Action failed (toast)" },
    { id: "extension-inactive", label: "Extension disabled" },
    { id: "extension-removed", label: "Extension removed" },
    { id: "table-overflow", label: "Table overflow (100 rows)" },
  ],
});

const ACTION_FAILED_TOAST_ID = "transcript-components-action-failed";

interface CiStateSpec {
  block: TranscriptBlock;
  prFacts: SessionPullRequestFacts;
  live: ComponentLiveState;
  provenance: ComponentProvenance;
  actionFeedback?: ComponentActionFeedback;
  followUp: string;
  galleryNote?: string;
}

const SETTLED_FAILURE_PROSE =
  "Both Playwright jobs failed on `fix/checkout-flake` (`e2e-chromium` in `2m 18s` and `e2e-webkit` in `2m 49s`) with 3 flaky retries on `[data-test=pay]`.";

function resolveCiState(state: string): CiStateSpec {
  switch (state) {
    case "live-updated":
      return {
        block: CI_RUN_TIMELINE.oneFailed.block,
        prFacts: CI_RUN_TIMELINE.oneFailed.prFacts,
        live: { status: "connected" },
        provenance: GITHUB_PROVENANCE,
        followUp:
          "`e2e-chromium` finished failing on retry 3 (`2m 18s`) waiting on `[data-test=pay]`, while `e2e-webkit` just started on a runner. I'll update once `e2e-webkit` settles.",
      };
    case "live-paused":
      return {
        block: CI_RUN_TIMELINE.oneFailed.block,
        prFacts: CI_RUN_TIMELINE.oneFailed.prFacts,
        live: { status: "paused" },
        provenance: GITHUB_PROVENANCE,
        followUp:
          "`e2e-chromium` failed on retry 3 (`2m 18s`) waiting on `[data-test=pay]`; `e2e-webkit` is still running on `fix/checkout-flake` while the other four checks already passed.",
        galleryNote:
          "Live updates paused after three missed heartbeats: the LiveBadge stops pulsing and the last received frame stays frozen without dimming.",
      };
    case "live-closed":
      return {
        block: CI_RUN_TIMELINE.oneFailed.block,
        prFacts: CI_RUN_TIMELINE.oneFailed.prFacts,
        live: { status: "closed", updatedLabel: "Stream closed · Updated 2 min ago" },
        provenance: GITHUB_PROVENANCE,
        followUp:
          "`e2e-chromium` failed on retry 3 (`2m 18s`) waiting on `[data-test=pay]`, and `e2e-webkit` was still running on `fix/checkout-flake` on the last check.",
        galleryNote:
          "Live stream closed: the card stays visible as a persisted snapshot with 'Stream closed · Updated 2 min ago' in the footer and reconnects when scrolled back into view.",
      };
    case "action-pending":
      return {
        block: CI_RUN_TIMELINE.settledFailed.block,
        prFacts: CI_RUN_TIMELINE.settledFailed.prFacts,
        live: { status: "connected" },
        provenance: GITHUB_PROVENANCE,
        actionFeedback: { status: "pending", actionId: "rerun-failed" },
        followUp: SETTLED_FAILURE_PROSE,
      };
    case "action-done":
      return {
        block: CI_RUN_TIMELINE.rerunQueued.block,
        prFacts: CI_RUN_TIMELINE.rerunQueued.prFacts,
        live: { status: "connected" },
        provenance: GITHUB_PROVENANCE,
        actionFeedback: {
          status: "resolved",
          actionId: "rerun-failed",
          summary: "Re-run started",
          timestamp: "just now",
        },
        followUp: SETTLED_FAILURE_PROSE,
      };
    case "action-failed":
      return {
        block: CI_RUN_TIMELINE.settledFailed.block,
        prFacts: CI_RUN_TIMELINE.settledFailed.prFacts,
        live: { status: "connected" },
        provenance: GITHUB_PROVENANCE,
        followUp: SETTLED_FAILURE_PROSE,
      };
    case "extension-inactive":
      return {
        block: CI_RUN_TIMELINE.settledFailed.block,
        prFacts: CI_RUN_TIMELINE.settledFailed.prFacts,
        live: { status: "closed", updatedLabel: "Updated 14 min ago" },
        provenance: { ...GITHUB_PROVENANCE, status: "inactive" },
        followUp: SETTLED_FAILURE_PROSE,
        galleryNote:
          "GitHub Actions extension disabled: owner-bound actions are absent, 'Open run' stays, and the persisted card and footer remain intact (US-006.EC-1, US-011.AC-1).",
      };
    case "extension-removed":
      return {
        block: CI_RUN_TIMELINE.settledFailed.block,
        prFacts: CI_RUN_TIMELINE.settledFailed.prFacts,
        live: { status: "closed", updatedLabel: "Updated 14 min ago" },
        provenance: { ...GITHUB_PROVENANCE, status: "removed" },
        followUp: SETTLED_FAILURE_PROSE,
        galleryNote:
          "GitHub Actions extension removed: persisted card stays readable, 'Open run' stays, and footer names the extension with muted 'removed' status (US-011.AC-2).",
      };
    default:
      return {
        block: CI_RUN_TIMELINE.midFlight.block,
        prFacts: CI_RUN_TIMELINE.midFlight.prFacts,
        live: { status: "connected" },
        provenance: GITHUB_PROVENANCE,
        followUp:
          "Four checks are green on `fix/checkout-flake`. `e2e-chromium` is currently on retry 3 and `e2e-webkit` is queued for a runner; I'll report back once both settle.",
      };
  }
}

function TableOverflowTurn() {
  const handleAction = (action: TranscriptAction) => {
    if (action.kind === "prompt_session") {
      window.location.assign(protoHref("transcript-components-04-send-to-session", "dialog"));
      return true;
    }
    return false;
  };

  return (
    <TranscriptSessionFrame
      galleryNote="Table overflow: 8 of 100 tracked releases render initially with an in-place '92 more' expansion row; all 100 rows sum to 1,284 events and 312 users."
      prFacts={CI_RUN_TIMELINE.settledFailed.prFacts}
    >
      <UserTurn>
        Check Sentry CHECKOUT-7Q and show which web releases are hitting the payment selector
        timeout.
      </UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <TranscriptToolRow
          attached={
            <ComponentBlockView
              block={SENTRY_ERROR_BLOCK}
              onAction={handleAction}
              provenance={SENTRY_PROVENANCE}
            />
          }
          extensionId="sentry"
          extensionTitle="Sentry"
          input={SENTRY_GET_ISSUE_INPUT}
          preview="sentry.get_issue · CHECKOUT-7Q"
          result={SENTRY_GET_ISSUE_RESULT}
          toolName="ext__sentry__get_issue"
          verb="Fetched"
        />
        <AgentTurn>
          The spike starts in `compozy-web@0.9.4+1042` (`214` events, `48` users) and `+1041` (`186`
          events, `41` users) right after the 4-shard CI change; the earlier 98 releases account for
          the remaining `884` events across `223` users.
        </AgentTurn>
      </div>
    </TranscriptSessionFrame>
  );
}

export default function TranscriptComponentsLiveAndActionsPrototype({ state }: PrototypeProps) {
  useEffect(() => {
    if (state !== "action-failed") {
      toast.dismiss(ACTION_FAILED_TOAST_ID);
      return;
    }
    toast.error("Couldn't re-run failed jobs", {
      id: ACTION_FAILED_TOAST_ID,
      description: "GitHub rate limit reached. Try again in a moment.",
      duration: Number.POSITIVE_INFINITY,
      action: {
        label: "Retry",
        onClick: () => {
          toast.dismiss(ACTION_FAILED_TOAST_ID);
          setParam("state", "action-pending");
        },
      },
    });
    return () => {
      toast.dismiss(ACTION_FAILED_TOAST_ID);
    };
  }, [state]);

  if (state === "table-overflow") {
    return <TableOverflowTurn />;
  }

  const spec = resolveCiState(state);

  const handleCiAction = (action: TranscriptAction) => {
    if (action.id === "rerun-failed") {
      setParam("state", "action-pending");
      return true;
    }
    if (action.kind === "prompt_session") {
      window.location.assign(protoHref("transcript-components-04-send-to-session", "dialog"));
      return true;
    }
    return false;
  };

  return (
    <TranscriptSessionFrame galleryNote={spec.galleryNote} prFacts={spec.prFacts}>
      <UserTurn>
        Watch CI run #4821 on fix/checkout-flake and let me know when the Playwright jobs settle.
      </UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <TranscriptToolRow
          attached={
            <ComponentBlockView
              actionFeedback={spec.actionFeedback}
              block={spec.block}
              live={spec.live}
              onAction={handleCiAction}
              provenance={spec.provenance}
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
        <AgentTurn>{spec.followUp}</AgentTurn>
      </div>
    </TranscriptSessionFrame>
  );
}
