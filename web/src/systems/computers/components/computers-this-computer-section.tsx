import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";
import { Sparkles, TriangleAlert } from "@compozy/ui/icons";

import { Button, CopyIconButton, Pill, Spinner, Switch } from "@compozy/ui";

import { SettingRow } from "@/systems/settings/components/setting-row";
import { SettingsGroup } from "@/systems/settings/components/settings-group";

import { modelLine } from "../lib/model-line";
import {
  type AccountDeviceFixture,
  type AccountStateFixture,
  type LocalComputerFixture,
  type PendingApprovalFixture,
  type RemoteScope,
} from "../lib/remote-computers-types";
import { ComputerPlatformIcon } from "./computer-platform-icon";
import { LocalDevicesDisclosure } from "./local-devices-disclosure";
import { PhoneAppRow } from "./phone-app-row";
import { ThisComputerNameRow } from "./this-computer-name-row";

export interface ComputersThisComputerSectionProps {
  account: AccountStateFixture;
  local: LocalComputerFixture;
  hasRemoteComputers: boolean;
  devices: readonly AccountDeviceFixture[];
  pendingApprovals: readonly PendingApprovalFixture[];
  defaultDevicesOpen?: boolean;
  remoteLinkActivation?: ReactNode;
  remoteToggleDisabled?: boolean;
  onRequestToggleRunAgents: (next: boolean) => void;
  onToggleRemoteEnabled: (next: boolean) => void;
  onToggleHostedRoute?: (next: boolean) => void;
  onToggleRequireApproval: (next: boolean) => void;
  onToggleDeviceScope: (deviceId: string, scope: RemoteScope, next: boolean) => void;
  onApprovePending: (approvalId: string, deviceId: string) => void;
  onDenyPending: (approvalId: string, deviceId: string) => void;
  onRequestRevokeDevice: (device: AccountDeviceFixture) => void;
  onRequestRename?: () => void;
  onUpgrade?: () => void;
}

/** Shows why an enabled route does not work now. */
function RouteWarning({ text }: { text: string }) {
  return (
    <span className="inline-flex items-center gap-1.5 text-warning">
      <TriangleAlert aria-hidden="true" className="size-3.5 shrink-0" />
      <span className="wrap-anywhere">{text}</span>
    </span>
  );
}

function HostedRouteDescription({
  account,
  local,
}: Pick<ComputersThisComputerSectionProps, "account" | "local">) {
  const locale = useLocale();

  if (!local.hostedRouteEnabled) {
    return (
      <span>
        {m.computers_reach_this_computer_from_any_network_or_your({}, { locale })}
        {account.cloudRoutesUsed}
        {m.computers_of({}, { locale })} {account.cloudRoutesLimit}
        {m.computers_hosted_routes_used({}, { locale })}
      </span>
    );
  }
  if (local.hostedRouteState === "ready") {
    return (
      <span className="inline-flex flex-wrap items-center gap-1.5">
        <Pill form="plain" size="xs" tone="success">
          <Pill.Dot />
          {m.computers_hosted_route_ready({}, { locale })}
        </Pill>
        {local.hostedUrl ? (
          <>
            <span aria-hidden="true" className="size-0.5 rounded-full bg-faint" />
            <span className="font-mono text-mono-id text-fg">{local.hostedUrl}</span>
            <CopyIconButton
              className="size-5 text-subtle hover:text-fg"
              copiedLabel={m.computers_hosted_address_copied({}, { locale })}
              copiedToastLabel={m.computers_hosted_address_copied({}, { locale })}
              copyLabel={m.computers_copy_hosted_route_address({}, { locale })}
              value={`https://${local.hostedUrl}`}
            />
          </>
        ) : null}
      </span>
    );
  }
  if (local.hostedRouteState === "starting") {
    return (
      <span className="inline-flex items-center gap-1.5 text-muted-foreground">
        <Spinner aria-hidden="true" className="size-3" />
        <span>{m.computers_starting_hosted_route({}, { locale })}</span>
      </span>
    );
  }
  return (
    <RouteWarning
      text={
        local.hostedRouteError ??
        m.computers_hosted_route_is_temporarily_unreachable({}, { locale })
      }
    />
  );
}

function HostedRouteSubRow({
  account,
  local,
  onToggleHostedRoute,
  onUpgrade,
}: Pick<
  ComputersThisComputerSectionProps,
  "account" | "local" | "onToggleHostedRoute" | "onUpgrade"
>) {
  const locale = useLocale();

  if (account.plan !== "pro") {
    return (
      <SettingRow
        className="pl-8"
        control={
          <div className="flex items-center gap-2">
            <Pill size="xs" tone="brand">
              {m.computers_part_of_pro({}, { locale })}
            </Pill>
            {onUpgrade ? (
              <Button onClick={onUpgrade} size="xs" type="button" variant="secondary">
                <Sparkles aria-hidden="true" />
                {m.computers_upgrade({}, { locale })}
              </Button>
            ) : null}
          </div>
        }
        description={m.computers_hosted_route_is_part_of_pro_reach_this({}, { locale })}
        label={m.computers_hosted_route({}, { locale })}
      />
    );
  }

  return (
    <SettingRow
      className="pl-8"
      control={
        onToggleHostedRoute ? (
          <Switch
            aria-label={m.computers_hosted_route({}, { locale })}
            checked={local.hostedRouteEnabled}
            onCheckedChange={onToggleHostedRoute}
          />
        ) : (
          <Pill size="xs" tone={local.hostedRouteEnabled ? "success" : "neutral"}>
            {local.hostedRouteEnabled
              ? m.computers_on_9({}, { locale })
              : m.computers_off({}, { locale })}
          </Pill>
        )
      }
      description={<HostedRouteDescription account={account} local={local} />}
      label={m.computers_hosted_route({}, { locale })}
    />
  );
}

