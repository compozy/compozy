import type { DeliveryCheckAlert, SessionReportData } from "@compozy/client-core";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";

import { reportClock } from "../../../lib/session-away";
import type { ReportAgent } from "../../../lib/session-report-identity";
import { Notice } from "./report-entry";

/** A finished turn that did not deliver: it waits for you, or something stopped it. */
export function DeliveryReport({
  agent,
  alert,
  data,
}: {
  agent: ReportAgent;
  alert: DeliveryCheckAlert;
  data: SessionReportData;
}) {
  const locale = useLocale();
  const blocked = alert === "blocked";
  return (
    <Notice
      agent={agent}
      body={
        blocked
          ? m.session_background_delivery_blocked_body({}, { locale })
          : m.session_background_delivery_needs_you_body({}, { locale })
      }
      state={blocked ? "failed" : undefined}
      title={
        blocked
          ? m.session_background_delivery_blocked_title({ label: agent.label }, { locale })
          : m.session_background_delivery_needs_you_title({ label: agent.label }, { locale })
      }
      when={reportClock(data.created_at)}
    />
  );
}
