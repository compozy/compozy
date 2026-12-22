import { useLocalSearchParams, useRouter } from "expo-router";

import { useAnswerActions, useRequest } from "@/features/needs-you/needs-you-context";
import { RequestScreen } from "@/features/needs-you/request-screen";
import { sessionRoute } from "@/features/needs-you/session-route";

/**
 * One request by its ID. A notification opens this route with the four IDs. `request` is the
 * `interaction_id` of the notification or the `provider_request_id`.
 */
export type RequestRouteParams = {
  computer: string;
  workspace: string;
  session: string;
  request: string;
};

export default function RequestRoute() {
  const params = useLocalSearchParams<Partial<RequestRouteParams>>();
  const router = useRouter();
  const { decide, answer, setDraft } = useAnswerActions();
  const { lookup, retry } = useRequest({
    computerId: params.computer ?? "",
    workspaceId: params.workspace ?? "",
    sessionId: params.session ?? "",
    requestId: params.request ?? "",
  });
  return (
    <RequestScreen
      lookup={lookup}
      onRetry={retry}
      onDecide={(entry, decision) => void decide(entry, decision)}
      onAnswer={(entry, value) => void answer(entry, value)}
      onDraft={setDraft}
      onOpenSession={entry => router.push(sessionRoute(entry))}
    />
  );
}
