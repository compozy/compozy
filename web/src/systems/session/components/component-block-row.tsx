import {
  ComponentBlock,
  ComponentBlockLoading,
  ComponentBlockNotice,
  KindIcon,
  type ComponentProvenance,
} from "@compozy/ui";
import type { ReactNode } from "react";

import { marketplaceBrandKeyFor, marketplaceBrandRegistry } from "@/systems/marketplace";

import {
  componentExtensionTitle,
  componentNoticeCode,
  componentToolLabel,
  type SessionComponentPart,
} from "../lib/component-part";

export interface ComponentBlockRowProps {
  part: SessionComponentPart;
  /**
   * The call's tool id when the card stands below a collapsed line (D1). The card
   * header then reads "from `linear.get_issue`". Omit it under the tool row itself.
   */
  toolName?: string;
}

/** The extension's shipped brand mark, or `undefined` for the renderer's neutral glyph. */
function extensionMark(extension: string) {
  const key = marketplaceBrandKeyFor({ entry_id: extension });
  if (!key) return undefined;
  return (
    <KindIcon
      className="size-full text-current"
      kind={key}
      registry={marketplaceBrandRegistry}
      tone="default"
    />
  );
}

function componentProvenance(part: SessionComponentPart, toolName?: string): ComponentProvenance {
  const mark = extensionMark(part.extension);
  return {
    extensionTitle: componentExtensionTitle(part),
    ...(part.componentId ? { componentId: part.componentId } : {}),
    ...(mark ? { mark } : {}),
    ...(toolName ? { toolName: componentToolLabel(toolName) } : {}),
  };
}

/**
 * One transcript component from its persisted snapshot (`_uiux.md` S1, S2): the
 * card, the card-sized skeleton while the daemon renders, or one quiet notice when
 * the render failed. It never contacts the extension.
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
    body = <ComponentBlock block={part.block} provenance={provenance} />;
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
