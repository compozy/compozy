import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useRouter } from "@tanstack/react-router";

import { toast } from "@compozy/ui";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import {
  accountKeys,
  accountStatusOptions,
  isAccountCloudUnreachableError,
  isAccountGraceActive,
  patchAccountDevice,
  toAccountView,
  useOptionalUpgradeSheetActions,
  useUpgradeSheet,
  type OpenUpgradeSheetOptions,
} from "@/systems/account";

import {
  addAccountComputer,
  ComputersApiError,
  fetchComputerSetupStatus,
  openComputersStream,
  patchComputer,
  removeComputer,
  removeComputerRoute,
  startComputerUpdate,
} from "../adapters/computers-api";
import type { ComputerDetailsTabId } from "../components/computer-details-panel";
import {
  isComputersCloudUnreachableError,
  toAvailableComputerView,
  toComputerView,
  toLocalComputerView,
} from "../lib/computer-view";
import { computerRegistryKeys } from "../lib/query-keys";
import { availableComputersOptions } from "../lib/query-options";
import { buildLiveUpdateSteps, toLiveUpdateState } from "../lib/ssh-setup-view";
import type {
  AccountStateFixture,
  AccountUnaddedComputerFixture,
  ComputerFixture,
  LocalComputerFixture,
  RemoteScope,
} from "../mocks/remote-computers-types";
import type { ComputerSetupStatusPayload } from "../types";
import { useComputerProviders, type UseComputerProvidersOptions } from "./use-computer-providers";
import { useComputerRename } from "./use-computer-rename";
import { useComputers } from "./use-computers";
import { useLiveAddComputer } from "./use-live-add-computer";
import { useLocalComputerRename } from "./use-local-computer-rename";
import { useLocalComputerSettings } from "./use-local-computer-settings";
import { useLocalRemoteControls } from "./use-local-remote-controls";

const FALLBACK_ACCOUNT: AccountStateFixture = {
  signedIn: false,
  accountId: "signed_out",
  get name() {
    return m.computers_account();
  },
  email: "",
  provider: null,
  source: "session",
  tokenName: null,
  marketingOptIn: false,
  installationLinked: false,
  plan: "free",
  remoteComputersUsed: 0,
  remoteComputersLimit: 1,
  cloudRoutesUsed: 0,
  cloudRoutesLimit: 0,
  paymentIssue: false,
  cancelAtPeriodEnd: false,
  renewsAt: null,
  endsAt: null,
  formerSubscriber: false,
  cloudUnreachable: false,
  hostedRouteGraceDaysLeft: null,
};

