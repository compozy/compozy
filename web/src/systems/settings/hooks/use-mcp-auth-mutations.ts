import { useMutation, useQueryClient } from "@tanstack/react-query";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";

import {
  beginSettingsMCPAuth,
  exchangeSettingsMCPAuth,
  logoutSettingsMCPAuth,
} from "../adapters/settings-mcp-auth-api";
import type {
  SettingsMCPAuthBeginRequest,
  SettingsMCPAuthExchangeRequest,
  SettingsMCPAuthFilter,
} from "../types";
import { invalidateMCPState } from "./use-settings-mutations";

interface MCPAuthParams {
  name: string;
  filter: SettingsMCPAuthFilter;
}

interface MCPAuthBeginParams extends MCPAuthParams {
  body: SettingsMCPAuthBeginRequest;
}

interface MCPAuthExchangeParams extends MCPAuthParams {
  body: SettingsMCPAuthExchangeRequest;
}

export function useBeginMCPAuth(computerId?: ComputerId) {
  // react-doctor-disable-next-line react-doctor/query-mutation-missing-invalidation -- Begin creates only an ephemeral PKCE session; no cached server state changes.
  return useMutation({
    mutationFn: ({ name, filter, body }: MCPAuthBeginParams) =>
      isRemoteComputerId(computerId)
        ? beginSettingsMCPAuth(name, filter, body, undefined, computerId)
        : beginSettingsMCPAuth(name, filter, body),
  });
}

// Exchange/logout change credential state; refetch the canonical scoped list so
// auth_status re-reads. These are runtime auth ops, not config edits, so they do
// not record a pending restart.
export function useExchangeMCPAuth(computerId?: ComputerId) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ name, filter, body }: MCPAuthExchangeParams) =>
      isRemoteComputerId(computerId)
        ? exchangeSettingsMCPAuth(name, filter, body, undefined, computerId)
        : exchangeSettingsMCPAuth(name, filter, body),
    onSettled: (_data, _error, variables) =>
      invalidateMCPState(queryClient, variables.filter.owner, computerId),
  });
}

export function useLogoutMCPAuth() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ name, filter }: MCPAuthParams) => logoutSettingsMCPAuth(name, filter),
    onSettled: (_data, _error, variables) =>
      invalidateMCPState(queryClient, variables.filter.owner),
  });
}
