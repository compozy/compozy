import { useLocale } from "@compozy/i18n/react";
import { useLocalSearchParams } from "expo-router";

import { SessionLabelsSheet } from "@/features/sessions/list/session-labels-sheet";
import {
  sessionRefOf,
  type TitledRouteParams,
} from "@/features/sessions/list/session-sheet-routes";
import { useRouteTitle } from "@/features/sessions/list/use-route-title";
import { useSessionLabels } from "@/features/sessions/list/use-session-labels";
import { untitledSession } from "@/features/sessions/session-status";

/** "Labels" of one session. */
export default function SessionLabelsRoute() {
  const locale = useLocale();
  const params = useLocalSearchParams<TitledRouteParams>();
  const title = useRouteTitle(params);
  const { state, busy, failure, toggle, retry } = useSessionLabels(sessionRefOf(params));
  return (
    <SessionLabelsSheet
      title={title ?? untitledSession(locale)}
      state={state}
      busy={busy}
      failure={failure}
      onToggle={label => void toggle(label)}
      onRetry={retry}
    />
  );
}
