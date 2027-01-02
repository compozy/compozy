/** The reports about a move to a new conversation: it failed, it is done, or work holds it back. */
import type { SessionReportData } from "@compozy/client-core";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";

import { reportClock } from "../../../lib/session-away";
import { reportPayload } from "../../../lib/session-report";
import type { ReportAgent } from "../../../lib/session-report-identity";
import { ContextBlockedReport, ContextRotatedNotice } from "./pause-reports";
import { Notice } from "./report-entry";
import { RotatedMarker } from "./rotated-marker";

export function RotationReport({ agent, data }: { agent: ReportAgent; data: SessionReportData }) {
  const locale = useLocale();

  const when = reportClock(data.created_at);
  switch (data.kind) {
    case "rotation_failed":
      return (
        <Notice
          agent={agent}
          body={m.session_background_i_tried_to_start_a_fresh_conversation_and({}, { locale })}
          title={m.session_background_still_in_this_conversation({}, { locale })}
          when={when}
        />
      );
    case "rotated":
      return (
        <>
          <ContextRotatedNotice agent={agent} when={when} />
          <RotatedMarker predecessorId={reportPayload(data, locale).sessionId} />
        </>
      );
    case "rotation_deferred":
      return (
        <ContextBlockedReport
          agent={agent}
          blockers={reportPayload(data, locale).blockers}
          when={when}
        />
      );
    default:
      return null;
  }
}
