/**
 * Screen 01 — Tool cards (`transcript-components-01-tool-cards`, surfaces S1 & S2).
 *
 * All 8 states from `visualization-map.md` §2 inside the real CompozyOS session window chrome:
 * 1. `issue-card` — populated turn: user asks to pick up COMP-2481, Linear card under tool row, prose after
 * 2. `pending` — tool row completed, card-sized skeleton in place while rendering
 * 3. `several-calls` — Decision D1: 4 tool rows fold behind `TranscriptDisclosure`, 2 cards stay visible
 * 4. `standalone` — S2 standalone card row with no tool row above
 * 5. `render-failed` — all 5 quiet `Marker` failure notices stacked cleanly in one review transcript
 * 6. `tool-error` — tool itself failed (red ×, no card, no render-failure notice)
 * 7. `remote-computer` — identical card in a session running on linked computer `devbox`
 * 8. `long-content` — long title, 9 labels, 6-row metadata, clamped markdown, 5 actions (overflow menu)
 */
import { definePrototype, protoHref, type PrototypeProps } from "@protohq/cli";

import type { ToolUseResult } from "@/systems/session/types";

import {
  ComponentBlockFailureNotice,
  ComponentBlockSkeleton,
  ComponentBlockView,
} from "../transcript-components-shared/component-block-view";
import {
  CI_RUN_TIMELINE,
  DEVBOX_COMPUTER,
  GITHUB_PROVENANCE,
  LINEAR_ISSUE_BLOCK,
  LINEAR_ISSUE_LONG_BLOCK,
  LINEAR_PROVENANCE,
} from "../transcript-components-shared/fixtures";
import {
  AgentTurn,
  FoldedToolTurn,
  TranscriptSessionFrame,
  TranscriptToolRow,
  UserTurn,
  WorkingLine,
} from "../transcript-components-shared/session-transcript-frame";
import type {
  ComponentFailureReason,
  TranscriptAction,
} from "../transcript-components-shared/types";
import {
  GITHUB_GET_RUN_INPUT,
  GITHUB_GET_RUN_RESULT,
  GREP_PAY_SELECTOR_INPUT,
  GREP_PAY_SELECTOR_RESULT,
  LINEAR_GET_ISSUE_INPUT,
  LINEAR_GET_ISSUE_RESULT,
  READ_CHECKOUT_SPEC_INPUT,
  READ_CHECKOUT_SPEC_RESULT,
  SENTRY_GET_ISSUE_INPUT,
  SENTRY_GET_ISSUE_RESULT,
} from "./tool-payloads";

export const meta = definePrototype({
  title: "Tool cards",
  spec: "transcript-components",
  surface: "S1",
  route: "/sessions/sess-checkout-flake",
  states: [
    { id: "issue-card", label: "Issue card" },
    { id: "pending", label: "Pending render" },
    { id: "several-calls", label: "Several calls (folded turn)" },
    { id: "standalone", label: "Standalone card row" },
    { id: "render-failed", label: "Render failures (all 5)" },
    { id: "tool-error", label: "Tool error (no card)" },
    { id: "remote-computer", label: "Remote computer" },
    { id: "long-content", label: "Long content" },
  ],
});

const USER_PROMPT =
  "Pick up COMP-2481 and see why the checkout Playwright tests keep timing out on CI.";

const AGENT_FOLLOW_UP =
  "The timeout hits only on 2-vCPU Linux runners when `POST /api/payments/intent` delays `[data-test=pay]` past the default 15 s locator deadline. Next I'll inspect `payment-submit.spec.ts` and the latest CI run on `fix/checkout-flake`.";

function IssueCardTurn({ remote = false }: { remote?: boolean }) {
  return (
    <TranscriptSessionFrame remoteComputer={remote ? DEVBOX_COMPUTER : null}>
      <UserTurn>{USER_PROMPT}</UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <TranscriptToolRow
          attached={
            <ComponentBlockView block={LINEAR_ISSUE_BLOCK} provenance={LINEAR_PROVENANCE} />
          }
          extensionId="linear"
          extensionTitle="Linear"
          input={LINEAR_GET_ISSUE_INPUT}
          preview="linear.get_issue · COMP-2481"
          result={LINEAR_GET_ISSUE_RESULT}
          toolName="ext__linear__get_issue"
          verb="Fetched"
        />
        <AgentTurn>{AGENT_FOLLOW_UP}</AgentTurn>
      </div>
    </TranscriptSessionFrame>
  );
}

