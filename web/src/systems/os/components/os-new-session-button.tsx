import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { Plus } from "@compozy/ui/icons";

import { TopbarAction } from "@compozy/ui";

export interface OsNewSessionButtonProps {
  /** The destination has settled: a project, User, or All projects asking inline. */
  canStart: boolean;
  /** Creation is already in flight. */
  busy?: boolean;
  onNewSession: () => void;
}

/**
 * The window-head New session action (secondary, never the inverted primary:
 * heads carry no page CTA). It rests only while the destination settles or a
 * create is in flight.
 */
export function OsNewSessionButton({
  canStart,
  busy = false,
  onNewSession,
}: OsNewSessionButtonProps) {
  const locale = useLocale();
  return (
    <TopbarAction
      disabled={!canStart || busy}
      icon={<Plus aria-hidden="true" />}
      label={m.shell_new_session({}, { locale })}
      onClick={onNewSession}
      variant="secondary"
    />
  );
}
