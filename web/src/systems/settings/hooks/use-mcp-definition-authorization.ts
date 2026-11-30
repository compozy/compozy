import type { ComputerId } from "@/lib/computer-scope";
import { useQueryClient } from "@tanstack/react-query";
import { invalidateMCPState } from "./use-settings-mutations";
import { useEffect } from "react";

import { useMCPAuthorize } from "./use-mcp-authorize";
import { useSettingsMCPServer } from "./use-settings-collections";

/** Poll the authorizing definition, even when another same-name row or workspace is selected. */
export function useMCPDefinitionAuthorization({
  enabled = true,
  computerId,
}: { enabled?: boolean; computerId?: ComputerId } = {}) {
  const queryClient = useQueryClient();
  const authorize = useMCPAuthorize({
    computerId,
    // Browser callbacks complete outside this window's exchange mutation. Confirmation must
    // refresh every projection of the captured owner, including the Installed inventory.
    onConfirmed: (_server, filter) => {
      void invalidateMCPState(queryClient, filter.owner, computerId);
    },
  });
  const filter = authorize.filter;
  const query = useSettingsMCPServer(authorize.server ?? "", filter ?? {}, {
    enabled: enabled && filter !== null && authorize.server !== null,
    refetchInterval: 2000,
    computerId,
  });
  const server = filter ? (query.data?.server ?? null) : null;
  const status = server?.auth_status;
  const { acknowledgeStatus } = authorize;
  useEffect(() => {
    if (status) acknowledgeStatus(status.status, status.token_present);
  }, [acknowledgeStatus, status]);
  return { authorize, server, scope: filter?.scope ?? "user", query };
}
