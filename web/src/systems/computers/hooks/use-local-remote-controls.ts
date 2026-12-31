import * as m from "@compozy/i18n/messages/computers";
import { useCurrentWindowLiveDataEnabled } from "@/hooks/use-window-live-data";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { toast } from "@compozy/ui";

import { evictAccountScopedState, onAccountScopeEvicted } from "@/lib/computer-scope";

import {
  AccountApiError,
  accountApprovalsOptions,
  accountDevicesOptions,
  accountKeys,
  decideAccountApproval,
  openAccountStream,
  type AccountDevicePayload,
} from "@/systems/account";

import {
  patchRemoteDevice,
  patchRemoteStatus,
  RemoteHostApiError,
  revokeRemoteDevice,
} from "../adapters/remote-host-api";
import { extractLocalPendingApprovals, toRemoteDeviceView } from "../lib/computer-view";
import { computerRegistryKeys } from "../lib/query-keys";
import { remoteDevicesOptions, remoteStatusOptions } from "../lib/query-options";
import type {
  AccountDeviceFixture,
  PendingApprovalFixture,
  RemoteScope,
} from "../lib/remote-computers-types";
import type { RemoteDevicesResponse } from "../types";
import { useRemoteLink } from "./use-remote-link";
import { useScopeChanges } from "./use-scope-changes";

const HOSTED_ROUTE_POLL_INTERVAL_MS = 1_500;

/** A computer without its keys cannot use its link again, so it needs a new one like an unlinked computer. */
function needsRemoteLink(error: unknown) {
  return (
    error instanceof RemoteHostApiError &&
    (error.code === "remote_not_linked" || error.code === "remote_keys_missing")
  );
}

