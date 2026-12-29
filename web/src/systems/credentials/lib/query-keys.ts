import { computerQueryKey, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

export function credentialKeysFor(computerId: ComputerId = LOCAL_COMPUTER_ID) {
  const all = computerQueryKey(computerId, "credentials");
  const requests = () => [...all, "requests"] as const;
  return {
    all,
    requests,
    sessionRequests: (sessionId: string) => [...requests(), "session", sessionId] as const,
    request: (requestId: string) => [...requests(), "detail", requestId] as const,
    signingContext: () => [...all, "signing-context"] as const,
    approvers: () => [...all, "approvers"] as const,
    source: (profile: string | undefined) => [...all, "source", profile ?? ""] as const,
    grants: (profile: string) => [...all, "grants", profile] as const,
    uses: (profile: string) => [...all, "uses", profile] as const,
  };
}
