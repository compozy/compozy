import type { ComputerId } from "@/lib/computer-scope";
import { useQueryClient } from "@tanstack/react-query";
import { invalidateMCPState } from "./use-settings-mutations";

import { useMCPAuthorizeModel } from "./use-mcp-authorize";

/** Poll the authorizing definition, even when another same-name row or workspace is selected. */
export function useMCPDefinitionAuthorization({
  enabled = true,
  computerId,
}: { enabled?: boolean; computerId?: ComputerId } = {}) {
  const queryClient = useQueryClient();
  return useMCPAuthorizeModel({
    computerId,
    pollDefinition: enabled,
    // Browser callbacks complete outside this window's exchange mutation. Confirmation must
    // refresh every projection of the captured owner, including the Installed inventory.
    onConfirmed: (_server, filter) => {
      void invalidateMCPState(queryClient, filter.owner, computerId);
    },
  });
}
