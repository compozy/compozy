import type { Locale } from "@compozy/i18n";
import * as restart from "@compozy/i18n/messages/restart";
import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { use, useState } from "react";
import { Plus } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

import { notifyUser } from "@/lib/user-feedback";
import {
  AccountGraceSignInPrompt,
  AccountRevokeDeviceDialog,
  ConnectedUpgradeSheet,
} from "@/systems/account";
import {
  AccountComputersSection,
  AddComputerDialog,
  ComputerDetailsPanel,
  ComputersBanners,
  ComputersListSection,
  ComputersThisComputerSection,
  DisableLocalAgentsDialog,
  GatewayUpgradeNotice,
  LoadBalancingSection,
  RemoveComputerDialog,
  RemoteLinkActivation,
  useComputersSettingsPage,
  type ComputerFixture,
} from "@/systems/computers";
import { OsShellContext } from "@/systems/os";
import {
  RestartImpactDialog,
  SettingsPageFrame,
  SettingsPageState,
  SettingsRenameDialog,
  useSettingsTopbar,
} from "@/systems/settings";

/**
 * Settings → Computers (`_uiux.md` U1, U2, U7, U9):
 * - This computer (Run agents, Remote access, Hosted route Pro paywall/toggle,
 *   Require approval for new devices, Devices disclosure)
 * - Computers list with Free slot meter, status, Needs Pro Upgrade CTA, route, load,
 *   inline routes & permissions disclosures
 * - On your account (linked elsewhere, one-click Add or Pro paywall)
 * - Add computer modal (SSH with plan-limit Upgrade CTA, On your account, Link with a command)
 * - Right-docked Computer details panel
 */
