import { useFocusEffect, useRouter } from "expo-router";
import { useCallback } from "react";

import {
  PASSWORD_APPROVALS_ROUTE,
  passwordSessionRoute,
} from "@/features/credentials/credential-routes";
import { useCredentials } from "@/features/credentials/credentials-context";
import { usePasswordCards, useWaitingDeviceCards } from "@/features/credentials/use-queue-cards";
import { useAnswerActions, useNeedsYouQueue } from "@/features/needs-you/needs-you-context";
import { NeedsYouList } from "@/features/needs-you/needs-you-list";
import { sessionRoute } from "@/features/needs-you/session-route";

export default function NeedsYouRoute() {
  const router = useRouter();
  const { snapshot, refreshing, refresh, dismissSettled } = useNeedsYouQueue();
  const { decide, answer, setDraft } = useAnswerActions();
  const { store: passwords } = useCredentials();
  const cards = usePasswordCards({
    onSetUp: () => router.navigate(PASSWORD_APPROVALS_ROUTE, { withAnchor: true }),
    onOpenSession: entry => router.push(passwordSessionRoute(entry)),
  });
  const devices = useWaitingDeviceCards();

  // Answered requests stay visible while the screen is open. They leave when it opens or closes.
  useFocusEffect(
    useCallback(() => {
      const dismiss = () => {
        dismissSettled();
        passwords.dismissSettled();
      };
      dismiss();
      return dismiss;
    }, [dismissSettled, passwords])
  );

  const refreshAll = () => {
    passwords.dismissSettled();
    void passwords.refresh();
    void refresh();
  };

  return (
    <NeedsYouList
      state={snapshot}
      extra={cards}
      header={devices}
      refreshing={refreshing}
      onRefresh={refreshAll}
      onDecide={(entry, decision) => void decide(entry, decision)}
      onAnswer={(entry, value) => void answer(entry, value)}
      onDraft={setDraft}
      onEdit={({ item }) =>
        router.push({
          pathname: "/needs-you/request",
          params: {
            computer: item.computerId,
            session: item.interaction.session_id,
            workspace: item.session?.workspace_id ?? "",
            request: item.interaction.provider_request_id,
            edit: "1",
          },
        })
      }
      onOpenSession={entry => router.push(sessionRoute(entry))}
    />
  );
}
