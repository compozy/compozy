import { useFocusEffect, useRouter } from "expo-router";
import { useCallback } from "react";

import { useAnswerActions, useNeedsYouQueue } from "@/features/needs-you/needs-you-context";
import { NeedsYouList } from "@/features/needs-you/needs-you-list";
import { sessionRoute } from "@/features/needs-you/session-route";

export default function NeedsYouRoute() {
  const router = useRouter();
  const { snapshot, refreshing, refresh, dismissSettled } = useNeedsYouQueue();
  const { decide, answer, setDraft } = useAnswerActions();

  // Answered requests stay visible while the screen is open. They leave when it opens or closes.
  useFocusEffect(
    useCallback(() => {
      dismissSettled();
      return dismissSettled;
    }, [dismissSettled])
  );

  return (
    <NeedsYouList
      state={snapshot}
      refreshing={refreshing}
      onRefresh={() => void refresh()}
      onDecide={(entry, decision) => void decide(entry, decision)}
      onAnswer={(entry, value) => void answer(entry, value)}
      onDraft={setDraft}
      onOpenSession={entry => router.push(sessionRoute(entry))}
    />
  );
}
