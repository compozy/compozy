/** One case in the Path view. The header stays; `controls` is where the view switch goes. */
import type { ReactNode } from "react";
import { useEffect, useRef } from "react";

import { PageContent } from "@compozy/ui";

import type { CaseViewModel } from "../hooks/use-case-view";
import { evidenceOf } from "../types";
import { CaseHeader } from "./case-header";
import { CasePath } from "./case-path";
import { EvidenceLegend } from "./evidence";
import { PathStrip } from "./path-strip";

function jump(region: HTMLElement | null, stepId: string) {
  const chapter = region?.querySelector<HTMLElement>(`[data-chapter="${CSS.escape(stepId)}"]`);
  chapter?.scrollIntoView({ block: "start" });
  chapter?.focus({ preventScroll: true });
}

export function CaseScreen({
  model,
  now,
  notice,
  controls,
}: {
  model: CaseViewModel;
  /** The minute that open elapsed times count to. */
  now: number;
  /** A read error or a stale note, above the case. The case stays below it. */
  notice?: ReactNode;
  controls?: ReactNode;
}) {
  const body = useRef<HTMLDivElement>(null);
  const { selectedId, reveals } = model;

  // A selection from the address, or "Show where", brings the attempt into sight.
  useEffect(() => {
    if (!selectedId) return;
    body.current
      ?.querySelector(`[data-attempt="${CSS.escape(selectedId)}"]`)
      ?.scrollIntoView({ block: "nearest" });
  }, [selectedId, reveals]);

  return (
    <div className="@container/case min-h-0 flex-1 overflow-y-auto">
      <PageContent className="px-4 @md/case:px-6 @2xl/case:px-9" density="comfortable">
        <div className="mx-auto flex w-full max-w-260 flex-col gap-7">
          {notice}
          <CaseHeader controls={controls} model={model} now={now} />
          <div className="flex min-w-0 flex-col gap-7" data-view="path" ref={body}>
            <PathStrip data={model.data} onJump={stepId => jump(body.current, stepId)} />
            <CasePath model={model} />
          </div>
          {/* The legend explains derived and missing links, so a case of recorded ones has none. */}
          {model.data.links.some(link => evidenceOf(link.evidence) !== "recorded") ? (
            <EvidenceLegend className="border-t border-line-soft pt-4" />
          ) : null}
        </div>
      </PageContent>
    </div>
  );
}