export function useLocalRemoteControls({
  signedIn,
  streamsAllowed = signedIn,
  currentDeviceId,
  currentDeviceIsAdmin = false,
  onPlanRequired,
}: {
  signedIn: boolean;
  /** False for an account that the daemon refuses on `/api/account/stream`. */
  streamsAllowed?: boolean;
  currentDeviceId: string | null;
  currentDeviceIsAdmin?: boolean;
  onPlanRequired?: () => void;
}) {
  const locale = useLocale();

  const queryClient = useQueryClient();

  const remoteStatusQuery = useQuery(remoteStatusOptions());
  const remoteEnabled = Boolean(remoteStatusQuery.data?.enabled);
  const remoteDevicesQuery = useQuery(remoteDevicesOptions(signedIn && remoteEnabled));
  const accountApprovalsQuery = useQuery(accountApprovalsOptions(signedIn && remoteEnabled));
  const accountDevicesQuery = useQuery(accountDevicesOptions(signedIn && remoteEnabled));

  const [revokeTarget, setRevokeTarget] = useState<AccountDeviceFixture | null>(null);
  const [revokeApprovalFailure, setRevokeApprovalFailure] = useState<string | null>(null);

  useEffect(
    () =>
      onAccountScopeEvicted(() => {
        setRevokeTarget(null);
        setRevokeApprovalFailure(null);
      }),
    []
  );

  // Poll `/api/remote` until Hosted route reaches `ready` and remote access starts after an error.
  const hostedRouteEnabled = Boolean(remoteStatusQuery.data?.cloud_route?.enabled);
  const hostedRouteState = remoteStatusQuery.data?.cloud_route?.state;
  const waitsForHostedRoute = signedIn && hostedRouteEnabled && hostedRouteState !== "ready";
  const live = useCurrentWindowLiveDataEnabled();
  const shouldPollRemoteStatus =
    live && remoteEnabled && (waitsForHostedRoute || Boolean(remoteStatusQuery.data?.diagnosis));

  useEffect(() => {
    if (!shouldPollRemoteStatus) return;
    const timer = setInterval(() => {
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteStatus() });
    }, HOSTED_ROUTE_POLL_INTERVAL_MS);
    return () => clearInterval(timer);
  }, [queryClient, shouldPollRemoteStatus]);

  // Keep pending browser/device approvals and local device list live via `/api/account/stream`.
  useEffect(() => {
    if (!streamsAllowed || !remoteEnabled) return;
    return openAccountStream({
      onAccountChanged: event => {
        if (event.evict_remote) {
          evictAccountScopedState(queryClient);
          return;
        }
        void queryClient.invalidateQueries({ queryKey: accountKeys.approvals() });
        void queryClient.invalidateQueries({ queryKey: accountKeys.devices() });
        void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteDevices() });
        void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteStatus() });
      },
      onReset: () => {
        void queryClient.invalidateQueries({ queryKey: accountKeys.approvals() });
        void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteDevices() });
        void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteStatus() });
      },
    });
  }, [queryClient, remoteEnabled, streamsAllowed]);

  const accountDevicesById = new Map<string, AccountDevicePayload>(
    (accountDevicesQuery.data?.devices ?? []).map(device => [device.id, device])
  );

  const localDevices: AccountDeviceFixture[] = (remoteDevicesQuery.data?.devices ?? []).map(
    device => toRemoteDeviceView(device, currentDeviceId, accountDevicesById, locale)
  );

  const localPendingApprovals: PendingApprovalFixture[] = extractLocalPendingApprovals(
    remoteDevicesQuery.data?.devices ?? [],
    {
      accountApprovals: accountApprovalsQuery.data?.approvals,
      accountDevicesById,
      localComputerId: remoteStatusQuery.data?.computer_id,
      currentDeviceIsAdmin,
    },
    locale
  );

  const reportRemoteError = (err: unknown, fallback: string) => {
    if (
      err instanceof RemoteHostApiError &&
      (err.code === "plan_required" || err.code === "plan_limit_reached")
    ) {
      toast.error(
        err.code === "plan_limit_reached"
          ? m.computers_free_includes_1_remote_computer_upgrade_to_pro({}, { locale })
          : err.message
      );
      onPlanRequired?.();
      return;
    }
    toast.error(err instanceof Error ? err.message : fallback);
  };
  const remoteLink = useRemoteLink({
    onError: err =>
      reportRemoteError(err, m.computers_could_not_link_this_computer({}, { locale })),
  });
  const remotePatchMutation = useMutation({
    mutationFn: (body: Parameters<typeof patchRemoteStatus>[0]) => patchRemoteStatus(body),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteStatus() });
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteDevices() });
      void queryClient.invalidateQueries({ queryKey: accountKeys.status() });
    },
    onError: (err, body) => {
      if (body.enabled === true && needsRemoteLink(err)) return;
      reportRemoteError(err, m.computers_failed_to_update_remote_access({}, { locale }));
    },
  });

  const deviceScopes = useScopeChanges<RemoteDevicesResponse>({
    queryKey: computerRegistryKeys.remoteDevices(),
    rowsOf: ({ devices }) => devices,
    withScopes: (data, id, scopes) => ({
      ...data,
      devices: data.devices.map(device => (device.id === id ? { ...device, scopes } : device)),
    }),
    send: ({ id }, scopes) => patchRemoteDevice(id, { scopes }),
    onSaved: () => {
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteDevices() });
      void queryClient.invalidateQueries({ queryKey: accountKeys.approvals() });
    },
    onError: err => toast.error(err.message || m.computers_failed_to_update_device({}, { locale })),
  });

  const decideApprovalMutation = useMutation({
    mutationFn: async ({ approvalId, approved }: { approvalId: string; approved: boolean }) => {
      const localDevice = remoteDevicesQuery.data?.devices.find(device =>
        device.approvals?.some(approval => approval.id === approvalId)
      );
      const hasAccountApproval = (accountApprovalsQuery.data?.approvals ?? []).some(
        approval => approval.id === approvalId
      );

      if (currentDeviceIsAdmin && (hasAccountApproval || !localDevice)) {
        try {
          await decideAccountApproval(approvalId, approved);
          return;
        } catch (err) {
          const canFallbackLocally =
            localDevice !== undefined &&
            err instanceof AccountApiError &&
            (err.code === "approver_not_approved_on_computer" || err.status === 404);
          if (!canFallbackLocally) throw err;
        }
      }

      if (!localDevice) {
        await decideAccountApproval(approvalId, approved);
        return;
      }

      await patchRemoteDevice(localDevice.id, {
        approval_id: approvalId,
        approved,
      });
    },
    onSuccess: (_data, vars) => {
      void queryClient.invalidateQueries({ queryKey: accountKeys.approvals() });
      void queryClient.invalidateQueries({ queryKey: accountKeys.devices() });
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteDevices() });
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteStatus() });
      toast.success(
        vars.approved
          ? m.computers_device_approved({}, { locale })
          : m.computers_request_denied({}, { locale })
      );
    },
    onError: err => {
      toast.error(
        err instanceof Error
          ? err.message
          : m.computers_failed_to_decide_device_approval({}, { locale })
      );
    },
  });

  const revokeLocalDeviceMutation = useMutation({
    mutationFn: async ({
      device,
      enableApproval,
    }: {
      device: AccountDeviceFixture;
      enableApproval: boolean;
    }) => {
      await revokeRemoteDevice(device.id);
      if (enableApproval) {
        try {
          await patchRemoteStatus({ require_device_approval: true });
        } catch (err) {
          return {
            approvalFailed:
              err instanceof Error
                ? err.message
                : m.computers_couldnt_turn_on_device_approval({}, { locale }),
          };
        }
      }
      return { approvalFailed: null as string | null };
    },
    onSuccess: (result, vars) => {
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteDevices() });
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteStatus() });
      void queryClient.invalidateQueries({ queryKey: accountKeys.devices() });
      if (result.approvalFailed) {
        setRevokeApprovalFailure(result.approvalFailed);
        return;
      }
      setRevokeTarget(null);
      setRevokeApprovalFailure(null);
      toast.success(m.computers_revoked_name({ name: vars.device.name }, { locale }));
    },
    onError: err => {
      toast.error(
        err instanceof Error ? err.message : m.computers_failed_to_revoke_device({}, { locale })
      );
    },
  });

  const retryApprovalMutation = useMutation({
    mutationFn: () => patchRemoteStatus({ require_device_approval: true }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteStatus() });
      setRevokeTarget(null);
      setRevokeApprovalFailure(null);
      toast.success(m.computers_enabled_approval_for_new_devices_on_this_computer({}, { locale }));
    },
    onError: err => {
      setRevokeApprovalFailure(
        err instanceof Error
          ? err.message
          : m.computers_couldnt_turn_on_device_approval({}, { locale })
      );
    },
  });

  const handleToggleLocalDeviceScope = (deviceId: string, scope: RemoteScope, next: boolean) => {
    const target = localDevices.find(item => item.id === deviceId);
    if (!target) return;
    const { name, scopesOnLocal: scopes } = target;
    deviceScopes.changeScope({ id: deviceId, name, scope, next, scopes });
  };

  return {
    remoteStatus: remoteStatusQuery.data,
    refetchRemoteStatus: remoteStatusQuery.refetch,
    remoteLinkActivation: remoteLink.activation,
    cancelRemoteLink: remoteLink.cancel,
    remoteToggleDisabled:
      !remoteStatusQuery.data || remoteLink.pending || remotePatchMutation.isPending,
    localDevices: localDevices.map(device => ({
      ...device,
      scopesOnLocal: deviceScopes.shownScopes(device.id, device.scopesOnLocal),
    })),
    localPendingApprovals,
    revokeTarget,
    setRevokeTarget,
    revokeApprovalFailure,
    isRevoking: revokeLocalDeviceMutation.isPending || retryApprovalMutation.isPending,
    closeRevokeDialog: () => {
      setRevokeTarget(null);
      setRevokeApprovalFailure(null);
    },
    handleToggleRemoteEnabled: (next: boolean) => {
      if (!remoteStatusQuery.data) return;
      if (next && !remoteStatusQuery.data.computer_id) {
        remoteLink.start();
        return;
      }
      remotePatchMutation.mutate(
        { enabled: next },
        {
          onError: error => {
            if (next && needsRemoteLink(error)) remoteLink.start();
          },
        }
      );
    },
    handleToggleHostedRoute: (next: boolean) => remotePatchMutation.mutate({ cloud_route: next }),
    handleToggleRequireApproval: (next: boolean) =>
      remotePatchMutation.mutate({ require_device_approval: next }),
    handleToggleLocalDeviceScope,
    handleApproveLocalPending: (approvalId: string) =>
      decideApprovalMutation.mutate({ approvalId, approved: true }),
    handleDenyLocalPending: (approvalId: string) =>
      decideApprovalMutation.mutate({ approvalId, approved: false }),
    handleConfirmRevokeDevice: (device: AccountDeviceFixture, enableApproval: boolean) =>
      revokeLocalDeviceMutation.mutate({ device, enableApproval }),
    handleRetryEnableApproval: () => retryApprovalMutation.mutate(),
  };
}
