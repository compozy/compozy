/** Direction A: the case as a story that reads from top to bottom. Not a node graph. */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { CaseHeader } from "../case-tracking-shared/case-header";
import { CaseLog } from "../case-tracking-shared/case-log";
import { CaseWindow } from "../case-tracking-shared/case-window";
import { EvidenceLegend } from "../case-tracking-shared/marks";
import { useCaseView } from "../case-tracking-shared/use-case-view";
import { CaseStory } from "./case-story";
import { PathStrip } from "./path-strip";

export const meta = definePrototype({
  title: "Case · Direction A: Story",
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

function StoryDirection({ state }: { state: string }) {
  const model = useCaseView(state);
  return (
    <CaseWindow>
      <div className="mx-auto flex w-full max-w-220 flex-col gap-7">
        <CaseHeader
          data={model.data}
          onOpenWaiting={model.reveal}
          onShowGroups={model.openAllGroups}
          onViewChange={model.setView}
          view={model.view}
        />
        <PathStrip
          data={model.data}
          onJump={stepId => {
            model.setView("path");
            requestAnimationFrame(() => {
              const chapter = document.getElementById(`chapter-${stepId}`);
              chapter?.scrollIntoView({ block: "start" });
              chapter?.focus({ preventScroll: true });
            });
          }}
        />
        {model.view === "path" ? <CaseStory model={model} /> : <CaseLog data={model.data} />}
        <EvidenceLegend className="border-t border-line-soft pt-4" />
      </div>
    </CaseWindow>
  );
}

export default function StoryPrototype({ state }: PrototypeProps) {
  return <StoryDirection key={state} state={state} />;
}
