import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/account";
import { useCallback, useEffect, useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { toast } from "@compozy/ui";

import { onAccountScopeEvicted } from "@/lib/computer-scope";

import { patchRemoteStatus } from "@/systems/computers/adapters/remote-host-api";
import { computerRegistryKeys } from "@/systems/computers/lib/query-keys";
import type { AccountDeviceFixture } from "@/systems/computers/mocks/remote-computers-types";

import {
  decideAccountApproval,
  patchAccountDevice,
  revokeAccountDevice,
} from "../adapters/account-api";
import type { AccountSignInNoticeView } from "../lib/account-view";
import { accountKeys } from "../lib/query-keys";

export function useAccountDeviceMutations(devices: readonly AccountDeviceFixture[]) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const [revokeTarget, setRevokeTarget] = useState<AccountDeviceFixture | null>(null);
  const [revokeApprovalFailure, setRevokeApprovalFailure] = useState<string | null>(null);
  const [renameTarget, setRenameTargetState] = useState<AccountDeviceFixture | null>(null);
  const [renameError, setRenameError] = useState<string | null>(null);
  // Bumped on account scope eviction so a late rename result from the old account is dropped.
  const renameScope = useRef(0);

  useEffect(
    () =>
      onAccountScopeEvicted(() => {
        renameScope.current += 1;
        setRevokeTarget(null);
        setRevokeApprovalFailure(null);
        setRenameTargetState(null);
        setRenameError(null);
      }),
    []
  );

  const setRenameTarget = useCallback((device: AccountDeviceFixture | null) => {
    setRenameTargetState(device);
    setRenameError(null);
  }, []);

  const toggleAdminMutation = useMutation({
    mutationFn: ({ id, admin }: { id: string; admin: boolean }) =>
      patchAccountDevice(id, { admin }),
    onSuccess: (_data, vars) => {
      void queryClient.invalidateQueries({ queryKey: accountKeys.devices() });
      const target = devices.find(device => device.id === vars.id);
      toast.message(
        vars.admin
          ? m.account_value_is_now_trusted_for_admin(
              {
                value: target?.name ?? m.account_device_name({}, { locale }),
              },
              { locale }
            )
          : m.account_removed_admin_trust_from_value(
              {
                value: target?.name ?? m.account_device_lower({}, { locale }),
              },
              { locale }
            )
      );
    },
    onError: err => {
      toast.error(
        err instanceof Error ? err.message : m.account_failed_to_update_device({}, { locale })
      );
    },
  });

  const renameMutation = useMutation({
    mutationFn: ({ id, name }: { id: string; name: string; scope: number }) =>
      patchAccountDevice(id, { name }),
    onSuccess: (_data, vars) => {
      if (vars.scope !== renameScope.current) return;
      setRenameTargetState(null);
      setRenameError(null);
      void queryClient.invalidateQueries({ queryKey: accountKeys.devices() });
      void queryClient.invalidateQueries({ queryKey: accountKeys.status() });
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteDevices() });
      toast.success(m.account_renamed_device_to_name({ name: vars.name }, { locale }));
    },
    onError: (err, vars) => {
      if (vars.scope !== renameScope.current) return;
      setRenameError(
        err instanceof Error ? err.message : m.account_couldnt_rename_the_device({}, { locale })
      );
    },
  });

  const revokeMutation = useMutation({
    mutationFn: async ({
      device,
      enableApproval,
    }: {
      device: AccountDeviceFixture;
      enableApproval: boolean;
    }) => {
      await revokeAccountDevice(device.id);
      if (enableApproval) {
        try {
          await patchRemoteStatus({ require_device_approval: true });
        } catch (err) {
          return {
            approvalFailed:
              err instanceof Error
                ? err.message
                : m.account_couldnt_turn_on_device_approval({}, { locale }),
          };
        }
      }
      return { approvalFailed: null as string | null };
    },
    onSuccess: (result, vars) => {
      void queryClient.invalidateQueries({ queryKey: accountKeys.devices() });
      void queryClient.invalidateQueries({ queryKey: accountKeys.status() });
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteDevices() });
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteStatus() });
      if (result.approvalFailed) {
        setRevokeApprovalFailure(result.approvalFailed);
        return;
      }
      setRevokeTarget(null);
      setRevokeApprovalFailure(null);
      toast.success(
        vars.enableApproval
          ? m.account_revoked_name_and_enabled_approval_for_new_devices(
              { name: vars.device.name },
              { locale }
            )
          : m.account_revoked_name_9({ name: vars.device.name }, { locale })
      );
    },
    onError: err => {
      toast.error(
        err instanceof Error ? err.message : m.account_failed_to_revoke_device({}, { locale })
      );
    },
  });

  const retryApprovalMutation = useMutation({
    mutationFn: () => patchRemoteStatus({ require_device_approval: true }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteStatus() });
      setRevokeTarget(null);
      setRevokeApprovalFailure(null);
      toast.success(m.account_enabled_approval_for_new_devices_on_this_computer({}, { locale }));
    },
    onError: err => {
      setRevokeApprovalFailure(
        err instanceof Error
          ? err.message
          : m.account_couldnt_turn_on_device_approval({}, { locale })
      );
    },
  });

  const decideApprovalMutation = useMutation({
    mutationFn: ({ id, approve }: { id: string; approve: boolean }) =>
      decideAccountApproval(id, approve),
    onSuccess: (_data, vars) => {
      void queryClient.invalidateQueries({ queryKey: accountKeys.approvals() });
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.remoteDevices() });
      toast.success(
        vars.approve
          ? m.account_approval_decision_sent({}, { locale })
          : m.account_request_denied({}, { locale })
      );
    },
    onError: err => {
      toast.error(
        err instanceof Error ? err.message : m.account_failed_to_send_decision({}, { locale })
      );
    },
  });

  const handleCloseRevoke = useCallback(() => {
    setRevokeTarget(null);
    setRevokeApprovalFailure(null);
  }, []);

  const handleRevokeSignInNotice = useCallback(
    (notice: AccountSignInNoticeView) => {
      const matched = devices.find(device => device.id === notice.deviceId);
      if (matched) {
        setRevokeTarget(matched);
        return;
      }
      setRevokeTarget({
        id: notice.deviceId,
        name: notice.name,
        kind: notice.kind,
        admin: false,
        thisDevice: false,
        lastSeenAt: notice.at,
        lastSeenLabel: notice.whenLabel,
        keyFingerprint: "",
        scopesOnLocal: [],
      });
    },
    [devices]
  );

  return {
    renameTarget,
    setRenameTarget,
    renameError,
    clearRenameError: () => setRenameError(null),
    isRenaming: renameMutation.isPending,
    handleConfirmRename: (device: AccountDeviceFixture, name: string) => {
      setRenameError(null);
      renameMutation.mutate({ id: device.id, name, scope: renameScope.current });
    },
    revokeTarget,
    setRevokeTarget,
    revokeApprovalFailure,
    isRevoking: revokeMutation.isPending || retryApprovalMutation.isPending,
    handleToggleAdmin: (device: AccountDeviceFixture, nextAdmin: boolean) =>
      toggleAdminMutation.mutate({ id: device.id, admin: nextAdmin }),
    handleConfirmRevoke: (device: AccountDeviceFixture, enableApproval: boolean) =>
      revokeMutation.mutate({ device, enableApproval }),
    handleRetryEnableApproval: () => retryApprovalMutation.mutate(),
    handleCloseRevoke,
    handleApprove: (approvalId: string) =>
      decideApprovalMutation.mutate({ id: approvalId, approve: true }),
    handleDeny: (approvalId: string) =>
      decideApprovalMutation.mutate({ id: approvalId, approve: false }),
    handleRevokeSignInNotice,
  };
}
