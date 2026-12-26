/** One case: the header stays, and the view below it changes. */
import { lazy, Suspense, type ReactNode } from "react";

import { PageContent, Skeleton } from "@compozy/ui";

import { useCasePlace } from "../hooks/use-case-place";
import type { CaseViewModel } from "../hooks/use-case-view";
import { useShowGaps } from "../hooks/use-show-gaps";
import { useShowSelection } from "../hooks/use-show-selection";
import type { CaseViewId } from "../lib/case-search";
import type { GroupsChoice } from "../lib/view-memory";
import { evidenceOf } from "../types";
import { CaseHeader } from "./case-header";
import { CaseLanes } from "./case-lanes";
import { CaseLog } from "./case-log";
import { CasePath } from "./case-path";
import { CaseViewOptions } from "./case-view-options";
import { CaseViewSwitch } from "./case-view-switch";
import { EvidenceLegend } from "./evidence";
import { PathStrip } from "./path-strip";

// The canvas and layout libraries load with the graph view only.
const CaseGraph = lazy(() =>
  import("./case-graph").then(module => ({ default: module.CaseGraph }))
);

function jump(region: HTMLElement | null, stepId: string) {
  const chapter = region?.querySelector<HTMLElement>(`[data-chapter="${CSS.escape(stepId)}"]`);
  chapter?.scrollIntoView({ block: "start" });
  chapter?.focus({ preventScroll: true });
}

export function CaseScreen({
  model,
  now,
  notice,
  view,
  onView,
  kinds,
  onKinds,
}: {
  model: CaseViewModel;
  /** The minute that open elapsed times count to. */
  now: number;
  /** A read error or a stale note, above the case. The case stays below it. */
  notice?: ReactNode;
  view: CaseViewId;
  onView: (view: CaseViewId) => void;
  kinds: readonly string[];
  onKinds: (kinds: string[]) => void;
}) {
  const { restored, scroller } = useCasePlace(model.data.id, model.selectedId);
  const body = useShowSelection(view, model.selectedId, model.reveals, restored);
  const showGaps = useShowGaps(model, view, onView, body);
  const onGroups = (groups: GroupsChoice) =>
    groups === "expanded" ? model.openAllGroups() : model.closeAllGroups();

  return (
    <div
      {...scroller}
      className="@container/case min-h-0 flex-1 overflow-y-auto"
      key={scroller["data-place"]}
    >
      <PageContent density="comfortable">
        <div className="mx-auto flex w-full max-w-260 flex-col gap-7">
          {notice}
          <CaseHeader
            controls={
              <>
                <CaseViewSwitch onChange={onView} view={view} />
                <CaseViewOptions onGroups={onGroups} />
              </>
            }
            model={model}
            now={now}
            onShowGaps={showGaps}
          />
          <div className="flex min-w-0 flex-col gap-7" data-view={view} ref={body}>
            {view === "path" ? (
              <>
                <PathStrip data={model.data} onJump={stepId => jump(body.current, stepId)} />
                <CasePath model={model} />
              </>
            ) : view === "lanes" ? (
              <CaseLanes model={model} now={now} />
            ) : view === "graph" ? (
              <Suspense fallback={<Skeleton className="h-60 w-full rounded-md" />}>
                <CaseGraph model={model} />
              </Suspense>
            ) : (
              <CaseLog kinds={kinds} model={model} onKinds={onKinds} />
            )}
          </div>
          {/* Lanes draws every link as a line. Elsewhere only derived and missing links need words. */}
          {view === "lanes" ||
          model.data.links.some(link => evidenceOf(link.evidence) !== "recorded") ? (
            <EvidenceLegend className="border-t border-line-soft pt-4" />
          ) : null}
        </div>
      </PageContent>
    </div>
  );
}
