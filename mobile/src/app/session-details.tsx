import * as m from "@compozy/i18n/messages/mobile_shell";
import { useLocale } from "@compozy/i18n/react";
import { useLocalSearchParams, useRouter } from "expo-router";
import CloudOff from "lucide-react-native/icons/cloud-off";
import { View } from "react-native";

import { EmptyState, Sheet, Skeleton } from "@/components/ui";
import type { SessionRef } from "@/data/sessions";
import { SessionDetailsSheet } from "@/features/sessions/details/session-details-sheet";
import { useSessionDetails } from "@/features/sessions/details/use-session-details";
import type { SessionAction } from "@/features/sessions/list/session-menu";
import {
  isSheetVerb,
  sessionParams,
  sessionRefOf,
  sessionSheetHref,
  type SessionRouteParams,
} from "@/features/sessions/list/session-sheet-routes";
import { openLink } from "@/lib/links";

/** The details of the open session, over its screen. */
export default function SessionDetailsRoute() {
  const locale = useLocale();
  const router = useRouter();
  const params = useLocalSearchParams<SessionRouteParams>();
  const { details, unreachable, live, target, ...sheet } = useSessionDetails(
    sessionRefOf(params),
    // The sheet and the session below it both close.
    () => router.dismissTo("/sessions")
  );

  const openSession = (ref: SessionRef, title: string) => {
    router.back();
    router.push({ pathname: "/session", params: { ...sessionParams(ref), title } });
  };

  // What opens from this sheet takes its place, so "Back" returns to the session.
  const act = (action: SessionAction) => {
    if (target && isSheetVerb(action)) return router.replace(sessionSheetHref(action, target));
    if (action === "fork") router.back();
    sheet.onAction(action);
  };

  const openChanges = () => {
    router.back();
    router.push({ pathname: "/session-changes", params });
  };

  if (!details) {
    return (
      <Sheet testID="session-details">
        {unreachable ? (
          <EmptyState
            icon={CloudOff}
            title={m.mobile_shell_cant_open_session({}, { locale })}
            description={m.mobile_shell_computer_no_answer(
              { name: sheet.computerName },
              { locale }
            )}
          />
        ) : (
          <View
            className="gap-3 px-4 pb-4 pt-1"
            accessible
            accessibilityLabel={m.mobile_shell_loading_session({}, { locale })}
            accessibilityState={{ busy: true }}
          >
            <Skeleton className="h-6 w-3/5" />
            <Skeleton className="h-4 w-full" />
            <Skeleton className="h-4 w-full" />
            <Skeleton className="h-4 w-4/5" />
          </View>
        )}
      </Sheet>
    );
  }
  return (
    <SessionDetailsSheet
      {...sheet}
      details={details}
      onAction={act}
      onOpenRuntime={
        live
          ? () =>
              router.replace({ pathname: "/session-runtime", params: sessionParams(details.ref) })
          : undefined
      }
      onOpenChanges={live ? openChanges : undefined}
      onOpenLink={openLink}
      onOpenSession={openSession}
    />
  );
}
