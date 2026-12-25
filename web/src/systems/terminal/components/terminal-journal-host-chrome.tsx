import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { ScrollText } from "@compozy/ui/icons";

import { useTopbarSlot } from "@compozy/ui";

/** Publishes the journal's identity into the OS window head. */
export function TerminalJournalHostChrome({
  hostChrome,
  projectLabel,
  onBack,
}: {
  hostChrome: boolean;
  projectLabel?: string;
  /** Returns to the terminal underneath the overlay. */
  onBack?: () => void;
}) {
  const locale = useLocale();

  useTopbarSlot(
    hostChrome
      ? {
          glyph: <ScrollText />,
          crumb: m.terminal_journal({}, { locale }),
          status: projectLabel ? (
            <span className="truncate text-eyebrow text-subtle">{projectLabel}</span>
          ) : undefined,
          ...(onBack ? { onBack } : {}),
        }
      : null
  );
  return null;
}