export function ComputersSettingsPage() {
  const locale = useLocale();

  const shell = use(OsShellContext);
  const view = useComputersSettingsPage({
    openTerminalWindow: spec => shell?.coordinator.userOpen(spec),
  });

  const [update, setUpdate] = useState<{ computer: ComputerFixture; open: boolean } | null>(null);

  useSettingsTopbar({
    actions:
      view.isGraceMode || view.computers.length === 0 ? undefined : (
        <Button
          data-testid="computers-add-button"
          onClick={() => view.setAddDialogOpen(true)}
          size="sm"
          type="button"
          variant="secondary"
        >
          <Plus aria-hidden="true" />
          {m.web_routes_add_computer({}, { locale })}
        </Button>
      ),
  });

  if (view.isLoading) {
    return <SettingsPageState slug="computers" state="loading" />;
  }

  if (view.error) {
    return (
      <SettingsPageState
        error={view.error}
        onRetry={view.handleRetryCloud}
        slug="computers"
        state="error"
      />
    );
  }

  if (view.isGraceMode) {
    return (
      <SettingsPageFrame slug="computers" width="wide">
        <AccountGraceSignInPrompt
          onSignIn={view.handleGoToSignIn}
          testId="computers-grace-sign-in-prompt"
        />
      </SettingsPageFrame>
    );
  }

  return (
    <>
      <SettingsPageFrame meta={computersSettingsMeta(view, locale)} slug="computers" width="wide">
        <GatewayUpgradeNotice />
        <ComputersBanners
          cloudUnreachable={view.cloudUnreachable}
          onDismissUninstallWarning={() => view.setUninstallWarning(null)}
          onRetryCloud={view.handleRetryCloud}
          uninstallWarning={view.uninstallWarning}
        />

        <ComputersThisComputerSection
          account={view.account}
          devices={view.localDevices}
          hasRemoteComputers={view.computers.length > 0}
          local={view.local}
          onApprovePending={approvalId => view.handleApproveLocalPending(approvalId)}
          onDenyPending={approvalId => view.handleDenyLocalPending(approvalId)}
          onRequestRename={() => view.localRename.setOpen(true)}
          onRequestRevokeDevice={view.setRevokeTarget}
          onRequestToggleRunAgents={view.handleRequestToggleRunAgents}
          onToggleDeviceScope={view.handleToggleLocalDeviceScope}
          onToggleHostedRoute={view.handleToggleHostedRoute}
          onToggleRemoteEnabled={view.handleToggleRemoteEnabled}
          onToggleRequireApproval={view.handleToggleRequireApproval}
          onUpgrade={view.handleOpenUpgrade}
          pendingApprovals={view.localPendingApprovals}
          remoteLinkActivation={
            <RemoteLinkActivation
              activation={view.remoteLinkActivation}
              inSettings
              onCancel={view.cancelRemoteLink}
            />
          }
          remoteToggleDisabled={view.remoteToggleDisabled}
        />

        <ComputersListSection
          account={view.account}
          computers={view.computers}
          onAddComputer={() => view.setAddDialogOpen(true)}
          onOpenDetails={(computer, tab) => view.openDetails(computer, tab)}
          onRemove={view.setRemoveTarget}
          onRemoveRoute={view.handleRemoveRoute}
          onRename={view.setRenameTarget}
          onToggleEnabled={view.handleToggleEnabled}
          onUpgrade={view.handleOpenUpgrade}
          selectedComputerId={view.selectedComputer?.id ?? null}
        />

        <AccountComputersSection
          account={view.account}
          addingComputerId={view.addingAccountId}
          computers={view.unaddedComputers}
          onAddAccountComputer={view.handleAddAccountComputer}
          onUpgrade={view.handleOpenUpgrade}
        />

        <LoadBalancingSection
          computers={view.computers}
          enabled={view.loadBalancingEnabled}
          isPending={view.isUpdatingLoadBalancing}
          local={view.local}
          onChangeComputerWeight={view.handleChangeComputerWeight}
          onChangeLocalWeight={view.handleChangeLocalWeight}
          onToggleEnabled={view.handleToggleLoadBalancing}
        />
      </SettingsPageFrame>

      {view.selectedComputer ? (
        <ComputerDetailsPanel
          computer={view.selectedComputer}
          currentDeviceName={view.currentDeviceName}
          editablePermissions={view.currentDeviceIsAdmin}
          initialTab={view.detailsTab}
          liveUpdateState={view.liveUpdateState}
          liveUpdateSteps={view.liveUpdateSteps}
          onCheckVersion={view.handleCheckVersion}
          onOpenChange={open => {
            if (!open) view.closeDetails();
          }}
          onRemoveRoute={routeId => {
            if (view.selectedComputer) {
              view.handleRemoveRoute(view.selectedComputer, routeId);
            }
          }}
          onRetryConnection={view.handleRetryConnection}
          onRetryProviders={view.selectedProviders.refetch}
          onSignInProvider={(provider, command) => {
            void view.selectedProviders.signInProvider(provider, command);
          }}
          onStartUpdate={() => {
            if (view.selectedComputer) setUpdate({ computer: view.selectedComputer, open: true });
          }}
          onToggleScope={(scope, next) => {
            if (view.selectedComputer) {
              view.handleToggleComputerScope(view.selectedComputer, scope, next);
            }
          }}
          open
          placement="pane"
          providersError={view.selectedProviders.error}
          providersLoading={view.selectedProviders.isLoading}
          showRouteReorder={false}
          signingInProviderId={view.selectedProviders.signingInProviderId}
        />
      ) : null}

      {update ? (
        <RestartImpactDialog
          onNow={async () => {
            // The details panel follows the update, so the dialog does not wait for its end.
            void view.handleStartUpdate(update.computer);
          }}
          onOpenChange={open => setUpdate({ ...update, open })}
          onWaiting={() =>
            notifyUser({
              message: restart.restart_computer_updates_when_idle(
                { computer: update.computer.name },
                { locale }
              ),
              tone: "success",
            })
          }
          open={update.open}
          target={{
            request: { action: "update", targets: ["runtime"] },
            computer: { id: update.computer.id, name: update.computer.name },
          }}
        />
      ) : null}

      <AddComputerDialog
        accountEmail={view.account.email || m.web_routes_your_account({}, { locale })}
        isFreePlan={view.account.plan === "free"}
        live={view.addComputer.controller}
        onClose={() => view.setAddDialogOpen(false)}
        onOpenComputer={name => {
          view.setAddDialogOpen(false);
          const match = view.computers.find(c => c.name === name);
          if (match) view.openDetails(match, "status");
        }}
        onUpgrade={view.handleOpenUpgradeFromAdd}
        open={view.addDialogOpen}
        sshSuggestions={view.addComputer.sshSuggestions}
        unaddedComputers={view.addComputer.unaddedComputers}
      />

      <RemoveComputerDialog
        computer={view.removeTarget}
        isFreePlan={view.account.plan === "free"}
        isPending={view.isRemoving}
        onClose={() => view.setRemoveTarget(null)}
        onConfirm={view.handleConfirmRemove}
      />

      <ComputersRenameDialogs view={view} />

      <AccountRevokeDeviceDialog
        approvalFailure={view.revokeApprovalFailure}
        device={view.revokeTarget}
        isPending={view.isRevoking}
        localRemoteEnabled={view.local.remoteEnabled}
        onClose={view.closeRevokeDialog}
        onConfirm={view.handleConfirmRevokeDevice}
        onRetryEnableApproval={view.handleRetryEnableApproval}
        requireDeviceApproval={view.local.requireDeviceApproval}
      />

      <DisableLocalAgentsDialog
        isPending={view.isUpdatingLocalSettings}
        local={view.local}
        onClose={() => view.setDisableAgentsOpen(false)}
        onConfirm={view.handleConfirmDisableAgents}
        open={view.disableAgentsOpen}
      />

      {view.fallbackUpgradeSheet ? (
        <ConnectedUpgradeSheet sheet={view.fallbackUpgradeSheet} />
      ) : null}
    </>
  );
}