/** The machine, the name and the model, as in the rows of the other computers. */
function ThisComputerTitle({ local }: Pick<ComputersThisComputerSectionProps, "local">) {
  const locale = useLocale();

  const model = modelLine(local);
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
      <ComputerPlatformIcon iconKind={local.iconKind} platform={local.platform} size="md" />
      <span className="min-w-0 wrap-anywhere">
        {local.name && local.name !== "This computer"
          ? m.computers_this_computer_name_9({ name: local.name }, { locale })
          : m.computers_this_computer({}, { locale })}
      </span>
      {model ? (
        <span className="text-meta font-normal tracking-normal text-muted-foreground">{model}</span>
      ) : null}
    </span>
  );
}

/**
 * Block 1 of Settings → Computers (`_uiux.md` U1):
 * Run agents toggle, Remote access toggle, and indented Hosted route,
 * Require approval, and Devices sub-rows inside a single panelbox.
 */
export function ComputersThisComputerSection({
  account,
  local,
  hasRemoteComputers,
  devices,
  pendingApprovals,
  defaultDevicesOpen,
  remoteLinkActivation,
  remoteToggleDisabled,
  onRequestToggleRunAgents,
  onToggleRemoteEnabled,
  onToggleHostedRoute,
  onToggleRequireApproval,
  onToggleDeviceScope,
  onApprovePending,
  onDenyPending,
  onRequestRevokeDevice,
  onRequestRename,
  onUpgrade,
}: ComputersThisComputerSectionProps) {
  const locale = useLocale();

  const runAgentsDisabled = !hasRemoteComputers && local.localRunAgents;
  const acceptsPhones = account.plan === "pro" && local.hostedRouteEnabled;

  return (
    <SettingsGroup
      data-testid="computers-this-computer"
      title={<ThisComputerTitle local={local} />}
    >
      {local.linked && onRequestRename ? <ThisComputerNameRow onRename={onRequestRename} /> : null}

      <SettingRow
        control={
          <Switch
            aria-label={m.computers_run_agents_on_this_computer({}, { locale })}
            checked={local.localRunAgents}
            disabled={runAgentsDisabled}
            onCheckedChange={onRequestToggleRunAgents}
          />
        }
        description={
          runAgentsDisabled
            ? m.computers_add_a_computer_first_before_turning_off_agents({}, { locale })
            : local.localRunAgents
              ? m.computers_turn_off_to_use_this_app_only_to({}, { locale })
              : m.computers_this_computer_only_controls_your_other_computers_existing(
                  {},
                  { locale }
                )
        }
        label={m.computers_run_agents_on_this_computer({}, { locale })}
      />

      <SettingRow
        control={
          <Switch
            aria-label={m.computers_remote_access({}, { locale })}
            checked={local.remoteEnabled}
            disabled={remoteToggleDisabled}
            onCheckedChange={onToggleRemoteEnabled}
          />
        }
        description={
          !local.remoteEnabled ? (
            m.computers_no_other_device_can_connect_to_this_computer({}, { locale })
          ) : local.remoteError ? (
            <RouteWarning text={local.remoteError} />
          ) : (
            m.computers_your_other_devices_can_connect_to_this_computer({}, { locale })
          )
        }
        label={m.computers_remote_access({}, { locale })}
      />

      {remoteLinkActivation}

      {local.remoteEnabled ? (
        <>
          <HostedRouteSubRow
            account={account}
            local={local}
            onToggleHostedRoute={onToggleHostedRoute}
            onUpgrade={onUpgrade}
          />

          {acceptsPhones ? <PhoneAppRow /> : null}

          <SettingRow
            className="pl-8"
            control={
              <Switch
                aria-label={m.computers_require_approval_for_new_devices({}, { locale })}
                checked={local.requireDeviceApproval}
                onCheckedChange={onToggleRequireApproval}
              />
            }
            description={m.computers_hold_the_first_connection_from_an_unknown_device(
              {},
              { locale }
            )}
            help={m.computers_when_off_any_device_signed_in_to_your({}, { locale })}
            label={m.computers_require_approval_for_new_devices({}, { locale })}
          />

          <LocalDevicesDisclosure
            defaultOpen={defaultDevicesOpen}
            devices={devices}
            onApprovePending={onApprovePending}
            onDenyPending={onDenyPending}
            onRequestRevokeDevice={onRequestRevokeDevice}
            onToggleDeviceScope={onToggleDeviceScope}
            pendingApprovals={pendingApprovals}
          />
        </>
      ) : null}
    </SettingsGroup>
  );
}
