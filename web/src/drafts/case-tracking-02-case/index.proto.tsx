/** One case, in four views: Path (default), Lanes, Graph and All events. */
import { definePrototype, protoHref, setParam, type PrototypeProps } from "@protohq/cli";
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { Route } from "@compozy/ui/icons";

import { PageContent } from "@compozy/ui";

import { HANDOFF_CASE } from "../case-tracking-shared/fixtures/handoff";
import { ReviewFrame } from "../case-tracking-shared/review-frame";
import { CaseLoading, CaseReadError, CaseUnavailable } from "./case-placeholders";
import { CaseScreen } from "./case-screen";
import { startOf } from "./scenarios";

export const meta = definePrototype({
  title: "Case",
  spec: "case-tracking-view",
  surface: "S2 S3 S4 S5 S10 S11",
  route: "/cases/$id",
  states: [
    { id: "flow-5", label: "Flow 5 · Refused, asked again, delivered" },
    { id: "flow-5-lanes", label: "Flow 5 · Lanes" },
    { id: "flow-5-graph", label: "Flow 5 · Graph" },
    { id: "graph-node-graph", label: "Flow 5 · Graph, one agent selected" },
    { id: "flow-5-events", label: "Flow 5 · All events" },
    { id: "flow-5-open", label: "Flow 5 · Every group open" },
    { id: "options", label: "Flow 5 · View options" },
    { id: "flow-5-unstated", label: "Flow 5 · The agent did not state its refusal" },
    { id: "flow-2", label: "Flow 2 · Straight to a pull request" },
    { id: "flow-2-lanes", label: "Flow 2 · Lanes" },
    { id: "flow-3", label: "Flow 3 · No action needed, stated by the agent" },
    { id: "flow-3-unstated", label: "Flow 3 · Nobody stated a result" },
    { id: "flow-4", label: "Flow 4 · No provider capacity, then a retry" },
    { id: "flow-4-lanes", label: "Flow 4 · Lanes" },
    { id: "flow-6", label: "Flow 6 · One recovered, one needs you" },
    { id: "flow-6-lanes", label: "Flow 6 · Lanes" },
    { id: "flow-6-graph", label: "Flow 6 · Graph" },
    { id: "permission", label: "Needs you · Permission without a title" },
    { id: "needs-two", label: "Needs you · Two sessions" },
    { id: "needs-five", label: "Needs you · Five sessions" },
    { id: "flow-7", label: "Flow 7 · One of six cases in a batch" },
    { id: "flow-7-lanes", label: "Flow 7 · One of six cases, Lanes" },
    { id: "flow-7-key", label: "Flow 7 · Shared key: one case, six signals" },
    { id: "flow-7-key-lanes", label: "Flow 7 · Shared key, Lanes" },
    { id: "flow-7-graph", label: "Flow 7 · One of six cases, Graph" },
    { id: "flow-7-key-graph", label: "Flow 7 · Shared key, Graph" },
    { id: "graph-edge-graph", label: "Flow 7 · Graph, one connection selected" },
    { id: "flow-8", label: "Flow 8 · Spec Cycle with slices and reviews" },
    { id: "flow-8-lanes", label: "Flow 8 · Lanes" },
    { id: "flow-8-handed", label: "Flow 8 · Handed to Spec Cycle" },
    { id: "flow-8-graph", label: "Flow 8 · Graph, one agent in two roles" },
    { id: "flow-10-graph", label: "Flow 10 · Graph" },
    { id: "flow-10", label: "Flow 10 · Two agents, no code change" },
    { id: "future-result", label: "Future contract · The origin has its own result" },
    {
      id: "future-result-unknown",
      label: "Future contract · Its own result, with no declared strength",
    },
    { id: "pr-unknown", label: "Pull request with an unknown state" },
    { id: "flow-11", label: "Flow 11 · 148 sessions, in pages" },
    { id: "flow-11-lanes", label: "Flow 11 · Lanes" },
    { id: "flow-11-graph", label: "Flow 11 · Graph" },
    { id: "flow-11-events", label: "Flow 11 · All events, in pages" },
    { id: "flow-11-far", label: "Flow 11 · An attempt after the first page, from All events" },
    { id: "flow-11-page-error", label: "Flow 11 · A page of attempts fails" },
    { id: "flow-12", label: "Flow 12 · Deleted, cleared and denied" },
    { id: "flow-12-lanes", label: "Flow 12 · Lanes" },
    { id: "flow-12-graph", label: "Flow 12 · Graph, missing callers and no access" },
    { id: "flow-12-events", label: "Flow 12 · All events, history cut" },
    { id: "result-confirm", label: "State result · Confirm" },
    { id: "result-error", label: "State result · Not saved" },
    { id: "result-live", label: "State result · Sessions still working" },
    { id: "result-resolved", label: "State result · Resolved by you" },
    { id: "result-live-stated", label: "State result · Resolved, work continues" },
    { id: "result-no-action", label: "State result · No action needed" },
    { id: "result-withdrawn-events", label: "State result · Withdrawn, in All events" },
    { id: "came-back", label: "Came back after a confirmed fix" },
    { id: "came-back-events", label: "Came back · All events, the return never folds" },
    { id: "seen-again", label: "Seen again while the pull request is open" },
    { id: "seen-again-events", label: "Seen again · All events, repeated signals folded" },
    { id: "noise-signals-events", label: "All events · Two signals of one case repeat" },
    { id: "noise-events", label: "All events · Repeated signals continue on the next page" },
    { id: "own-session", label: "Handled in the agent's own session" },
    { id: "origin-denied", label: "Origin not accessible" },
    { id: "loading", label: "Loading" },
    { id: "error", label: "Read failed, last data kept" },
    { id: "unavailable", label: "Case absent or denied" },
    { id: "flow-5-pt", label: "Flow 5 · pt-BR" },
    { id: "flow-5-graph-pt", label: "Flow 5 · Graph, pt-BR" },
    { id: "flow-7-key-lanes-pt", label: "Flow 7 · Shared key, Lanes, pt-BR" },
  ],
});

function CaseTitle() {
  const locale = useLocale();
  return m.cases_title_case({}, { locale });
}

function CaseBody({ state }: { state: string }) {
  if (state === "loading") return <CaseLoading />;
  if (state === "unavailable") {
    return (
      <CaseUnavailable onBack={() => window.location.assign(protoHref("case-tracking-01-list"))} />
    );
  }
  return (
    <>
      {state === "error" ? (
        <CaseReadError at={HANDOFF_CASE.updated_at} onRetry={() => setParam("state", "flow-5")} />
      ) : null}
      <CaseScreen key={state} start={startOf(state)} />
    </>
  );
}

export default function CasePrototype({ state }: PrototypeProps) {
  return (
    <ReviewFrame glyph={<Route />} state={state} title={<CaseTitle />}>
      <div className="@container/case min-h-0 flex-1 overflow-y-auto">
        <PageContent className="px-4 @md/case:px-6 @2xl/case:px-9" density="comfortable">
          <CaseBody state={state} />
        </PageContent>
      </div>
    </ReviewFrame>
  );
}
