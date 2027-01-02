import type { LimitChangeView } from "@compozy/client-core/transcript";
import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { Marker } from "@compozy/ui";
import { ArrowRightLeft } from "@compozy/ui/icons";

import { useLimitRouteNames } from "../hooks/use-limit-route-names";
import { limitChangeText } from "../lib/limit-fallback";

/** One quiet line where the conversation changed its model at a limit, and one where it returned. */
export function LimitChangeMarker({ view }: { view: LimitChangeView }) {
  const locale = useLocale();
  const names = useLimitRouteNames(view.from, view.to);

  if (names === null) return null;
  return (
    <Marker
      data-quota-marker={view.kind}
      data-testid="transcript-marker-notice"
      icon={<ArrowRightLeft />}
      role="status"
      tone="neutral"
    >
      {view.kind === "model-returned"
        ? m.transcript_limit_returned({ model: names.to }, { locale })
        : limitChangeText(names, view.until, view.at, locale)}
    </Marker>
  );
}
