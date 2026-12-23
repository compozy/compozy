/** Direction B: the case as a map. Columns are agents, rows are the runs that hang from them. */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { CaseHeader } from "../case-tracking-shared/case-header";
import { CaseLog } from "../case-tracking-shared/case-log";
import { CaseWindow } from "../case-tracking-shared/case-window";
import { EvidenceLegend } from "../case-tracking-shared/marks";
import { RunPanel } from "../case-tracking-shared/run-panel";
import { findRow } from "../case-tracking-shared/selectors";
import { useCaseView } from "../case-tracking-shared/use-case-view";
import { CaseMap } from "./case-map";

export const meta = definePrototype({
  title: "Case · Direction B: Map",
  spec: "case-tracking-view",
  states: [
    { id: "handoff", label: "Flow 5 - rejected, resumed, fixed - path" },
    { id: "handoff-open", label: "Flow 5 - every group open" },
    { id: "handoff-all", label: "Flow 5 - everything in time order" },
    { id: "batch", label: "Flow 7 - six signals, mixed outcomes - path" },
    { id: "batch-open", label: "Flow 7 - every group open" },
    { id: "batch-all", label: "Flow 7 - everything in time order" },
  ],
});

function MapDirection({ state }: { state: string }) {
  const model = useCaseView(state);
  const { data, selectedId, view } = model;
  const selected = findRow(data, selectedId);
  return (
    <CaseWindow>
      <CaseHeader
        data={data}
        onOpenWaiting={model.reveal}
        onShowGroups={model.openAllGroups}
        onViewChange={model.setView}
        view={view}
      />
      <div className="flex flex-col gap-3">
        <CaseMap model={model} />
        <EvidenceLegend />
      </div>
      {selected ? <RunPanel data={data} onClose={() => model.select(null)} row={selected} /> : null}
      {view === "all" ? (
        <CaseLog activeAttemptId={selectedId} className="max-w-220" data={data} />
      ) : null}
    </CaseWindow>
  );
}

export default function MapPrototype({ state }: PrototypeProps) {
  return <MapDirection key={state} state={state} />;
}
