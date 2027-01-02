import * as m from "@compozy/i18n/messages/mobile_shell";
import { useLocale } from "@compozy/i18n/react";
import { useLocalSearchParams, useRouter } from "expo-router";
import { useCallback } from "react";

import type { SessionRef } from "@/data/sessions";
import { PasswordRow } from "@/features/credentials/password-row";
import type { TalkTarget } from "@/features/sessions/agent-messages/talk-target";
import {
  sessionParams,
  sessionRefOf,
  type TitledRouteParams,
} from "@/features/sessions/list/session-sheet-routes";
import { useRouteTitle } from "@/features/sessions/list/use-route-title";
import { SessionScreen } from "@/features/sessions/session-screen";
import { useSessionScreen } from "@/features/sessions/use-session-screen";

/** The title shows in the header until the session loads. */
type SessionParams = TitledRouteParams & { focus?: string };

/** M5. `computer`, `workspace`, and `session` are the three parts of a `SessionRef`. */
export default function SessionRoute() {
  const params = useLocalSearchParams<SessionParams>();
  const session = sessionRefOf(params);
  const title = useRouteTitle(params);
  // A new key gives another session its own transcript, draft, and stream.
  const key = `${session.computerId}:${session.sessionId}`;
  return (
    <Session
      key={key}
      session={session}
      title={title}
      focusComposer={params.focus === "composer"}
    />
  );
}

function Session({
  session,
  title,
  focusComposer,
}: {
  session: SessionRef;
  title?: string;
  focusComposer: boolean;
}) {
  const locale = useLocale();
  const router = useRouter();
  const toSessions = () => router.dismissTo("/sessions");
  const params = sessionParams(session);
  const { computer, workspace, session: sessionId } = params;
  const openTalk = useCallback(
    ({ itemKey, ring }: TalkTarget) =>
      router.push({
        pathname: "/session-messages",
        params: {
          computer,
          workspace,
          session: sessionId,
          item: itemKey,
          ...(ring ? { ring: "1" } : {}),
        },
      }),
    [computer, router, sessionId, workspace]
  );
  const { header, menu, source, screen } = useSessionScreen(session, {
    initialTitle: title,
    onClosed: toSessions,
    onOpenTalk: openTalk,
  });
  // The rows of the transcript get this function. A new one draws all of them again.
  const pushChanges = useCallback(
    () =>
      router.push({
        pathname: "/session-changes",
        params: { computer, workspace, session: sessionId },
      }),
    [computer, router, sessionId, workspace]
  );
  const openChanges = menu?.live ? pushChanges : undefined;
  return (
    <SessionScreen
      {...screen}
      composer={{
        ...screen.composer,
        autoFocus: focusComposer,
        onFocus: focusComposer ? () => router.setParams({ focus: undefined }) : undefined,
      }}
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
      passwords={
        <PasswordRow
          session={session}
          onReview={() => router.push({ pathname: "/password-requests", params })}
        />
      }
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
