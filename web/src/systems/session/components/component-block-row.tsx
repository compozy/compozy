import {
  ComponentBlock,
  ComponentBlockLoading,
  ComponentBlockNotice,
  type ComponentProvenance,
  type TranscriptBlock,
} from "@compozy/ui";
import type { ReactNode } from "react";

import type { ComponentLiveActions } from "../hooks/use-component-block-actions";
import { useComponentLiveBlock } from "../hooks/use-component-live-block";
import type { ComponentLiveSessionView } from "../hooks/use-component-live-session";
import { componentNoticeCode, type SessionComponentPart } from "../lib/component-part";
import { componentProvenance } from "../lib/component-provenance";
import { ComponentBlockActionScope } from "./component-block-action-scope";

export interface ComponentBlockRowProps {
  part: SessionComponentPart;
  /**
   * The call's tool id when the card stands below a collapsed line (D1). The card
   * header then reads "from `linear.get_issue`". Omit it under the tool row itself.
   */
  toolName?: string;
}

/** The live frame the card's actions address; `null` while the card shows its snapshot. */
function liveActions(live: ComponentLiveSessionView): ComponentLiveActions | null {
  if (!live.frame || !live.block) return null;
  return { frame: live.frame, block: live.block, sendHandler: live.sendHandler };
}

interface ComponentCardProps {
  blockId: string;
  snapshot: TranscriptBlock;
  title: string;
  live: ComponentLiveSessionView;
  provenance: ComponentProvenance;
}

/** The card with its actions: the live frame while one is open, else the snapshot. */
function ComponentCard({ blockId, snapshot, title, live, provenance }: ComponentCardProps) {
  const block = live.block ?? snapshot;
  return (
    <ComponentBlockActionScope
      block={snapshot}
      blockId={blockId}
      live={liveActions(live)}
      {...(title ? { title } : {})}
    >
      {actions => (
        <ComponentBlock {...actions} block={block} live={live.live} provenance={provenance} />
      )}
    </ComponentBlockActionScope>
  );
}

/**
 * One transcript component (`_uiux.md` S1, S2, S4, S5): the card, the card-sized
 * skeleton while the daemon renders, or one quiet notice when the render failed.
 * A static card draws its persisted snapshot. A live card shows the frames of its
 * live session while it is on screen and falls back to the snapshot otherwise.
 * Actions run through the daemon; a live card's actions address its current frame.
 */
export function ComponentBlockRow({ part, toolName }: ComponentBlockRowProps) {
  const live = useComponentLiveBlock(part);
  const provenance = componentProvenance(part, toolName);
  let body: ReactNode;
  if (part.status === "pending") {
    body = (
      <ComponentBlockLoading
        label={`Loading ${part.title || provenance.extensionTitle}`}
        provenance={provenance}
      />
    );
  } else if (part.block) {
    body = (
      <ComponentCard
        blockId={part.blockId}
        live={live}
        provenance={provenance}
        snapshot={part.block}
        title={part.title}
      />
    );
  } else {
    body = (
      <ComponentBlockNotice
        code={componentNoticeCode(part)}
        title={part.title || provenance.extensionTitle}
      />
    );
  }
  return (
    <div
      ref={live.ref}
      className="min-w-0"
      data-block-id={part.blockId}
      data-component-status={part.block ? "ok" : part.status === "pending" ? "pending" : "error"}
      data-testid="component-block-row"
    >
      {body}
    </div>
  );
}
