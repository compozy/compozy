import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";

import { DiagnosticsList, type DiagnosticListItem } from "@compozy/ui";

import type { SessionPayload } from "../types";

/** The daemon's findings for one session, as the shared list draws them. */
function sessionDiagnosticItems(
  session: Pick<SessionPayload, "diagnostics">
): DiagnosticListItem[] {
  return (session.diagnostics ?? []).map(diagnostic => ({
    id: diagnostic.id,
    severity: diagnostic.severity,
    title: diagnostic.title,
    message: diagnostic.message,
    suggested_command: diagnostic.suggested_command,
  }));
}

export interface SessionDiagnosticsNoticeProps {
  className?: string;
  /** The session whose daemon findings are shown. */
  session: Pick<SessionPayload, "diagnostics">;
}

/**
 * The daemon's findings about this session, in the operator's words.
 *
 * The daemon owns the text: a session whose folder is gone arrives carrying
 * `session_directory_missing` ("Session folder is missing"), and this surface
 * shows that finding verbatim instead of restating it. A session with no
 * findings draws nothing — the rail that holds it stays empty.
 */
export function SessionDiagnosticsNotice({ className, session }: SessionDiagnosticsNoticeProps) {
  const locale = useLocale();
  const items = sessionDiagnosticItems(session);
  if (items.length === 0) return null;
  return (
    <DiagnosticsList
      aria-label={m.session_inspector_session_diagnostics_aria({}, { locale })}
      className={className}
      data-testid="session-diagnostics"
      items={items}
    />
  );
}
