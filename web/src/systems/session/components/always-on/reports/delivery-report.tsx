import type { DeliveryCheckAlert, SessionReportData } from "@compozy/client-core";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";

import { deliveryGap } from "../../../lib/delivery-gap";
import { reportClock } from "../../../lib/session-away";
import type { ReportAgent } from "../../../lib/session-report-identity";
import { DeliveryEvidence } from "./delivery-evidence";
import { Notice } from "./report-entry";

const COPY = {
  blocked: {
    title: m.session_background_delivery_blocked_title,
    body: m.session_background_delivery_blocked_body,
  },
  needs_you: {
    title: m.session_background_delivery_needs_you_title,
    body: m.session_background_delivery_needs_you_body,
  },
};

/**
 * A finished turn that did not deliver: it waits for you, or something stopped it. The check names
 * what is missing. Without a reason from the check, the general text stays.
 */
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
  const copy = COPY[alert];
  const delivery = deliveryGap(data.payload);
  return (
    <Notice
      agent={agent}
      body={delivery.gap ?? copy.body({}, { locale })}
      detail={
        delivery.gap || delivery.nextAction || delivery.steps.length > 0 ? (
          <>
            {delivery.nextAction ? (
              <p className="text-body text-fg">
                {m.session_background_delivery_next({ action: delivery.nextAction }, { locale })}
              </p>
            ) : null}
            <DeliveryEvidence delivery={delivery} />
          </>
        ) : undefined
      }
      state={blocked ? "failed" : undefined}
      title={
        blocked && delivery.gap
          ? m.session_background_delivery_not_finished({}, { locale })
          : copy.title({ label: agent.label }, { locale })
      }
      when={reportClock(data.created_at)}
    />
  );
}
