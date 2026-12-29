import { useMutation, useQueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import { removeCredentialApprover, revokeCredentialGrant } from "../adapters/credentials-api";
import { ignoreGone } from "../lib/credential-failure";
import { credentialKeysFor } from "../lib/query-keys";

/** Closes a device or an access. The lists decide what shows next, also when the answer was lost. */
function useRemoval(
  computerId: ComputerId,
  remove: (computerId: ComputerId, id: string) => Promise<void>
) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => remove(computerId, id).catch(ignoreGone),
    onSettled: () => queryClient.invalidateQueries({ queryKey: credentialKeysFor(computerId).all }),
  });
}

export const useDeviceRemoval = (computerId: ComputerId) =>
  useRemoval(computerId, removeCredentialApprover);

export const useAccessRevoke = (computerId: ComputerId) =>
  useRemoval(computerId, revokeCredentialGrant);
