import { useQueryClient } from "@tanstack/react-query";

import {
  parseFleetKey,
  type FleetAnswerResult,
  type FleetSnapshot,
  type OnAnswer,
  type OnRetryComputer,
} from "@/systems/fleet";
import { answerSessionAsk } from "@/systems/session/asks";
import {
  useSessionWindowComputerControls,
  type AllComputersSessionCatalog,
} from "@/systems/session/catalog";

import { useOsAppLauncher } from "../../../hooks/use-os-app-launcher";

/** The answers of the owner on the map, and the button on the label of a computer. */
export function useSessionMapActions(
  snapshot: FleetSnapshot,
  retry: AllComputersSessionCatalog["retry"]
): { onAnswer: OnAnswer; onRetryComputer: OnRetryComputer } {
  const queryClient = useQueryClient();
  const launcher = useOsAppLauncher();
  const { handleReconnect, upgradeSheet } = useSessionWindowComputerControls();

  const onAnswer: OnAnswer = async (session, choiceId): Promise<FleetAnswerResult> => {
    const ref = parseFleetKey(session.id);
    // The card offers choices only for an ask of a session, so both are here.
    if (ref.kind !== "session" || !session.interaction) return { outcome: "answered_elsewhere" };
    const result = await answerSessionAsk(queryClient, {
      computerId: ref.computerId,
      sessionId: ref.sessionId,
      interactionId: session.interaction.id,
      choiceId,
    });
    return result.outcome === "failed"
      ? { outcome: "failed", message: result.message }
      : { outcome: result.outcome };
  };

  const onRetryComputer: OnRetryComputer = computerId => {
    const link = snapshot.computers.find(({ id }) => id === computerId)?.link;
    switch (link) {
      case "online":
        retry(computerId);
        return;
      case "offline":
      case "failed":
        handleReconnect(computerId);
        return;
      case "needs_pro":
        if (upgradeSheet) upgradeSheet.openUpgradeSheet();
        else launcher.openSettingsSection("computers");
        return;
      case "incompatible":
        launcher.openSettingsSection("computers");
        return;
      // The label has no button in these states.
      case "connecting":
      case "reconnecting":
      case "disabled":
      case undefined:
        return;
    }
  };

  return { onAnswer, onRetryComputer };
}
