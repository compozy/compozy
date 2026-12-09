/**
 * Screen 02 — Agent fences (`transcript-components-02-agent-fences`, surface S3).
 *
 * All 8 states from `visualization-map.md` §2 inside the real CompozyOS session window chrome:
 * 1. `summary-settled` — release readiness `openui` card + 2 nested Linear sections (actions at bottom)
 * 2. `streaming` — mid-stream frame: reserved 3-col stat grid (zero shift), next statement held, caret
 * 3. `extension-pending` — built-ins rendered, nested extension nodes are hairline skeletons
 * 4. `extension-unavailable` — one extension node replaced by a quiet one-line notice; rest renders
 * 5. `unknown-node` — unknown component silently dropped (gallery-only note outside product UI)
 * 6. `parse-failed` — unmistakably malformed fence falls back to `CodeBlock` (gallery note cites EC-2)
 * 7. `limit-fallback` — US-004.EC-3: first 20 extension nodes render, then 4 one-line limit fallbacks
 * 8. `inert-runtime` — `Query` / `@Run` / `$state` parts render nothing; valid nodes render cleanly
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { CodeBlock } from "@compozy/ui";

import {
  ComponentBlockFenceUnavailableNotice,
  ComponentBlockLimitFallback,
  ComponentBlockSkeleton,
  ComponentBlockView,
} from "../transcript-components-shared/component-block-view";
import {
  LINEAR_ISSUE_BLOCK,
  LINEAR_PROVENANCE,
  LINEAR_SECONDARY_ISSUE_BLOCK,
  RELEASE_SUMMARY_BLOCK,
} from "../transcript-components-shared/fixtures";
import {
  AgentTurn,
  TranscriptSessionFrame,
  UserTurn,
  WorkingLine,
} from "../transcript-components-shared/session-transcript-frame";
import {
  INERT_RUNTIME_RESULT_BLOCK,
  LIMIT_FALLBACK_ISSUES,
  LIMIT_FALLBACK_OVERFLOW_COUNT,
  LIMIT_FALLBACK_SUMMARY_BLOCK,
  MALFORMED_OPENUI_FENCE,
  STREAMING_RELEASE_SUMMARY_BLOCK,
} from "./fence-fixtures";

export const meta = definePrototype({
  title: "Agent fences",
  spec: "transcript-components",
  surface: "S3",
  route: "/sessions/sess-checkout-flake",
  states: [
    { id: "summary-settled", label: "Release summary (settled)" },
    { id: "streaming", label: "Streaming mid-frame" },
    { id: "extension-pending", label: "Extension nodes pending" },
    { id: "extension-unavailable", label: "Extension unavailable" },
    { id: "unknown-node", label: "Unknown node dropped" },
    { id: "parse-failed", label: "Parse failure fallback" },
    { id: "limit-fallback", label: "Node limit fallback" },
    { id: "inert-runtime", label: "Inert runtime stripped" },
  ],
});

const SUMMARY_PROMPT =
  "Give me a release readiness summary for v0.9.4 on fix/checkout-flake, including the open blockers.";

function SettledSummaryTurn({ galleryNote }: { galleryNote?: string }) {
  return (
    <TranscriptSessionFrame galleryNote={galleryNote}>
      <UserTurn>{SUMMARY_PROMPT}</UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <AgentTurn>
          Here is where `v0.9.4` stands right now. Core unit tests and coverage are healthy, and two
          Linear issues remain open before we cut the tag:
        </AgentTurn>
        <ComponentBlockView
          block={RELEASE_SUMMARY_BLOCK}
          extraChildren={
            <div className="flex flex-col gap-3">
              <ComponentBlockView
                block={LINEAR_ISSUE_BLOCK}
                nested
                provenance={LINEAR_PROVENANCE}
              />
              <ComponentBlockView
                block={LINEAR_SECONDARY_ISSUE_BLOCK}
                nested
                provenance={LINEAR_PROVENANCE}
              />
            </div>
          }
        />
        <AgentTurn>
          Once `COMP-2481` lands and `e2e-chromium` / `e2e-webkit` pass, only the tag verification
          step remains on the release checklist.
        </AgentTurn>
      </div>
    </TranscriptSessionFrame>
  );
}

function StreamingTurn() {
  return (
    <TranscriptSessionFrame isRunning>
      <UserTurn>{SUMMARY_PROMPT}</UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <AgentTurn>
          Here is where `v0.9.4` stands right now. Core unit tests and coverage are healthy, and two
          Linear issues remain open before we cut the tag:
        </AgentTurn>
        <ComponentBlockView block={STREAMING_RELEASE_SUMMARY_BLOCK} streamingCaret />
        <WorkingLine who="Claude" />
      </div>
    </TranscriptSessionFrame>
  );
}

function ExtensionPendingTurn() {
  return (
    <TranscriptSessionFrame isRunning>
      <UserTurn>{SUMMARY_PROMPT}</UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <AgentTurn>
          Here is where `v0.9.4` stands right now. Core unit tests and coverage are healthy, and two
          Linear issues remain open before we cut the tag:
        </AgentTurn>
        <ComponentBlockView
          block={RELEASE_SUMMARY_BLOCK}
          extraChildren={
            <div className="flex flex-col gap-3">
              <ComponentBlockSkeleton
                label="Loading Linear issue COMP-2481"
                nested
                provenance={LINEAR_PROVENANCE}
              />
              <ComponentBlockSkeleton
                label="Loading Linear issue COMP-2479"
                nested
                provenance={LINEAR_PROVENANCE}
              />
            </div>
          }
        />
        <WorkingLine who="Claude" />
      </div>
    </TranscriptSessionFrame>
  );
}

function ExtensionUnavailableTurn() {
  return (
    <TranscriptSessionFrame>
      <UserTurn>
        Summarize v0.9.4 readiness with COMP-2481 and the linked Sentry checkout error.
      </UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <AgentTurn>
          Here is the current release readiness snapshot with the linked blocker and error signal:
        </AgentTurn>
        <ComponentBlockView
          block={RELEASE_SUMMARY_BLOCK}
          extraChildren={
            <div className="flex flex-col gap-3">
              <ComponentBlockView
                block={LINEAR_ISSUE_BLOCK}
                nested
                provenance={LINEAR_PROVENANCE}
              />
              <ComponentBlockFenceUnavailableNotice componentTitle="Sentry error" />
            </div>
          }
        />
      </div>
    </TranscriptSessionFrame>
  );
}

function ParseFailedTurn() {
  return (
    <TranscriptSessionFrame galleryNote="Malformed openui fence (unclosed bracket and truncated string) fell back to the standard CodeBlock (US-004.EC-2).">
      <UserTurn>{SUMMARY_PROMPT}</UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <AgentTurn>Here is the release summary for `v0.9.4`:</AgentTurn>
        <div className="w-full max-w-[640px] min-w-0">
          <CodeBlock code={MALFORMED_OPENUI_FENCE} language="openui" />
        </div>
        <AgentTurn>
          Two checkout Playwright specs (`payment-submit.spec.ts` and `retry-backoff.spec.ts`) still
          need a green run before tagging `v0.9.4`.
        </AgentTurn>
      </div>
    </TranscriptSessionFrame>
  );
}

function LimitFallbackTurn() {
  return (
    <TranscriptSessionFrame galleryNote="Fence referenced 24 extension nodes: the first 20 render; nodes 21–24 show the one-line limit fallback (US-004.EC-3).">
      <UserTurn>Pull up every checkout issue touched in Cycle 42.</UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <AgentTurn>Here are all 24 Cycle 42 issues from the checkout area:</AgentTurn>
        <ComponentBlockView
          block={LIMIT_FALLBACK_SUMMARY_BLOCK}
          extraChildren={
            <div className="flex flex-col gap-2.5">
              {LIMIT_FALLBACK_ISSUES.map((issueBlock, index) => (
                <ComponentBlockView
                  block={issueBlock}
                  key={`limit-issue-${index}`}
                  nested
                  provenance={LINEAR_PROVENANCE}
                />
              ))}
              {Array.from({ length: LIMIT_FALLBACK_OVERFLOW_COUNT }, (_, index) => (
                <ComponentBlockLimitFallback key={`limit-fallback-${index}`} />
              ))}
            </div>
          }
        />
      </div>
    </TranscriptSessionFrame>
  );
}

function InertRuntimeTurn() {
  return (
    <TranscriptSessionFrame galleryNote="OpenUI runtime constructs (Query, @Run, $selectedSuite) in this fence rendered nothing; only static built-in nodes appear (US-004.EC-8).">
      <UserTurn>Show the v0.9.4 failing suites and let me filter or trigger re-runs.</UserTurn>
      <div className="flex min-w-0 flex-col gap-3">
        <AgentTurn>
          Here is the current snapshot for `v0.9.4` on `fix/checkout-flake`:
        </AgentTurn>
        <ComponentBlockView block={INERT_RUNTIME_RESULT_BLOCK} />
      </div>
    </TranscriptSessionFrame>
  );
}

export default function TranscriptComponentsAgentFencesPrototype({ state }: PrototypeProps) {
  switch (state) {
    case "streaming":
      return <StreamingTurn />;
    case "extension-pending":
      return <ExtensionPendingTurn />;
    case "extension-unavailable":
      return <ExtensionUnavailableTurn />;
    case "unknown-node":
      return (
        <SettledSummaryTurn galleryNote='Unknown component Sparkline("latency") between the checklist and table was dropped silently (US-004.EC-1).' />
      );
    case "parse-failed":
      return <ParseFailedTurn />;
    case "limit-fallback":
      return <LimitFallbackTurn />;
    case "inert-runtime":
      return <InertRuntimeTurn />;
    default:
      return <SettledSummaryTurn />;
  }
}