function PendingTurn() {
  return (
    <TranscriptSessionFrame isRunning>
      <UserTurn>{USER_PROMPT}</UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <TranscriptToolRow
          attached={
            <ComponentBlockSkeleton
              label="Loading Linear issue COMP-2481"
              provenance={LINEAR_PROVENANCE}
            />
          }
          extensionId="linear"
          extensionTitle="Linear"
          input={LINEAR_GET_ISSUE_INPUT}
          preview="linear.get_issue · COMP-2481"
          result={LINEAR_GET_ISSUE_RESULT}
          status="success"
          toolName="ext__linear__get_issue"
          verb="Fetched"
        />
        <WorkingLine who="Claude" />
      </div>
    </TranscriptSessionFrame>
  );
}

function SeveralCallsTurn() {
  return (
    <TranscriptSessionFrame prFacts={CI_RUN_TIMELINE.settledFailed.prFacts} scrollAnchor="top">
      <UserTurn>
        Check COMP-2481 alongside CI run #4821 on fix/checkout-flake and locate the selector wait.
      </UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <FoldedToolTurn
          cards={
            <>
              <ComponentBlockView
                block={LINEAR_ISSUE_BLOCK}
                provenance={{ ...LINEAR_PROVENANCE, sourceToolName: "linear.get_issue" }}
              />
              <ComponentBlockView
                block={CI_RUN_TIMELINE.settledFailed.block}
                live={{ status: "closed", updatedLabel: "Updated 2 min ago" }}
                onAction={(action: TranscriptAction) => {
                  if (action.kind === "prompt_session") {
                    window.location.assign(
                      protoHref("transcript-components-04-send-to-session", "dialog")
                    );
                    return true;
                  }
                  return false;
                }}
                provenance={{ ...GITHUB_PROVENANCE, sourceToolName: "github.get_run" }}
              />
            </>
          }
          rows={
            <>
              <TranscriptToolRow
                extensionId="linear"
                extensionTitle="Linear"
                input={LINEAR_GET_ISSUE_INPUT}
                onRail
                preview="linear.get_issue · COMP-2481"
                result={LINEAR_GET_ISSUE_RESULT}
                toolName="ext__linear__get_issue"
                verb="Fetched"
              />
              <TranscriptToolRow
                input={READ_CHECKOUT_SPEC_INPUT}
                onRail
                result={READ_CHECKOUT_SPEC_RESULT}
                toolName="Read"
              />
              <TranscriptToolRow
                input={GREP_PAY_SELECTOR_INPUT}
                onRail
                result={GREP_PAY_SELECTOR_RESULT}
                toolName="Grep"
              />
              <TranscriptToolRow
                extensionId="github"
                extensionTitle="GitHub Actions"
                input={GITHUB_GET_RUN_INPUT}
                onRail
                preview="github.get_run · #4821"
                result={GITHUB_GET_RUN_RESULT}
                toolName="ext__github__get_run"
                verb="Fetched"
              />
            </>
          }
          summary="Worked for 12s · Read 1 file · Searched 1 pattern · Used 2 tools"
        />
        <AgentTurn>
          Both failing jobs in run `#4821` (`e2e-chromium` and `e2e-webkit`) time out on line 80 of
          `web/e2e/checkout/payment-submit.spec.ts` waiting for `[data-test=pay]`. I can isolate the
          per-worker SQLite seed and wait on the payment intent response before clicking.
        </AgentTurn>
      </div>
    </TranscriptSessionFrame>
  );
}

function StandaloneTurn() {
  return (
    <TranscriptSessionFrame galleryNote="Standalone card row (S2): this provider omitted the tool call ID, so the Linear card lands as its own transcript row (US-002.AC-3).">
      <UserTurn>{USER_PROMPT}</UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <AgentTurn>Pulled `COMP-2481` from Linear:</AgentTurn>
        <ComponentBlockView block={LINEAR_ISSUE_BLOCK} provenance={LINEAR_PROVENANCE} />
        <AgentTurn>{AGENT_FOLLOW_UP}</AgentTurn>
      </div>
    </TranscriptSessionFrame>
  );
}

interface FailureCase {
  id: string;
  toolName: string;
  preview: string;
  extensionId: string;
  extensionTitle: string;
  componentTitle: string;
  reason: ComponentFailureReason;
  input: Record<string, unknown>;
  result: ToolUseResult;
}

