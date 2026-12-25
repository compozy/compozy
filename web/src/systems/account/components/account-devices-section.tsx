import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/account";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { AlertCircle, ShieldAlert, ShieldCheck } from "@compozy/ui/icons";

import {
  Button,
  Checkbox,
  ConfirmDialog,
  ListingRow,
  ListingRowSkeleton,
  Pill,
  SkeletonRegion,
  Switch,
} from "@compozy/ui";

import { ComputerPlatformIcon } from "@/systems/computers/components/computer-platform-icon";
import { KeyFingerprint } from "@/systems/computers/components/key-fingerprint";
import type { AccountDeviceFixture } from "@/systems/computers/mocks/remote-computers-fixtures";
import { SettingsGroup } from "@/systems/settings/components/settings-group";

import type { AccountDevicesState } from "../lib/account-view";

export interface AccountDevicesSectionProps {
  devices: readonly AccountDeviceFixture[];
  /** Whether `devices` was read. Only a list that was read has a count. Defaults to "ready". */
  state?: AccountDevicesState;
  /** Reads the list again after a failure that no banner on the page reports. */
  onRetry?: () => void;
  currentDeviceIsAdmin: boolean;
  onToggleAdmin: (device: AccountDeviceFixture, nextAdmin: boolean) => void;
  onRequestRevoke: (device: AccountDeviceFixture) => void;
  onRequestRename: (device: AccountDeviceFixture) => void;
}

function accountDeviceKindLabel(device: AccountDeviceFixture, locale: Locale): string {
  switch (device.kind) {
    case "desktop":
      return m.account_desktop({}, { locale });
    case "browser":
      return m.account_browser({}, { locale });
    case "mobile":
      return device.model
        ? m.account_phone_model({ model: device.model }, { locale })
        : m.account_phone({}, { locale });
    case "cli":
      return "CLI";
  }
}

