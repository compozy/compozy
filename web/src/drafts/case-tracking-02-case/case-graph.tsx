/** Which agents worked on the case and who asked whom (BR-13). It shows no time: Lanes does. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { X } from "@compozy/ui/icons";
import { useEffect } from "react";

import { Button, TreeBranch, useMeasure } from "@compozy/ui";

import { facts } from "../case-tracking-shared/format";
import { OutcomeCounts } from "../case-tracking-shared/marks";
import type { Case } from "../case-tracking-shared/model";
import { useRovingRegion } from "../case-tracking-shared/use-roving-region";
import { useTextScale } from "../case-tracking-shared/use-text-scale";
import { AttemptPager, AttemptRow } from "./attempt-group";
import { GraphCanvas } from "./graph-canvas";
import { GraphAgents, GraphConnections } from "./graph-connections";
import {
  edgeCount,
  edgeEvidence,
  edgeName,
  edgeRows,
  nodeFacts,
  nodeName,
  nodeOutcomes,
  nodeRows,
} from "./graph-text";
import { useCaseGraph } from "./use-case-graph";
import type { CaseViewModel } from "./use-case-view";

/** Below this content width there is no canvas. It grows with the text. */
const CANVAS_FROM = 480;
/** Below this one a connection takes two lines. */
const ROW_FROM = 660;

function selectionOf(data: Case, picked: string | null, locale: ReturnType<typeof useLocale>) {
  const node = data.graph.nodes.find(item => item.id === picked);
  if (node) {
    return {
      title: nodeName(data, node, locale),
      facts: facts(nodeFacts(data, node, locale)),
      outcomes: nodeOutcomes(data, node),
      rows: nodeRows(data, node),
      stepIds: new Set(node.step_ids),
    };
  }
  const edge = data.graph.edges.find(item => item.id === picked);
  if (!edge) return null;
  return {
    title: edgeName(data, edge, locale),
    facts: facts([edgeCount(edge, locale), edgeEvidence(edge, locale)]),
    outcomes: [],
    rows: edgeRows(data, edge),
    stepIds: new Set(edge.kind === "requests" ? edge.step_ids : []),
  };
}

function GraphSelection({
  model,
  picked,
  onClose,
}: {
  model: CaseViewModel;
  picked: string;
  onClose: () => void;
}) {
  const locale = useLocale();
  const { data } = model;
  const { ref, onKeyDown } = useRovingRegion<HTMLElement>();
  const selection = selectionOf(data, picked, locale);
  // Under a long list of agents the selection would open out of sight.
  useEffect(() => {
    ref.current?.scrollIntoView({ block: "nearest" });
  }, [picked, ref]);
  if (!selection) return null;
  const { title, rows, stepIds } = selection;
  return (
    <section
      aria-label={m.cases_graph_attempts_of({ name: title }, { locale })}
      className="flex min-w-0 flex-col gap-2 rounded-lg bg-sunken p-4"
      onKeyDown={onKeyDown}
      ref={ref}
    >
      <header className="flex items-start gap-3">
        <div className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-3 gap-y-0.5">
          <h2 className="m-0 min-w-0 text-item-title font-medium wrap-anywhere text-fg-strong">
            {title}
          </h2>
          <span className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
            {selection.facts}
            <OutcomeCounts outcomes={selection.outcomes} />
          </span>
        </div>
        <Button
          aria-label={m.cases_graph_close({}, { locale })}
          onClick={onClose}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" />
        </Button>
      </header>
      {rows.length > 0 ? (
        <TreeBranch>
          {rows.map(row => (
            <AttemptRow groupId={picked} key={row.attempt.id} model={model} row={row} />
          ))}
        </TreeBranch>
      ) : (
        <p className="m-0 text-small-body text-muted-foreground">
          {m.cases_graph_no_attempts({}, { locale })}
        </p>
      )}
      {data.steps.flatMap(step =>
        stepIds.has(step.id) ? [<AttemptPager key={step.id} model={model} step={step} />] : []
      )}
    </section>
  );
}

export function CaseGraph({ model }: { model: CaseViewModel }) {
  const locale = useLocale();
  const { data } = model;
  const scale = useTextScale();
  const [measureRef, bounds] = useMeasure<HTMLDivElement>();
  const { region, picked, pick, close, onKeyDown } = useCaseGraph(model);
  const narrow = bounds.width < CANVAS_FROM * scale;
  return (
    <div className="flex min-w-0 flex-col gap-5" onKeyDown={onKeyDown} ref={region}>
      <div className="min-w-0" ref={measureRef}>
        {bounds.width === 0 ? <div className="h-60" /> : null}
        {bounds.width > 0 && !narrow ? (
          <GraphCanvas
            data={data}
            onPick={pick}
            picked={picked}
            scale={scale}
            width={bounds.width}
          />
        ) : null}
        {bounds.width > 0 && narrow ? (
          <GraphAgents data={data} onPick={pick} picked={picked} />
        ) : null}
      </div>
      {picked ? (
        <GraphSelection model={model} onClose={close} picked={picked} />
      ) : (
        <p className="m-0 text-xs text-muted-foreground">{m.cases_graph_select({}, { locale })}</p>
      )}
      <GraphConnections
        data={data}
        narrow={narrow}
        onPick={pick}
        picked={picked}
        stacked={bounds.width < ROW_FROM * scale}
      />
    </div>
  );
}
