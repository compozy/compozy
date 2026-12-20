import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import { Pill } from "@compozy/ui";
import { Layers } from "@compozy/ui/icons";

import type { ComponentMessageOrigin } from "../lib/session-message-payload";

/**
 * The quiet "via {component}" label under an operator message a card sent (US-007.AC-2). It
 * reads the title the daemon recorded when the message was sent, in the origin pill grammar.
 */
export function ComponentMessageVia({ origin }: { origin: ComponentMessageOrigin }) {
  const locale = useLocale();

  return (
    <Pill
      className="min-w-0 shrink overflow-hidden"
      data-provenance={origin.provenance}
      data-testid="component-message-via"
      size="xs"
    >
      <Layers aria-hidden="true" className="shrink-0 text-subtle" />
      <span className="shrink-0">{m.transcript_cards_via({}, { locale })}</span>{" "}
      <span className="min-w-0 max-w-[22ch] truncate text-fg">{origin.titleAtSend}</span>
    </Pill>
  );
}
