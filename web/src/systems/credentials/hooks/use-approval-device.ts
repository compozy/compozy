import { useQuery, useQueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import { pageKeys, setupOffer, type ApprovalPage, type SetupOffer } from "../lib/credential-device";
import { currentApprovalPage } from "../lib/current-approval-page";
import { credentialKeysFor } from "../lib/query-keys";
import { credentialSigningContextOptions, deviceKeySupportOptions } from "../lib/query-options";
import type { CredentialSigningContext, CredentialSigningKey } from "../types";

export interface ApprovalDevice {
  page: ApprovalPage;
  /** Undefined until the computer answered once. */
  context: CredentialSigningContext | undefined;
  /** The active key of this page, or null when it can't approve. */
  key: CredentialSigningKey | null;
  /** What to offer while this page can't approve. Null when it can, or before the first answer. */
  offer: SetupOffer | null;
  error: Error | null;
  /** Reads the keys again, as after a daemon that no longer knows this one. */
  reread: () => Promise<void>;
}

/** What this page can approve on one computer, and what it offers when it can't. */
export function useApprovalDevice(computerId: ComputerId, enabled: boolean): ApprovalDevice {
  const queryClient = useQueryClient();
  const contextQuery = useQuery(credentialSigningContextOptions(computerId, enabled));
  const support = useQuery(deviceKeySupportOptions(computerId, enabled));
  const page = currentApprovalPage();
  const context = contextQuery.data;
  const key = context ? (pageKeys(context, page, "active")[0] ?? null) : null;
  const known = context !== undefined && support.data !== undefined;
  return {
    page,
    context,
    key,
    offer: known && !key ? setupOffer(context, page, support.data) : null,
    error: context ? null : contextQuery.error,
    reread: () =>
      queryClient.invalidateQueries({ queryKey: credentialKeysFor(computerId).signingContext() }),
  };
}