const FAILURE_CASES: readonly FailureCase[] = [
  {
    id: "timeout",
    toolName: "ext__linear__get_issue",
    preview: "linear.get_issue · COMP-2481",
    extensionId: "linear",
    extensionTitle: "Linear",
    componentTitle: "Linear issue",
    reason: "timeout",
    input: LINEAR_GET_ISSUE_INPUT,
    result: LINEAR_GET_ISSUE_RESULT,
  },
  {
    id: "invalid",
    toolName: "ext__github__get_run",
    preview: "github.get_run · #4821",
    extensionId: "github",
    extensionTitle: "GitHub Actions",
    componentTitle: "CI run",
    reason: "invalid",
    input: GITHUB_GET_RUN_INPUT,
    result: GITHUB_GET_RUN_RESULT,
  },
  {
    id: "unavailable",
    toolName: "ext__sentry__get_issue",
    preview: "sentry.get_issue · CHECKOUT-7Q",
    extensionId: "sentry",
    extensionTitle: "Sentry",
    componentTitle: "Sentry error",
    reason: "unavailable",
    input: SENTRY_GET_ISSUE_INPUT,
    result: SENTRY_GET_ISSUE_RESULT,
  },
  {
    id: "disabled",
    toolName: "ext__linear__get_issue",
    preview: "linear.get_issue · COMP-2479",
    extensionId: "linear",
    extensionTitle: "Linear",
    componentTitle: "Linear issue",
    reason: "disabled",
    input: { id: "COMP-2479" },
    result: LINEAR_GET_ISSUE_RESULT,
  },
  {
    id: "interrupted",
    toolName: "ext__github__get_run",
    preview: "github.get_run · #4820",
    extensionId: "github",
    extensionTitle: "GitHub Actions",
    componentTitle: "CI run",
    reason: "interrupted",
    input: { repo: "compozy/compozy", run_id: 4820 },
    result: GITHUB_GET_RUN_RESULT,
  },
];

function RenderFailedTurn() {
  return (
    <TranscriptSessionFrame>
      <UserTurn>
        Gather the Linear issue, latest CI run, and Sentry stack trace for the checkout flake.
      </UserTurn>
      <div className="flex min-w-0 flex-col gap-4">
        {FAILURE_CASES.map(item => (
          <TranscriptToolRow
            attached={
              <ComponentBlockFailureNotice
                componentTitle={item.componentTitle}
                reason={item.reason}
              />
            }
            attachedDensity="notice"
            extensionId={item.extensionId}
            extensionTitle={item.extensionTitle}
            input={item.input}
            key={item.id}
            preview={item.preview}
            result={item.result}
            toolName={item.toolName}
            verb="Fetched"
          />
        ))}
        <AgentTurn>
          All three sources point to the same timeout: `COMP-2481`, CI run `#4821`, and Sentry
          `CHECKOUT-7Q` all hit the 15 s deadline on `[data-test=pay]` during parallel Playwright
          runs. I&apos;ll isolate fixture seeding per worker next.
        </AgentTurn>
      </div>
    </TranscriptSessionFrame>
  );
}

function ToolErrorTurn() {
  return (
    <TranscriptSessionFrame>
      <UserTurn>Pull up COMP-9999 from Linear and check if it blocks the release.</UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        {/* Mirrors production `SessionToolCallRow` (ADR-009): neutral past verb from
            `resolveToolDisplay` ("Used"), plain-text error first line, "failed" state word, subtle ×. */}
        <TranscriptToolRow
          errorMessage="Issue COMP-9999 was not found in workspace compozy."
          extensionId="linear"
          extensionTitle="Linear"
          input={{ id: "COMP-9999" }}
          status="absorbed"
          toolName="ext__linear__get_issue"
        />
        <AgentTurn>
          Linear couldn&apos;t find issue `COMP-9999` in workspace `compozy`. Did you mean
          `COMP-2481` (checkout test timeout on slow runners)?
        </AgentTurn>
      </div>
    </TranscriptSessionFrame>
  );
}

function LongContentTurn() {
  return (
    <TranscriptSessionFrame>
      <UserTurn>
        Show the full details, trace excerpt, and linked runs for COMP-2481 before we patch it.
      </UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <TranscriptToolRow
          attached={
            <ComponentBlockView block={LINEAR_ISSUE_LONG_BLOCK} provenance={LINEAR_PROVENANCE} />
          }
          extensionId="linear"
          extensionTitle="Linear"
          input={LINEAR_GET_ISSUE_INPUT}
          preview="linear.get_issue · COMP-2481"
          result={LINEAR_GET_ISSUE_RESULT}
          toolName="ext__linear__get_issue"
          verb="Fetched"
        />
        <AgentTurn>
          Everything points to the shared SQLite fixture lock across the 4 Playwright shards. Ready
          to move fixture seeding to a per-worker file when you are.
        </AgentTurn>
      </div>
    </TranscriptSessionFrame>
  );
}

export default function TranscriptComponentsToolCardsPrototype({ state }: PrototypeProps) {
  switch (state) {
    case "pending":
      return <PendingTurn />;
    case "several-calls":
      return <SeveralCallsTurn />;
    case "standalone":
      return <StandaloneTurn />;
    case "render-failed":
      return <RenderFailedTurn />;
    case "tool-error":
      return <ToolErrorTurn />;
    case "remote-computer":
      return <IssueCardTurn remote />;
    case "long-content":
      return <LongContentTurn />;
    default:
      return <IssueCardTurn />;
  }
}
