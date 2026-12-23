/** Which agents worked on the case and who asked whom (BR-13). It shows no time: Lanes does. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";

import { useCaseGraph } from "../hooks/use-case-graph";
import type { CaseViewModel } from "../hooks/use-case-view";
import { useGraphWidth } from "../hooks/use-graph-width";
import { useTextScale } from "../hooks/use-text-scale";
import { CaseGraphCanvas } from "./case-graph-canvas";
import { CaseGraphAgents, CaseGraphConnections } from "./case-graph-connections";
import { CaseGraphSelection } from "./case-graph-selection";

/** Below this content width there is no canvas. It grows with the text. */
const CANVAS_FROM = 480;
/** Below this one a connection takes two lines. */
const ROW_FROM = 660;

export function CaseGraph({ model }: { model: CaseViewModel }) {
  const locale = useLocale();
  const { data } = model;
  const scale = useTextScale();
  const [measureRef, width] = useGraphWidth();
  const { region, picked, pick, close, focus, onKeyDown } = useCaseGraph(model);
  const narrow = width < CANVAS_FROM * scale;
  return (
    <div className="flex min-w-0 flex-col gap-5" onKeyDown={onKeyDown} ref={region}>
      <div className="min-w-0" ref={measureRef}>
        {width === 0 ? <div className="h-60" /> : null}
        {width > 0 && !narrow ? (
          <CaseGraphCanvas data={data} onPick={pick} picked={picked} scale={scale} width={width} />
        ) : null}
        {width > 0 && narrow ? <CaseGraphAgents data={data} onPick={pick} picked={picked} /> : null}
      </div>
      {picked ? (
        <CaseGraphSelection model={model} onClose={close} onLeave={focus} picked={picked} />
      ) : (
        <p className="m-0 text-xs text-muted-foreground">{m.cases_graph_select({}, { locale })}</p>
      )}
      <CaseGraphConnections
        data={data}
        narrow={narrow}
        onPick={pick}
        picked={picked}
        stacked={width < ROW_FROM * scale}
      />
    </div>
  );
}
