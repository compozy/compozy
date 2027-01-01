/** The Assistant's companion panel: the shipped header and sections around the new blocks. */
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useRef, useState } from "react";

import { CompanionPanelHeader } from "@/systems/session/components/always-on/companion/always-on-companion-header";
import { companionStateBadge } from "@/systems/session/components/always-on/companion/always-on-companion-types";

import { LoadingBody } from "./companion-blocks";
import { CompanionBody } from "./companion-body";
import { COMPANION_COPY } from "./companion-copy";
import {
  FOCUS,
  instanceOf,
  isAway,
  proposalsOf,
  type MoveNotice,
  type PanelMode,
} from "./companion-data";
import { useDraftCopy } from "./hooks/use-draft-copy";
import type { DraftLocale } from "./locale";
import { WaitDialog } from "./wait-dialog";

const quiet = () => undefined;

/** The word in the header while the agent moves, and after it. */
function moveBadge(
  mode: PanelMode,
  move: MoveNotice | undefined,
  t: { moving: string; moved: string }
) {
  const moving = mode === "moving";
  return {
    label: move?.badge ?? (moving ? t.moving : t.moved),
    tone: move?.attention ? "warning" : "neutral",
    avatarState: moving ? "starting" : "paused",
  } as const;
}

export function CompanionPanel({
  mode,
  move,
  onClose,
}: {
  mode: PanelMode;
  move?: MoveNotice;
  onClose: () => void;
}) {
  const locale = useLocale();
  const t = useDraftCopy(COMPANION_COPY);
  const draftLocale: DraftLocale = locale === "pt-BR" ? "pt-BR" : "en";
  const [adding, setAdding] = useState(mode === "add");
  const scroller = useRef<HTMLDivElement>(null);
  const focus = FOCUS[mode];

  useEffect(() => {
    const box = scroller.current;
    const target = focus ? box?.querySelector<HTMLElement>(`#${focus}`) : null;
    if (!box || !target) return;
    const top = target.offsetTop - box.offsetTop;
    // The notices line closes the block, so this state opens at the end of it.
    const end = top + target.offsetHeight - box.clientHeight;
    box.scrollTop = mode === "limit-notices" ? Math.max(top, end) : top;
  }, [focus, mode]);

  const away = isAway(mode);
  const instance = instanceOf(mode);
  const proposals = proposalsOf(mode, draftLocale);
  const pending = proposals.length + Number(mode === "team-approval");

  return (
    <aside aria-label="Assistant" className="flex h-full min-h-0 flex-col bg-canvas text-fg">
      <CompanionPanelHeader
        badge={
          away ? moveBadge(mode, move, t) : companionStateBadge(instance, pending, false, locale)
        }
        canOpenSettings={!away}
        instance={instance}
        onCheckNow={quiet}
        onClose={onClose}
        onOpenSettings={quiet}
        onPreviewRead={quiet}
        onTogglePause={quiet}
        previewRunning={false}
        readOnly={away}
      />
      <div
        className="flex min-h-0 flex-1 flex-col divide-y divide-line-soft overflow-y-auto"
        ref={scroller}
      >
        {mode === "loading" ? (
          <LoadingBody />
        ) : (
          <CompanionBody
            instance={instance}
            locale={draftLocale}
            mode={mode}
            move={move}
            onAdd={() => setAdding(true)}
            proposals={proposals}
          />
        )}
      </div>
      {adding ? <WaitDialog onClose={() => setAdding(false)} /> : null}
    </aside>
  );
}
