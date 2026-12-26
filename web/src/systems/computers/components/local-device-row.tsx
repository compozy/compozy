import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { Button, Checkbox, cn, Pill } from "@compozy/ui";
import { ShieldCheck } from "@compozy/ui/icons";
import { useState } from "react";

import {
  displayedRemoteScopes,
  type AccountDeviceFixture,
  type RemoteScope,
} from "../lib/remote-computers-types";
import { ComputerPlatformIcon } from "./computer-platform-icon";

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
  scopeCount,
}: {
  device: AccountDeviceFixture;
  grantedCount: number;
  scopeCount: number;
}) {
  const locale = useLocale();

  const permissionsSummary =
    grantedCount === scopeCount
      ? device.kind === "mobile"
        ? m.computers_scope_sessions_label({}, { locale })
        : m.computers_all_permissions({}, { locale })
      : m.computers_granted_count_of_length_permissions(
          { granted_count: grantedCount, length: scopeCount },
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
          {device.kind === "mobile" ? (
            <>
              <span>
                {device.model
                  ? m.computers_phone_model({ model: device.model }, { locale })
                  : m.computers_phone({}, { locale })}
              </span>
              <span aria-hidden="true" className="size-0.5 rounded-full bg-faint" />
            </>
          ) : null}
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

export function LocalDeviceRow({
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
  const scopeOptions = displayedRemoteScopes(locale);
  const granted = new Set(device.scopesOnLocal);
  const displayed =
    device.kind === "mobile"
      ? scopeOptions.filter(item => item.scope === "sessions:operate")
      : scopeOptions;
  const grantedCount = displayed.filter(item => granted.has(item.scope)).length;

  return (
    <div
      className="@container/device border-t border-line-soft py-2.5 first:border-t-0"
      data-local-device-id={device.id}
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <LocalDeviceSummary
          device={device}
          grantedCount={grantedCount}
          scopeCount={displayed.length}
        />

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
          {displayed.map(item => {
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
