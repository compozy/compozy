import type { QuotaMarkerView } from "@compozy/client-core/transcript";
import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { formatDuration, Marker } from "@compozy/ui";
import { Hourglass, ListX } from "@compozy/ui/icons";

import { LimitChangeMarker } from "./limit-change-marker";

/** One quiet line for a provider limit. A wait or a change of model is a step, not a failure. */
export function QuotaMarkerNotice({ view }: { view: QuotaMarkerView }) {
  const locale = useLocale();

  if (view.kind === "silent") return null;
  if (view.kind === "model-changed" || view.kind === "model-returned") {
    return <LimitChangeMarker view={view} />;
  }
  if (view.kind === "not-sent") {
    return (
      <Marker
        data-quota-marker={view.kind}
        data-testid="transcript-marker-notice"
        icon={<ListX />}
        role="status"
        tone="neutral"
      >
        <b>{m.transcript_not_sent({}, { locale })}</b> {view.text}
      </Marker>
    );
  }
  const waited = view.kind === "resumed" ? view.durationMs : null;
  return (
    <Marker
      data-quota-marker={view.kind}
      data-testid="transcript-marker-notice"
      icon={<Hourglass />}
      role="status"
      tone="neutral"
    >
      {view.kind === "attempts-ended"
        ? m.transcript_quota_attempts_ended({}, { locale })
        : waited === null
          ? m.transcript_waited_for_quota({}, { locale })
          : m.transcript_waited_time_for_quota(
              { time: formatDuration(waited, { locale }) },
              { locale }
            )}
    </Marker>
  );
}