type ComputersSettingsView = ReturnType<typeof useComputersSettingsPage>;

function computersSettingsMeta(
  view: Pick<ComputersSettingsView, "account" | "computers" | "local">,
  locale: Locale
) {
  const connectedCount = view.computers.filter(
    item => item.status === "connected" || item.status === "needs_attention"
  ).length;
  const needsProCount = view.computers.filter(item => item.status === "needs_pro").length;

  return [
    {
      key: "connected",
      content: (
        <span data-testid="computers-connected-count">
          <span className="font-medium text-muted-foreground">
            {connectedCount.toLocaleString(locale)}
          </span>{" "}
          {connectedCount === 1
            ? m.web_routes_computer_connected({}, { locale })
            : m.web_routes_computers_connected({}, { locale })}
        </span>
      ),
    },
    ...(needsProCount > 0
      ? [
          {
            key: "needs-pro",
            content: (
              <span data-testid="computers-needs-pro-count">
                {needsProCount.toLocaleString(locale)}
                {m.web_routes_need_pro({}, { locale })}
              </span>
            ),
          },
        ]
      : []),
    ...(view.account.signedIn &&
    view.account.plan === "free" &&
    view.account.remoteComputersLimit !== null
      ? [
          {
            key: "free-slot",
            content: (
              <span data-testid="computers-free-slot">
                {view.account.remoteComputersUsed}
                {m.web_routes_of({}, { locale })}
                {view.account.remoteComputersLimit}
                {m.web_routes_remote_computers_used({}, { locale })}
              </span>
            ),
          },
        ]
      : []),
    ...(view.local.remoteEnabled
      ? [
          {
            key: "remote-enabled",
            content: (
              <span data-testid="computers-remote-on">
                {m.web_routes_remote_access_on({}, { locale })}
              </span>
            ),
          },
        ]
      : []),
  ];
}

/** Rename dialogs for added computers and for this computer, which both reach CompozyOS Cloud. */
function ComputersRenameDialogs({ view }: { view: ComputersSettingsView }) {
  const locale = useLocale();

  const renameTarget = view.renameTarget;
  return (
    <>
      <SettingsRenameDialog
        description={m.web_routes_change_the_name_shown_for_this_computer_on({}, { locale })}
        eyebrow={m.web_routes_computers({}, { locale })}
        initialName={renameTarget?.name ?? ""}
        label={m.web_routes_display_name({}, { locale })}
        onNameChange={view.clearRenameError}
        onOpenChange={open => {
          if (!open) view.setRenameTarget(null);
        }}
        onSubmit={name => {
          if (renameTarget) view.handleConfirmRename(renameTarget, name);
        }}
        open={renameTarget !== null}
        pending={view.isRenaming}
        requestError={view.renameError}
        testId="rename-computer"
        title={m.web_routes_rename_value(
          { value: String(renameTarget?.name ?? m.web_routes_computer_fallback({}, { locale })) },
          { locale }
        )}
      />

      <SettingsRenameDialog
        description={m.web_routes_your_other_devices_including_the_hosted_browser_on(
          {},
          { locale }
        )}
        eyebrow={m.web_routes_this_computer({}, { locale })}
        initialName={view.local.name}
        label={m.web_routes_computer_name({}, { locale })}
        onNameChange={view.localRename.clearError}
        onOpenChange={view.localRename.setOpen}
        onSubmit={view.localRename.rename}
        open={view.localRename.open}
        pending={view.localRename.isPending}
        requestError={view.localRename.error}
        testId="rename-this-computer"
        title={m.web_routes_rename_name({ name: view.local.name }, { locale })}
      />
    </>
  );
}
