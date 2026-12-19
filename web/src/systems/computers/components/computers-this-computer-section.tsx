import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { useState, type ReactNode } from "react";
import { Check, ShieldCheck, Sparkles, TriangleAlert, X } from "@compozy/ui/icons";

import {
  Button,
  Checkbox,
  cn,
  CopyIconButton,
  Disclosure,
  Pill,
  Spinner,
  Switch,
} from "@compozy/ui";

import { SettingRow } from "@/systems/settings/components/setting-row";
import { SettingsGroup } from "@/systems/settings/components/settings-group";

import {
  DISPLAYED_REMOTE_SCOPES,
  type AccountDeviceFixture,
  type AccountStateFixture,
  type LocalComputerFixture,
  type PendingApprovalFixture,
  type RemoteScope,
} from "../mocks/remote-computers-types";
import { ComputerPlatformIcon } from "./computer-platform-icon";
import { KeyFingerprint } from "./key-fingerprint";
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
    <span className="inline-flex items-center gap-1.5 text-warning">
      <TriangleAlert aria-hidden="true" className="size-3.5 shrink-0" />
      <span className="wrap-anywhere">
        {local.hostedRouteError ??
          m.computers_hosted_route_is_temporarily_unreachable({}, { locale })}
      </span>
    </span>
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
            size="sm"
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

function LocalDeviceBadges({ admin, thisDevice }: { admin: boolean; thisDevice: boolean }) {
  const locale = useLocale();

  return (
    <>
      {thisDevice ? (
        <Pill size="xs" tone="neutral">
          {m.computers_this_device({}, { locale })}
        </Pill>
      ) : null}
      {admin ? (
        <Pill size="xs" tone="info">
          <ShieldCheck aria-hidden="true" className="size-3" />
          {m.computers_trusted_for_admin({}, { locale })}
        </Pill>
      ) : null}
    </>
  );
}

function LocalDeviceSummary({
  device,
  grantedCount,
}: {
  device: AccountDeviceFixture;
  grantedCount: number;
}) {
  const locale = useLocale();

  const permissionsSummary =
    grantedCount === DISPLAYED_REMOTE_SCOPES.length
      ? m.computers_all_permissions({}, { locale })
      : m.computers_granted_count_of_length_permissions(
          { granted_count: grantedCount, length: DISPLAYED_REMOTE_SCOPES.length },
          { locale }
        );

  return (
    <div className="flex min-w-0 items-center gap-2.5">
      <ComputerPlatformIcon deviceKind={device.kind} size="sm" tone="muted" />
      <div className="min-w-0">
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="wrap-anywhere text-small-body font-medium text-fg">{device.name}</span>
          <LocalDeviceBadges admin={device.admin} thisDevice={device.thisDevice} />
        </div>
        <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-eyebrow text-faint">
          <span>
            {m.computers_last_seen({}, { locale })}
            {device.lastSeenLabel}
          </span>
          <span aria-hidden="true" className="size-0.5 rounded-full bg-faint" />
          <span>{permissionsSummary}</span>
        </div>
      </div>
    </div>
  );
}

