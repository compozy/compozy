import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";

import { DiagnosticsList, type DiagnosticListItem } from "@compozy/ui";

import type { SessionPayload } from "../types";

/** The daemon's diagnostic code for a catalog row whose session directory is gone. */
const sessionDirectoryMissingCode = "session_directory_missing";

/**
 * The daemon's findings for one session, as the shared list draws them.
 *
 * A known diagnostic carries the operator's words in every configured locale; an
 * unknown one keeps the daemon's own text, because the daemon owns the finding
 * and the web layer only knows how to translate the codes it knows.
 */
function sessionDiagnosticItems(
  session: Pick<SessionPayload, "diagnostics">,
  locale: Locale
): DiagnosticListItem[] {
  return (session.diagnostics ?? []).map(diagnostic => ({
    id: diagnostic.id,
    severity: diagnostic.severity,
    title: diagnosticText(diagnostic, "title", locale),
    message: diagnosticText(diagnostic, "message", locale),
    suggested_command: diagnostic.suggested_command,
  }));
}

/**
 * Reads a diagnostic's text in the operator's language.
 *
 * The known codes name the translated message; every other code keeps the
 * daemon's text verbatim, so an unknown finding never reads as a blank.
 */
function diagnosticText(
  diagnostic: NonNullable<SessionPayload["diagnostics"]>[number],
  field: "title" | "message",
  locale: Locale
): string {
  if (diagnostic.code !== sessionDirectoryMissingCode) {
    return diagnostic[field];
  }
  if (field === "title") {
    return m.session_inspector_session_directory_missing_title({}, { locale });
  }
  return m.session_inspector_session_directory_missing_message({}, { locale });
}

export interface SessionDiagnosticsNoticeProps {
  className?: string;
  /** The session whose daemon findings are shown. */
  session: Pick<SessionPayload, "diagnostics">;
}

/**
 * The daemon's findings about this session, in the operator's words.
 *
 * The daemon owns the finding: a session whose folder is gone arrives carrying
 * `session_directory_missing`, and this surface shows that finding in the
 * operator's language instead of restating it. A session with no findings
 * draws nothing — the rail that holds it stays empty.
 */
export function SessionDiagnosticsNotice({ className, session }: SessionDiagnosticsNoticeProps) {
  const locale = useLocale();
  const items = sessionDiagnosticItems(session, locale);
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
