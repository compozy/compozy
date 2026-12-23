/** One case: the header stays, and the view below it changes. */
import { useEffect, useRef } from "react";

import { EvidenceLegend } from "../case-tracking-shared/marks";
import { findRow } from "../case-tracking-shared/selectors";
import { CaseGraph } from "./case-graph";
import { CaseHeader } from "./case-header";
import { CaseLanes } from "./case-lanes";
import { CaseLog } from "./case-log";
import { CaseStory } from "./case-story";
import { PathStrip } from "./path-strip";
import { RunPanel } from "./run-panel";
import type { CaseStart } from "./scenarios";
import { useCaseView } from "./use-case-view";

function jump(stepId: string) {
  const chapter = document.getElementById(`chapter-${stepId}`);
  chapter?.scrollIntoView({ block: "start" });
  chapter?.focus({ preventScroll: true });
}

export function CaseScreen({ start }: { start: CaseStart }) {
  const model = useCaseView(start);
  const { data, view, selectedId } = model;
  const body = useRef<HTMLDivElement>(null);
  const selected = findRow(model.full, selectedId);

  // A change of view, or "Show where", brings the selected attempt back into sight.
  useEffect(() => {
    const region = body.current;
    if (!selectedId || !region) return;
    const show = () => {
      const target = region.querySelector(`[data-attempt="${CSS.escape(selectedId)}"]`);
      target?.scrollIntoView({ block: "nearest" });
      return target !== null;
    };
    if (show()) return;
    // Lanes draws its bars after it knows its width.
    const late = new MutationObserver(() => show() && late.disconnect());
    late.observe(region, { childList: true, subtree: true });
    return () => late.disconnect();
  }, [view, selectedId]);

  const close = () => {
    const id = selectedId;
    model.select(null);
    if (id) body.current?.querySelector<HTMLElement>(`[data-nav="${CSS.escape(id)}"]`)?.focus();
  };
  return (
    <div className="mx-auto flex w-full max-w-260 flex-col gap-7">
      <CaseHeader model={model} />
      <div className="flex min-w-0 flex-col gap-7" data-view={view} ref={body}>
        {view === "path" ? (
          <>
            <PathStrip data={data} onJump={jump} />
            <CaseStory model={model} />
          </>
        ) : null}
        {view === "lanes" ? (
          <>
            <CaseLanes model={model} />
            {selected ? <RunPanel data={model.full} onClose={close} row={selected} /> : null}
          </>
        ) : null}
        {view === "graph" ? <CaseGraph model={model} /> : null}
        {view === "events" ? <CaseLog model={model} /> : null}
      </div>
      <EvidenceLegend className="border-t border-line-soft pt-4" />
    </div>
  );
}