function LocalDeviceRow({
  device,
  onToggleDeviceScope,
  onRequestRevokeDevice,
}: {
  device: AccountDeviceFixture;
  onToggleDeviceScope: (deviceId: string, scope: RemoteScope, next: boolean) => void;
  onRequestRevokeDevice: (device: AccountDeviceFixture) => void;
}) {
  const locale = useLocale();

  const [scopesOpen, setScopesOpen] = useState(false);
  const granted = new Set(device.scopesOnLocal);
  const grantedCount = DISPLAYED_REMOTE_SCOPES.filter(item => granted.has(item.scope)).length;

  return (
    <div
      className="@container/device border-t border-line-soft py-2.5 first:border-t-0"
      data-local-device-id={device.id}
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <LocalDeviceSummary device={device} grantedCount={grantedCount} />

        <div className="flex shrink-0 items-center gap-2">
          {!device.thisDevice ? (
            <Button
              onClick={() => setScopesOpen(current => !current)}
              size="xs"
              type="button"
              variant="ghost"
            >
              {scopesOpen
                ? m.computers_hide_permissions({}, { locale })
                : m.computers_permissions({}, { locale })}
            </Button>
          ) : null}
          {!device.thisDevice ? (
            <Button
              onClick={() => onRequestRevokeDevice(device)}
              size="xs"
              type="button"
              variant="outline"
            >
              {m.computers_revoke({}, { locale })}
            </Button>
          ) : null}
        </div>
      </div>

      {scopesOpen && !device.thisDevice ? (
        <div className="mt-2.5 grid grid-cols-1 gap-x-5 gap-y-2 border-t border-line-soft pt-2.5 ps-6.5 @xs/device:grid-cols-2 @lg/device:grid-cols-3">
          {DISPLAYED_REMOTE_SCOPES.map(item => {
            const checked = granted.has(item.scope);
            const id = `local-scope-${device.id}-${item.scope}`;
            return (
              <label
                className="flex min-h-6 cursor-pointer items-center gap-2 text-meta text-fg"
                htmlFor={id}
                key={item.scope}
              >
                <Checkbox
                  checked={checked}
                  id={id}
                  onCheckedChange={next =>
                    onToggleDeviceScope(device.id, item.scope, Boolean(next))
                  }
                />
                <span className={cn(!checked && "text-muted-foreground")}>{item.label}</span>
              </label>
            );
          })}
        </div>
      ) : null}
    </div>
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
  defaultDevicesOpen = false,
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

  const localApprovals = pendingApprovals.filter(
    item => item.state === "pending" || item.state === "delivering"
  );
  const runAgentsDisabled = !hasRemoteComputers && local.localRunAgents;

  return (
    <SettingsGroup
      data-testid="computers-this-computer"
      title={
        local.name && local.name !== "This computer"
          ? m.computers_this_computer_name_9({ name: local.name }, { locale })
          : m.computers_this_computer({}, { locale })
      }
    >
      {local.linked && onRequestRename ? <ThisComputerNameRow onRename={onRequestRename} /> : null}

      <SettingRow
        control={
          <Switch
            aria-label={m.computers_run_agents_on_this_computer({}, { locale })}
            checked={local.localRunAgents}
            disabled={runAgentsDisabled}
            onCheckedChange={onRequestToggleRunAgents}
            size="sm"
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
            size="sm"
          />
        }
        description={
          local.remoteEnabled
            ? m.computers_your_other_devices_can_connect_to_this_computer({}, { locale })
            : m.computers_no_other_device_can_connect_to_this_computer({}, { locale })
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

          <SettingRow
            className="pl-8"
            control={
              <Switch
                aria-label={m.computers_require_approval_for_new_devices({}, { locale })}
                checked={local.requireDeviceApproval}
                onCheckedChange={onToggleRequireApproval}
                size="sm"
              />
            }
            description={m.computers_hold_the_first_connection_from_an_unknown_device(
              {},
              { locale }
            )}
            help={m.computers_when_off_any_device_signed_in_to_your({}, { locale })}
            label={m.computers_require_approval_for_new_devices({}, { locale })}
          />

          <div className="border-t border-line-soft px-4 py-2.5 pl-8">
            <Disclosure
              defaultOpen={defaultDevicesOpen}
              label={
                <span className="inline-flex items-center gap-2 text-body font-medium text-fg">
                  <span>
                    {m.computers_devices({}, { locale })}
                    {devices.length})
                  </span>
                  {localApprovals.length > 0 ? (
                    <Pill size="xs" tone="warning">
                      {localApprovals.length}
                      {m.computers_waiting_for_approval({}, { locale })}
                    </Pill>
                  ) : null}
                </span>
              }
              size="md"
              variant="inline"
            >
              <div className="mt-1 flex flex-col">
                {localApprovals.map(approval => (
                  <div
                    className="border-t border-line-soft py-2.5 first:border-t-0"
                    data-approval-id={approval.id}
                    key={approval.id}
                  >
                    <div className="flex flex-wrap items-center justify-between gap-3">
                      <div className="flex min-w-0 items-start gap-2.5">
                        <ComputerPlatformIcon
                          className="mt-0.5"
                          deviceKind={approval.deviceKind}
                          size="sm"
                          tone="muted"
                        />
                        <div className="min-w-0">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <span className="wrap-anywhere text-small-body font-medium text-fg">
                              {approval.deviceName}
                            </span>
                            {approval.state === "delivering" ? (
                              <Spinner aria-hidden="true" className="size-3 shrink-0 text-attn" />
                            ) : (
                              <TriangleAlert
                                aria-hidden="true"
                                className="size-3.5 shrink-0 text-attn"
                              />
                            )}
                            <span className="text-eyebrow font-medium text-attn">
                              {approval.state === "delivering"
                                ? m.computers_delivering_decision({}, { locale })
                                : m.computers_waiting_for_approval_9({}, { locale })}
                            </span>
                            <span aria-hidden="true" className="size-0.5 rounded-full bg-faint" />
                            <span className="text-eyebrow text-faint">{approval.createdLabel}</span>
                          </div>
                          {approval.keyFingerprint ? (
                            <div className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5">
                              <KeyFingerprint layout="inline" value={approval.keyFingerprint} />
                              <span className="text-badge text-faint">
                                {m.computers_approve_only_if_the_device_shows_this_fingerprint(
                                  {},
                                  { locale }
                                )}
                              </span>
                            </div>
                          ) : null}
                        </div>
                      </div>
                      <div className="flex shrink-0 items-center gap-1.5">
                        <Button
                          disabled={approval.state === "delivering"}
                          onClick={() => onDenyPending(approval.id, approval.computerId)}
                          size="xs"
                          type="button"
                          variant="outline"
                        >
                          <X aria-hidden="true" />
                          {m.computers_deny({}, { locale })}
                        </Button>
                        <Button
                          disabled={approval.state === "delivering"}
                          onClick={() => onApprovePending(approval.id, approval.computerId)}
                          size="xs"
                          type="button"
                          variant="default"
                        >
                          <Check aria-hidden="true" />
                          {m.computers_approve_9({}, { locale })}
                        </Button>
                      </div>
                    </div>
                  </div>
                ))}

                {devices.length === 0 && localApprovals.length === 0 ? (
                  <p className="py-2 text-meta text-muted-foreground">
                    {m.computers_no_other_devices_have_connected_to_this_computer({}, { locale })}
                  </p>
                ) : (
                  devices.map(device => (
                    <LocalDeviceRow
                      device={device}
                      key={device.id}
                      onRequestRevokeDevice={onRequestRevokeDevice}
                      onToggleDeviceScope={onToggleDeviceScope}
                    />
                  ))
                )}
              </div>
            </Disclosure>
          </div>
        </>
      ) : null}
    </SettingsGroup>
  );
}
