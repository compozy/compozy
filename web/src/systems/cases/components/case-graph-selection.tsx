/** The attempts of the selected agent or connection, under the canvas. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { X } from "@compozy/ui/icons";
import { useEffect } from "react";

import { Button, TreeBranch } from "@compozy/ui";

import { usePagerFocus } from "../hooks/use-pager-focus";
import { useRovingRegion } from "../hooks/use-roving-region";
import type { CaseViewModel } from "../hooks/use-case-view";
import {
  edgeCount,
  edgeEvidence,
  edgeName,
  edgeRows,
  nodeFacts,
  nodeName,
  nodeOutcomes,
  nodeRows,
  pickedStepIds,
  stepsOf,
} from "../lib/case-graph";
import { list } from "../lib/format";
import { OutcomeCounts } from "../lib/outcome-counts";
import type { Case } from "../types";
import { AttemptRow, PageNote } from "./outcome-group";

function selectionOf(data: Case, picked: string, locale: Locale) {
  const node = data.graph.nodes.find(item => item.id === picked);
  if (node) {
    return {
      title: nodeName(data, node, locale),
      facts: list(nodeFacts(data, node, locale), locale),
      outcomes: nodeOutcomes(node),
      rows: nodeRows(data, node),
      paged: node.attempts_total > 0,
    };
  }
  const edge = data.graph.edges.find(item => item.id === picked);
  if (!edge) return null;
  return {
    title: edgeName(data, edge, locale),
    facts: list(
      [edgeCount(edge, locale), edgeEvidence(edge, locale)].filter(fact => fact !== null),
      locale
    ),
    outcomes: [],
    rows: edgeRows(data, edge),
    paged: edge.kind !== "result",
  };
}

export function CaseGraphSelection({
  model,
  picked,
  onClose,
  onLeave,
}: {
  model: CaseViewModel;
  picked: string;
  onClose: () => void;
  /** Back to the agent or connection, which is outside this region. */
  onLeave: (id: string) => void;
}) {
  const locale = useLocale();
  const { data } = model;
  const { ref, onKeyDown } = useRovingRegion<HTMLElement>(undefined, onLeave);
  const selection = selectionOf(data, picked, locale);
  // A pager that leaves with the last page gives its focus to the first attempt it brought.
  const pager = usePagerFocus(
    selection?.rows ?? [],
    stepsOf(data, pickedStepIds(data, picked)).some(step => step.next_cursor),
    ref
  );
  // Under a long list of agents the selection would open out of sight.
  useEffect(() => {
    ref.current?.scrollIntoView({ block: "nearest" });
  }, [picked, ref]);
  if (!selection) return null;
  const { title, rows, paged } = selection;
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
      {paged ? (
        <PageNote
          groupId={picked}
          model={model}
          onLoad={pager.remember}
          steps={stepsOf(data, pickedStepIds(data, picked))}
        />
      ) : null}
    </section>
  );
}
