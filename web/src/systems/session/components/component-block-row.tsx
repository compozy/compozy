import { ComponentBlock, ComponentBlockLoading, ComponentBlockNotice } from "@compozy/ui";
import type { ReactNode } from "react";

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

/**
 * One transcript component from its persisted snapshot (`_uiux.md` S1, S2): the
 * card, the card-sized skeleton while the daemon renders, or one quiet notice when
 * the render failed. Drawing it never contacts the extension; its actions run
 * through the daemon (S4, S5).
 */
export function ComponentBlockRow({ part, toolName }: ComponentBlockRowProps) {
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
    const block = part.block;
    body = (
      <ComponentBlockActionScope
        block={block}
        blockId={part.blockId}
        {...(part.title ? { title: part.title } : {})}
      >
        {actions => <ComponentBlock {...actions} block={block} provenance={provenance} />}
      </ComponentBlockActionScope>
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
      className="min-w-0"
      data-block-id={part.blockId}
      data-component-status={part.block ? "ok" : part.status === "pending" ? "pending" : "error"}
      data-testid="component-block-row"
    >
      {body}
    </div>
  );
}
