import { useLocale } from "@compozy/i18n/react";
import { StateGlyph } from "@compozy/ui";

import type { SessionSideItem } from "../../adapters/session-side-api";
import { sideChatSignal } from "../../lib/session-side-signal";

/**
 * A side chat's one mark (`_uiux.md` §Signal & State Mapping): a `StateGlyph`, the unread dot, or
 * nothing for an idle side chat. `activeVisible` is the side chat on screen: never unread.
 */
export function SessionSideSignalMark({
  side,
  seenRevision,
  activeVisible,
}: {
  side: SessionSideItem;
  seenRevision: number;
  activeVisible: boolean;
}) {
  const locale = useLocale();

  const signal = sideChatSignal(side, seenRevision, activeVisible, locale);
  if (signal.glyph) return <StateGlyph label={signal.label} size="sm" state={signal.glyph} />;
  if (signal.kind !== "unread") return null;
  return (
    <span
      aria-label={signal.label}
      className="size-1.5 shrink-0 rounded-full bg-fg-strong"
      data-testid="side-chat-unread-dot"
      role="img"
    />
  );
}