/** The panel while the list has no rows to show: the shape of a row, or the reason. */
function AccountDevicesPlaceholder({
  state,
  onRetry,
}: {
  state: Exclude<AccountDevicesState, "ready">;
  onRetry?: () => void;
}) {
  const locale = useLocale();

  if (state === "loading") {
    return (
      <SkeletonRegion label={m.account_loading_devices({}, { locale })}>
        <ListingRowSkeleton actions={1} className="min-h-14 py-3" count={1} trail="pill" />
      </SkeletonRegion>
    );
  }
  if (state === "cloud-unreachable") {
    return (
      <p className="px-4 py-3 text-form-label wrap-anywhere text-muted-foreground">
        {m.account_devices_wait_for_compozy_cloud({}, { locale })}
      </p>
    );
  }
  return (
    <div
      className="flex min-h-11 flex-wrap items-center gap-2 px-4 py-2 text-form-hint text-destructive"
      role="alert"
    >
      <AlertCircle aria-hidden="true" className="size-3.5 shrink-0" />
      <span className="min-w-0 flex-1 wrap-anywhere">
        {m.account_couldnt_load_your_devices({}, { locale })}
      </span>
      {onRetry ? (
        <Button onClick={onRetry} size="sm" type="button" variant="ghost">
          {m.account_try_again({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

/**
 * Account-wide devices list (`_uiux.md` U3, US-020):
 * - Pins `This device` first with its status pill (no switch, no self-revoke)
 * - Other devices show a single labeled `Trusted for admin` switch + `Revoke`
 * - Every row offers `Rename`; a non-admin device may rename only itself
 * - A list that was not read shows a placeholder and no count
 */
export function AccountDevicesSection({
  devices,
  state = "ready",
  currentDeviceIsAdmin,
  onRetry,
  onToggleAdmin,
  onRequestRevoke,
  onRequestRename,
}: AccountDevicesSectionProps) {
  const locale = useLocale();

  const ordered = [...devices].sort((a, b) => {
    if (a.thisDevice !== b.thisDevice) return a.thisDevice ? -1 : 1;
    return 0;
  });

  const adminCount = devices.filter(device => device.admin).length;

  if (state === "ready" && devices.length === 0) return null;

  return (
    <SettingsGroup
      data-testid="account-devices"
      description={
        currentDeviceIsAdmin
          ? m.account_revoking_a_device_closes_its_live_sessions_on({}, { locale })
          : m.account_only_a_device_trusted_for_admin_can_change({}, { locale })
      }
      help={m.account_devices_trusted_for_admin_can_approve_new_devices({}, { locale })}
      title={
        state === "ready"
          ? m.account_devices_length({ length: devices.length }, { locale })
          : m.account_devices({}, { locale })
      }
    >
      {state === "ready" ? null : <AccountDevicesPlaceholder onRetry={onRetry} state={state} />}
      {ordered.map(device => {
        const isLastAdmin = device.admin && adminCount <= 1;
        const canEditAdmin = currentDeviceIsAdmin && !isLastAdmin;
        const canRevoke = currentDeviceIsAdmin && !device.thisDevice;
        const canRename = currentDeviceIsAdmin || device.thisDevice;
        const renameButton = (
          <Button
            disabled={!canRename}
            onClick={() => onRequestRename(device)}
            size="sm"
            title={
              canRename
                ? m.account_rename_name({ name: device.name }, { locale })
                : m.account_only_a_device_trusted_for_admin_can_do({}, { locale })
            }
            type="button"
            variant="outline"
          >
            {m.account_rename({}, { locale })}
          </Button>
        );

        return (
          <ListingRow
            className="min-h-14 py-3"
            data-device-id={device.id}
            data-this-device={device.thisDevice ? "true" : undefined}
            interactive={false}
            key={device.id}
          >
            <ListingRow.Icon>
              <ComputerPlatformIcon
                deviceKind={device.kind}
                size="sm"
                tone={device.thisDevice ? "default" : "muted"}
              />
            </ListingRow.Icon>

            <ListingRow.Main className="@max-2xl/listing-row:col-span-2">
              <ListingRow.Name className="flex-wrap gap-y-1">
                <ListingRow.Title className="wrap-anywhere whitespace-normal">
                  {device.name}
                </ListingRow.Title>
                {device.thisDevice ? (
                  <Pill size="xs" tone="neutral">
                    {m.account_this_device({}, { locale })}
                  </Pill>
                ) : null}
                {device.thisDevice && device.admin ? (
                  <Pill size="xs" tone="info">
                    <ShieldCheck aria-hidden="true" className="size-3" />
                    {m.account_trusted_for_admin({}, { locale })}
                  </Pill>
                ) : null}
              </ListingRow.Name>

              <ListingRow.Meta className="mt-1">
                <span>{accountDeviceKindLabel(device, locale)}</span>
                <ListingRow.MetaDot />
                <span>
                  {m.account_last_seen({}, { locale })}
                  {device.lastSeenLabel}
                </span>
                {device.keyFingerprint ? (
                  <>
                    <ListingRow.MetaDot />
                    <KeyFingerprint
                      copyable={false}
                      layout="inline"
                      value={device.keyFingerprint}
                    />
                  </>
                ) : null}
              </ListingRow.Meta>
            </ListingRow.Main>

            <ListingRow.Trail className="min-w-0 justify-end @max-2xl/listing-row:col-span-full">
              {device.thisDevice ? (
                <div className="flex min-w-0 flex-wrap items-center justify-end gap-3">
                  {renameButton}
                </div>
              ) : (
                <div className="flex min-w-0 flex-wrap items-center justify-end gap-3">
                  <div className="flex items-center gap-2">
                    <label
                      className="text-meta text-muted-foreground select-none"
                      htmlFor={`device-admin-${device.id}`}
                    >
                      {m.account_trusted_for_admin({}, { locale })}
                    </label>
                    <Switch
                      aria-label={m.account_trusted_for_admin_for_name(
                        { name: device.name },
                        { locale }
                      )}
                      checked={device.admin}
                      disabled={!canEditAdmin}
                      id={`device-admin-${device.id}`}
                      onCheckedChange={next => onToggleAdmin(device, next)}
                      size="sm"
                    />
                  </div>
                  {renameButton}
                  <Button
                    disabled={!canRevoke}
                    onClick={() => onRequestRevoke(device)}
                    size="sm"
                    title={
                      canRevoke
                        ? m.account_revoke_name({ name: device.name }, { locale })
                        : m.account_only_a_device_trusted_for_admin_can_do({}, { locale })
                    }
                    type="button"
                    variant="outline"
                  >
                    {m.account_revoke({}, { locale })}
                  </Button>
                </div>
              )}
            </ListingRow.Trail>
          </ListingRow>
        );
      })}
    </SettingsGroup>
  );
}

export interface AccountRevokeDeviceDialogProps {
  device: AccountDeviceFixture | null;
  localRemoteEnabled?: boolean;
  requireDeviceApproval: boolean;
  isPending?: boolean;
  /** Shown when the device was revoked but enabling local approval failed (`_uiux.md` U1 Q3). */
  approvalFailure?: string | null;
  onRetryEnableApproval?: () => void;
  onClose: () => void;
  onConfirm: (device: AccountDeviceFixture, enableApproval: boolean) => void;
}

/**
 * Device revocation confirm shared by Account and Computers (`_uiux.md` U1/U3, Q3):
 * includes the local approval safeguard checkbox only when this computer has
 * remote access enabled and device approval turned off.
 */
export function AccountRevokeDeviceDialog({
  device,
  localRemoteEnabled = true,
  requireDeviceApproval,
  isPending = false,
  approvalFailure = null,
  onRetryEnableApproval,
  onClose,
  onConfirm,
}: AccountRevokeDeviceDialogProps) {
  const locale = useLocale();

  const showApprovalCheckbox = localRemoteEnabled && !requireDeviceApproval;
  const [enableApproval, setEnableApproval] = useState(showApprovalCheckbox);

  if (!device) return null;

  if (approvalFailure) {
    return (
      <ConfirmDialog
        cancelLabel={m.account_close({}, { locale })}
        confirmLabel={m.account_try_again({}, { locale })}
        description={m.account_device_removed_couldnt_turn_on_approval_approval_failure(
          { approval_failure: approvalFailure },
          { locale }
        )}
        icon={ShieldAlert}
        isPending={isPending}
        onConfirm={() => onRetryEnableApproval?.()}
        onOpenChange={open => {
          if (!open) onClose();
        }}
        open
        title={m.account_revoked_name({ name: device.name }, { locale })}
        tone="warning"
      />
    );
  }

  return (
    <ConfirmDialog
      body={
        showApprovalCheckbox ? (
          <label
            className="flex cursor-pointer items-start gap-2.5"
            htmlFor="account-revoke-require-approval"
          >
            <Checkbox
              checked={enableApproval}
              className="mt-0.5"
              id="account-revoke-require-approval"
              onCheckedChange={next => setEnableApproval(Boolean(next))}
            />
            <span className="flex flex-col gap-0.5">
              <span className="text-small-body font-medium text-fg">
                {m.account_also_require_approval_for_new_devices_on_this({}, { locale })}
              </span>
              <span className="text-meta text-muted-foreground">
                {m.account_without_approval_this_device_could_sign_back_in({}, { locale })}
              </span>
              <span className="text-meta text-subtle">
                {m.account_other_computers_keep_their_own_setting({}, { locale })}
              </span>
            </span>
          </label>
        ) : undefined
      }
      cancelLabel={m.account_cancel({}, { locale })}
      confirmLabel={m.account_revoke_device({}, { locale })}
      description={m.account_name_loses_access_across_your_account_every_connected(
        { name: device.name },
        { locale }
      )}
      footNote={
        device.keyFingerprint ? (
          <KeyFingerprint copyable={false} layout="inline" value={device.keyFingerprint} />
        ) : undefined
      }
      icon={ShieldAlert}
      isPending={isPending}
      onConfirm={() => onConfirm(device, showApprovalCheckbox && enableApproval)}
      onOpenChange={open => {
        if (!open) onClose();
      }}
      open
      title={m.account_revoke_name_9({ name: device.name }, { locale })}
      tone="destructive"
    />
  );
}
