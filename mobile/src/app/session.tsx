import * as m from "@compozy/i18n/messages/mobile_shell";
import { useLocale } from "@compozy/i18n/react";
import { useLocalSearchParams, useRouter } from "expo-router";

import type { SessionRef } from "@/data/sessions";
import {
  sessionParams,
  sessionRefOf,
  type SessionRouteParams,
} from "@/features/sessions/list/session-sheet-routes";
import { SessionScreen } from "@/features/sessions/session-screen";
import { useSessionScreen } from "@/features/sessions/use-session-screen";

/** `title` shows in the header until the session loads. */
type SessionParams = SessionRouteParams & { title?: string };

/** M5. `computer`, `workspace`, and `session` are the three parts of a `SessionRef`. */
export default function SessionRoute() {
  const params = useLocalSearchParams<SessionParams>();
  const session = sessionRefOf(params);
  // A new key gives another session its own transcript, draft, and stream.
  const key = `${session.computerId}:${session.sessionId}`;
  return <Session key={key} session={session} title={params.title} />;
}

function Session({ session, title }: { session: SessionRef; title?: string }) {
  const locale = useLocale();
  const router = useRouter();
  const toSessions = () => router.dismissTo("/sessions");
  const { header, menu, source, screen } = useSessionScreen(session, {
    initialTitle: title,
    onClosed: toSessions,
  });
  const params = sessionParams(session);
  const openChanges = menu?.live
    ? () => router.push({ pathname: "/session-changes", params })
    : undefined;
  return (
    <SessionScreen
      {...screen}
      header={{
        ...header,
        // A notification can open the session with no screen below it.
        onBack: () => (router.canGoBack() ? router.back() : toSessions()),
        menu: menu
          ? {
              verbs: menu.verbs,
              onAction: menu.onAction,
              onOpenDetails: () => router.push({ pathname: "/session-details", params }),
              onOpenChanges: openChanges,
            }
          : undefined,
      }}
      onOpenChanges={openChanges}
      origin={
        source
          ? {
              text: m.mobile_shell_forked_from({ title: source.title }, { locale }),
              onOpen: () =>
                router.push({
                  pathname: "/session",
                  params: { ...sessionParams(source.ref), title: source.title },
                }),
            }
          : undefined
      }
      onBack={toSessions}
    />
  );
}
