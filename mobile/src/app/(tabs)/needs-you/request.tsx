import { useLocalSearchParams, useRouter } from "expo-router";

import {
  isPasswordRequestId,
  PASSWORD_APPROVALS_ROUTE,
  passwordSessionRoute,
} from "@/features/credentials/credential-routes";
import {
  useCredentialSnapshot,
  usePasswordActions,
  usePasswordRequest,
} from "@/features/credentials/credentials-context";
import { PasswordScreen } from "@/features/credentials/password-screen";
import { useAnswerActions, useRequest } from "@/features/needs-you/needs-you-context";
import { RequestScreen } from "@/features/needs-you/request-screen";
import { sessionRoute } from "@/features/needs-you/session-route";

/**
 * One request by its ID. A notification opens this route with the four IDs. `request` is the
 * `interaction_id` of the notification, the `provider_request_id`, or the ID of a password request.
 */
export type RequestRouteParams = {
  computer: string;
  workspace: string;
  session: string;
  request: string;
  edit?: string;
};

export default function RequestRoute() {
  const params = useLocalSearchParams<Partial<RequestRouteParams>>();
  const { computer = "", workspace = "", session = "", request = "" } = params;
  if (isPasswordRequestId(request)) {
    return <PasswordRequestRoute key={request} computerId={computer} requestId={request} />;
  }
  return (
    <InteractionRoute
      computer={computer}
      workspace={workspace}
      session={session}
      request={request}
      edit={params.edit}
    />
  );
}

function InteractionRoute({ computer, workspace, session, request, edit }: RequestRouteParams) {
  const router = useRouter();
  const { decide, answer, setDraft } = useAnswerActions();
  const { lookup, retry } = useRequest({
    computerId: computer,
    workspaceId: workspace,
    sessionId: session,
    requestId: request,
  });
  return (
    <RequestScreen
      lookup={lookup}
      startEditing={edit === "1"}
      onRetry={retry}
      onDecide={(entry, decision) => void decide(entry, decision)}
      onAnswer={(entry, value) => void answer(entry, value)}
      onDraft={setDraft}
      onOpenSession={entry => router.push(sessionRoute(entry))}
    />
  );
}

function PasswordRequestRoute({
  computerId,
  requestId,
}: {
  computerId: string;
  requestId: string;
}) {
  const router = useRouter();
  const { lookup, retry } = usePasswordRequest(computerId, requestId);
  const { phones } = useCredentialSnapshot();
  const { approve, deny, revoke } = usePasswordActions();
  const entry = lookup.status === "found" ? lookup.entry : null;
  return (
    <PasswordScreen
      lookup={lookup}
      phone={phones.get(computerId)}
      onRetry={retry}
      onApprove={scope => entry && void approve(entry, scope)}
      onDeny={() => entry && void deny(entry)}
      onRevoke={async () => {
        if (entry) await revoke(entry);
      }}
      onSetUp={() => router.navigate(PASSWORD_APPROVALS_ROUTE, { withAnchor: true })}
      onOpenSession={entry ? () => router.push(passwordSessionRoute(entry)) : undefined}
    />
  );
}
