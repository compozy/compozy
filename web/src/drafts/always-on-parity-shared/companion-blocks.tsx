/** The blocks of the panel that have no shipped section: the pace, the status line and the waits. */
import { Plus, TriangleAlert } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Eyebrow,
  Skeleton,
} from "@compozy/ui";

import { COMPANION_COPY } from "./companion-copy";
import type { MoveNotice, PanelMode } from "./companion-data";
import { useDraftCopy } from "./hooks/use-draft-copy";
import { WaitRow } from "./wait-row";
import { WAITS } from "./waits";

export function Pace() {
  const t = useDraftCopy(COMPANION_COPY);
  const [normal, setNormal] = useState(false);
  return (
    <div className="flex flex-col items-start gap-2 px-4 pb-4 text-small-body" role="status">
      {normal ? (
        <p className="text-muted-foreground">{t.normalAgain}</p>
      ) : (
        <>
          <p className="text-pretty text-muted-foreground">
            <span className="font-medium text-fg">{t.slowerKind}.</span> {t.slower}
          </p>
          <Button onClick={() => setNormal(true)} size="xs" type="button" variant="secondary">
            {t.normalPace}
          </Button>
        </>
      )}
    </div>
  );
}

export function StatusNote({ mode, move }: { mode: PanelMode; move?: MoveNotice }) {
  const t = useDraftCopy(COMPANION_COPY);
  if (mode === "daily-limit") {
    return (
      <section className="p-4">
        <Alert variant="warning">
          <TriangleAlert aria-hidden="true" className="size-4" />
          <AlertTitle>{t.limitTitle}</AlertTitle>
          <AlertDescription>{t.limitBody}</AlertDescription>
          <AlertActions>
            <Button size="xs" type="button" variant="secondary">
              {t.limitChange}
            </Button>
          </AlertActions>
        </Alert>
      </section>
    );
  }
  if (mode !== "moving" && mode !== "moved") return null;
  return (
    <p className="p-4 text-small-body text-pretty text-muted-foreground">
      {move?.line ?? (mode === "moving" ? t.movingBody : t.movedBody)}
    </p>
  );
}

export function WaitingSection({ mode, onAdd }: { mode: PanelMode; onAdd: () => void }) {
  const t = useDraftCopy(COMPANION_COPY);
  const all = useDraftCopy(WAITS);
  const waits = mode === "empty" ? [] : mode === "answers" ? all : all.slice(0, 3);
  return (
    <section aria-label={t.waiting} className="flex flex-col gap-4 p-4" id="waiting">
      <div className="flex items-center justify-between gap-2">
        <Eyebrow className="text-fg">{t.waiting}</Eyebrow>
        <Button
          aria-label={t.waitingAdd}
          onClick={onAdd}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <Plus aria-hidden="true" className="size-3.5" />
        </Button>
      </div>
      {waits.length === 0 ? (
        <p className="text-small-body text-pretty text-muted-foreground">{t.waitingEmpty}</p>
      ) : (
        <div className="flex flex-col gap-5">
          {waits.map(wait => (
            <WaitRow key={wait.id} onChange={onAdd} wait={wait} />
          ))}
        </div>
      )}
    </section>
  );
}

export function LoadingBody() {
  return (
    <div aria-busy="true" className="flex flex-col divide-y divide-line-soft">
      {[3, 4, 2].map((rows, block) => (
        <div className="flex flex-col gap-3 p-4" key={rows}>
          <Skeleton className="h-3 w-20" />
          {Array.from({ length: rows }, (_, row) => (
            <Skeleton
              className="h-4"
              key={row}
              style={{ width: `${92 - ((row * 17 + block * 9) % 40)}%` }}
            />
          ))}
        </div>
      ))}
    </div>
  );
}