export function useComputersSettingsPage(options: UseComputerProvidersOptions = {}) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const router = useRouter();
  const sharedUpgradeSheet = useOptionalUpgradeSheetActions();
  const localUpgradeSheet = useUpgradeSheet();

  const openUpgrade = useCallback(
    (options?: OpenUpgradeSheetOptions) => {
      if (sharedUpgradeSheet) {
        sharedUpgradeSheet.openUpgradeSheet(options);
        return;
      }
      localUpgradeSheet.openUpgradeSheet(options);
    },
    [sharedUpgradeSheet, localUpgradeSheet]
  );

  const accountQuery = useQuery(accountStatusOptions());
  const signedIn = Boolean(accountQuery.data?.signed_in);
  const currentDeviceId = accountQuery.data?.device?.id ?? null;
  const currentDeviceIsAdmin = Boolean(accountQuery.data?.device?.admin);
  const currentDeviceName =
    accountQuery.data?.device?.name ?? m.computers_this_device({}, { locale });

  const computersQuery = useComputers({
    enabled: signedIn,
    stream: signedIn,
    withHostResources: true,
  });
  const availableQuery = useQuery(availableComputersOptions(signedIn));
  const localRemote = useLocalRemoteControls({
    signedIn,
    currentDeviceId,
    currentDeviceIsAdmin,
    onPlanRequired: () => openUpgrade(),
  });
  const computerRename = useComputerRename();
  const localRename = useLocalComputerRename();
  const localSettings = useLocalComputerSettings({
    signedIn,
    localRunAgents: computersQuery.local?.run_agents ?? true,
  });

  const [addDialogOpen, setAddDialogOpen] = useState(false);
  const [selectedComputerId, setSelectedComputerId] = useState<string | null>(null);
  const [detailsTab, setDetailsTab] = useState<ComputerDetailsTabId>("status");
  const [removeTarget, setRemoveTarget] = useState<ComputerFixture | null>(null);
  const [uninstallWarning, setUninstallWarning] = useState<string | null>(null);
  const [addingAccountId, setAddingAccountId] = useState<string | null>(null);
  const [updateSetupId, setUpdateSetupId] = useState<string | null>(null);
  const [updateStatus, setUpdateStatus] = useState<ComputerSetupStatusPayload | null>(null);

  const cloudUnreachable =
    isAccountCloudUnreachableError(accountQuery.error) ||
    isComputersCloudUnreachableError(computersQuery.error) ||
    isComputersCloudUnreachableError(availableQuery.error);

  const account = useMemo<AccountStateFixture>(() => {
    if (!accountQuery.data) {
      return { ...FALLBACK_ACCOUNT, cloudUnreachable };
    }
    return toAccountView(accountQuery.data, { cloudUnreachable });
  }, [accountQuery.data, cloudUnreachable]);

  const computers = useMemo<ComputerFixture[]>(
    () =>
      computersQuery.computers.map(computer =>
        toComputerView(computer, { locale, load: computersQuery.hostResources.get(computer.id) })
      ),
    [locale, computersQuery.computers, computersQuery.hostResources]
  );

  const local = useMemo<LocalComputerFixture>(
    () =>
      toLocalComputerView(computersQuery.local, {
        name: accountQuery.data?.device?.name ?? m.computers_this_computer({}, { locale }),
        remote: localRemote.remoteStatus,
        activeLocalSessions: localSettings.activeLocalSessions,
        load: computersQuery.hostResources.get(LOCAL_COMPUTER_ID),
      }),
    [
      locale,
      computersQuery.local,
      computersQuery.hostResources,
      accountQuery.data?.device?.name,
      localRemote.remoteStatus,
      localSettings.activeLocalSessions,
    ]
  );

  const unaddedComputers = useMemo<AccountUnaddedComputerFixture[]>(() => {
    const items: AccountUnaddedComputerFixture[] = [];
    for (const item of availableQuery.data?.computers ?? []) {
      if (!item.added) {
        items.push(toAvailableComputerView(item));
      }
    }
    return items;
  }, [availableQuery.data?.computers]);

  const selectedComputerBase = useMemo(
    () => computers.find(item => item.id === selectedComputerId) ?? null,
    [computers, selectedComputerId]
  );
  const selectedProviders = useComputerProviders(selectedComputerBase, options);
  const selectedComputer = useMemo<ComputerFixture | null>(
    () =>
      selectedComputerBase
        ? { ...selectedComputerBase, providers: selectedProviders.providers }
        : null,
    [selectedComputerBase, selectedProviders.providers]
  );

  const openDetails = useCallback(
    (computer: ComputerFixture, tab: ComputerDetailsTabId = "status") => {
      setSelectedComputerId(computer.id);
      setDetailsTab(tab);
      setUpdateSetupId(null);
      setUpdateStatus(null);
    },
    []
  );

  const addComputer = useLiveAddComputer({
    open: addDialogOpen,
    signedIn,
    addedComputers: computersQuery.computers,
    onOpenModal: () => setAddDialogOpen(true),
    onRequestRemoveById: computerId => {
      const target = computers.find(item => item.id === computerId) ?? null;
      setAddDialogOpen(false);
      if (target) setRemoveTarget(target);
    },
    onPlanRequired: () => openUpgrade(),
  });

  useEffect(() => {
    if (!updateSetupId) return;
    return openComputersStream({
      onComputerSetup: change => {
        if (change.setup_id !== updateSetupId) return;
        setUpdateStatus(prev => ({
          setup_id: updateSetupId,
          computer_id: change.computer_id ?? prev?.computer_id ?? null,
          state: change.state ?? prev?.state ?? "running",
          step: change.step ?? prev?.step ?? "verify",
          prompt: change.prompt ?? null,
          error: change.error ?? null,
        }));
        if (change.state === "done") {
          void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.all });
        }
      },
    });
  }, [updateSetupId, queryClient]);

  const toggleEnabledMutation = useMutation({
    mutationFn: ({ id, enabled }: { id: string; enabled: boolean }) =>
      patchComputer(id, { enabled }),
    onSuccess: (_data, vars) => {
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.all });
      const target = computers.find(item => item.id === vars.id);
      toast.message(
        vars.enabled
          ? m.computers_turned_on_value({
              value: String(target?.name ?? m.computers_generic_name()),
            })
          : m.computers_turned_off_value({
              value: String(target?.name ?? m.computers_generic_name()),
            })
      );
    },
    onError: err =>
      toast.error(err instanceof Error ? err.message : m.computers_failed_to_update_computer()),
  });

  const removeMutation = useMutation({
    mutationFn: ({
      computer,
      unlink,
      uninstall,
    }: {
      computer: ComputerFixture;
      unlink: boolean;
      uninstall: boolean;
    }) => removeComputer(computer.id, { unlink, uninstall }),
    onSuccess: (response, vars) => {
      setRemoveTarget(null);
      if (selectedComputerId === vars.computer.id) setSelectedComputerId(null);
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.all });
      void queryClient.invalidateQueries({ queryKey: accountKeys.status() });

      if (response.uninstall === "failed") {
        setUninstallWarning(
          m.computers_removed_name_locally_but_uninstalling_over_ssh_didnt({
            name: vars.computer.name,
            value: String(vars.computer.sshTarget ?? vars.computer.name),
          })
        );
        return;
      }
      toast.success(m.computers_removed_name({ name: vars.computer.name }));
    },
    onError: err =>
      toast.error(err instanceof Error ? err.message : m.computers_failed_to_remove_computer()),
  });

  const removeRouteMutation = useMutation({
    mutationFn: ({ computerId, routeId }: { computerId: string; routeId: string }) =>
      removeComputerRoute(computerId, routeId),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.all });
      toast.message(m.computers_removed_learned_route());
    },
    onError: err =>
      toast.error(err instanceof Error ? err.message : m.computers_failed_to_remove_route()),
  });

  const addAccountMutation = useMutation({
    mutationFn: (computer: AccountUnaddedComputerFixture) =>
      addAccountComputer(computer.id, computer.name),
    onMutate: computer => setAddingAccountId(computer.id),
    onSettled: () => setAddingAccountId(null),
    onSuccess: (_data, computer) => {
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.all });
      void queryClient.invalidateQueries({ queryKey: accountKeys.status() });
      toast.success(m.computers_added_name_to_your_computers({ name: computer.name }));
    },
    onError: err => {
      if (
        err instanceof ComputersApiError &&
        (err.code === "plan_required" || err.code === "plan_limit_reached")
      ) {
        toast.error(
          err.code === "plan_required"
            ? m.computers_this_computer_can_only_be_reached_through_the_hosted_route_pro()
            : m.computers_free_includes_1_remote_computer_upgrade_to_pro()
        );
        openUpgrade();
        return;
      }
      toast.error(err instanceof Error ? err.message : m.computers_failed_to_add_computer_9());
    },
  });

  const handleToggleComputerScope = useCallback(
    (computer: ComputerFixture, scope: RemoteScope, next: boolean) => {
      if (!currentDeviceId) return;
      const set = new Set<RemoteScope>(computer.scopes);
      if (next) set.add(scope);
      else set.delete(scope);
      void patchAccountDevice(currentDeviceId, { scopes: { [computer.id]: [...set] } })
        .then(() => {
          void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.all });
          toast.message(
            next
              ? m.computers_allowed_scope_on_name({ scope, name: computer.name })
              : m.computers_turned_off_scope_on_name({ scope, name: computer.name })
          );
        })
        .catch(err =>
          toast.error(
            err instanceof Error ? err.message : m.computers_failed_to_update_permissions()
          )
        );
    },
    [currentDeviceId, queryClient]
  );

  const handleStartUpdate = useCallback(async (computer: ComputerFixture) => {
    try {
      const started = await startComputerUpdate(computer.id);
      setUpdateSetupId(started.setup_id);
      setUpdateStatus({
        setup_id: started.setup_id,
        computer_id: computer.id,
        state: "running",
        step: "verify",
        prompt: null,
        error: null,
      });
      const polled = await fetchComputerSetupStatus(started.setup_id).catch(() => null);
      if (polled) setUpdateStatus(polled);
    } catch (err) {
      setUpdateStatus({
        setup_id: "error",
        computer_id: computer.id,
        state: "failed",
        step: "verify",
        prompt: null,
        error: { error: err instanceof Error ? err.message : m.computers_failed_to_start_update() },
      });
    }
  }, []);

  const addDialogStateRef = useRef({
    open: addDialogOpen,
    sshStage: addComputer.controller.sshStage,
    onRetrySetup: addComputer.controller.onRetrySetup,
  });
  useEffect(() => {
    addDialogStateRef.current = {
      open: addDialogOpen,
      sshStage: addComputer.controller.sshStage,
      onRetrySetup: addComputer.controller.onRetrySetup,
    };
  }, [addDialogOpen, addComputer.controller.sshStage, addComputer.controller.onRetrySetup]);

  const handleOpenUpgradeFromAdd = useCallback(() => {
    openUpgrade({
      onUpgraded: () => {
        const current = addDialogStateRef.current;
        if (current.open && current.sshStage === "plan_limit") {
          current.onRetrySetup();
        }
      },
    });
  }, [openUpgrade]);

  const handleRetryCloud = useCallback(() => {
    void Promise.all([
      accountQuery.refetch(),
      computersQuery.refetch(),
      availableQuery.refetch(),
      localRemote.refetchRemoteStatus(),
    ]);
  }, [accountQuery, computersQuery, availableQuery, localRemote]);

  const hardError =
    signedIn && computersQuery.error && !isComputersCloudUnreachableError(computersQuery.error)
      ? computersQuery.error
      : null;

  const upgradeSheetOpen = sharedUpgradeSheet ? sharedUpgradeSheet.open : localUpgradeSheet.open;

  return {
    account,
    isGraceMode: isAccountGraceActive(accountQuery.data),
    handleGoToSignIn: () => {
      void router.navigate({ to: "/sign-in", search: { redirect: "/settings/computers" } });
    },
    local,
    localRename,
    remoteLinkActivation: localRemote.remoteLinkActivation,
    cancelRemoteLink: localRemote.cancelRemoteLink,
    remoteToggleDisabled: localRemote.remoteToggleDisabled,
    computers,
    unaddedComputers,
    localDevices: localRemote.localDevices,
    localPendingApprovals: localRemote.localPendingApprovals,
    currentDeviceIsAdmin,
    currentDeviceName,
    cloudUnreachable,
    uninstallWarning,
    setUninstallWarning,
    isLoading: accountQuery.isLoading || (signedIn && computersQuery.isLoading),
    error: hardError,
    addDialogOpen,
    setAddDialogOpen: (open: boolean) => {
      if (!open && upgradeSheetOpen) return;
      setAddDialogOpen(open);
      if (!open) addComputer.resetSetup();
    },
    addComputer,
    selectedComputer,
    selectedProviders,
    detailsTab,
    openDetails,
    closeDetails: () => setSelectedComputerId(null),
    removeTarget,
    setRemoveTarget,
    isRemoving: removeMutation.isPending,
    renameTarget: computerRename.target,
    setRenameTarget: computerRename.setTarget,
    renameError: computerRename.error,
    clearRenameError: computerRename.clearError,
    isRenaming: computerRename.isPending,
    revokeTarget: localRemote.revokeTarget,
    setRevokeTarget: localRemote.setRevokeTarget,
    revokeApprovalFailure: localRemote.revokeApprovalFailure,
    isRevoking: localRemote.isRevoking,
    closeRevokeDialog: localRemote.closeRevokeDialog,
    disableAgentsOpen: localSettings.disableAgentsOpen,
    setDisableAgentsOpen: localSettings.setDisableAgentsOpen,
    isUpdatingLocalSettings: localSettings.isUpdatingLocalSettings,
    loadBalancingEnabled: computersQuery.loadBalancingEnabled,
    isUpdatingLoadBalancing: localSettings.isUpdatingLoadBalancing,
    addingAccountId,
    liveUpdateState: toLiveUpdateState(updateStatus),
    liveUpdateSteps: selectedComputer
      ? buildLiveUpdateSteps(updateStatus, selectedComputer.name)
      : undefined,
    handleRequestToggleRunAgents: localSettings.handleRequestToggleRunAgents,
    handleConfirmDisableAgents: localSettings.handleConfirmDisableAgents,
    handleToggleLoadBalancing: localSettings.handleToggleLoadBalancing,
    handleChangeLocalWeight: localSettings.handleChangeLocalWeight,
    handleChangeComputerWeight: localSettings.handleChangeComputerWeight,
    handleToggleRemoteEnabled: localRemote.handleToggleRemoteEnabled,
    handleToggleHostedRoute: localRemote.handleToggleHostedRoute,
    handleToggleRequireApproval: localRemote.handleToggleRequireApproval,
    handleOpenUpgrade: () => openUpgrade(),
    handleOpenUpgradeFromAdd,
    fallbackUpgradeSheet: sharedUpgradeSheet ? null : localUpgradeSheet,
    handleToggleLocalDeviceScope: localRemote.handleToggleLocalDeviceScope,
    handleApproveLocalPending: localRemote.handleApproveLocalPending,
    handleDenyLocalPending: localRemote.handleDenyLocalPending,
    handleConfirmRevokeDevice: localRemote.handleConfirmRevokeDevice,
    handleRetryEnableApproval: localRemote.handleRetryEnableApproval,
    handleToggleEnabled: (computer: ComputerFixture, nextEnabled: boolean) =>
      toggleEnabledMutation.mutate({ id: computer.id, enabled: nextEnabled }),
    handleConfirmRename: computerRename.confirm,
    handleConfirmRemove: (
      computer: ComputerFixture,
      options: { unlink: boolean; uninstall: boolean }
    ) => removeMutation.mutate({ computer, ...options }),
    handleRemoveRoute: (computer: ComputerFixture, routeId: string) =>
      removeRouteMutation.mutate({ computerId: computer.id, routeId }),
    handleAddAccountComputer: (computer: AccountUnaddedComputerFixture) =>
      addAccountMutation.mutate(computer),
    handleRetryConnection: () => {
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.all });
    },
    handleToggleComputerScope,
    handleStartUpdate,
    handleCheckVersion: () => {
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.all });
    },
    handleRetryCloud,
  };
}
