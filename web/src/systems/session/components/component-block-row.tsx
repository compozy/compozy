import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import {
  ComponentBlock,
  ComponentBlockBoundary,
  ComponentBlockLoading,
  ComponentBlockNotice,
  type ComponentProvenance,
  type TranscriptBlock,
} from "@compozy/ui";
import type { ReactNode } from "react";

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
    <ComponentBlockBoundary resetKey={block}>
      <ComponentBlockActionScope
        block={snapshot}
        blockId={blockId}
        live={live.actions}
        {...(title ? { title } : {})}
      >
        {actions => (
          <ComponentBlock {...actions} block={block} live={live.live} provenance={provenance} />
        )}
      </ComponentBlockActionScope>
    </ComponentBlockBoundary>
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
  const locale = useLocale();

  const live = useComponentLiveBlock(part);
  const provenance = componentProvenance(part, toolName, locale);
  let body: ReactNode;
  if (part.status === "pending") {
    body = (
      <ComponentBlockLoading
        label={m.transcript_loading_extension_title(
          { extension_title: part.title || provenance.extensionTitle },
          { locale }
        )}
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
