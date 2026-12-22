import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { Button, Disclosure, Pill, Spinner } from "@compozy/ui";
import { Check, TriangleAlert, X } from "@compozy/ui/icons";

import type {
  AccountDeviceFixture,
  PendingApprovalFixture,
  RemoteScope,
} from "../mocks/remote-computers-types";
import { ComputerPlatformIcon } from "./computer-platform-icon";
import { KeyFingerprint } from "./key-fingerprint";
import { LocalDeviceRow } from "./local-device-row";

export interface LocalDevicesDisclosureProps {
  devices: readonly AccountDeviceFixture[];
  pendingApprovals: readonly PendingApprovalFixture[];
  defaultOpen?: boolean;
  onToggleDeviceScope: (deviceId: string, scope: RemoteScope, next: boolean) => void;
  onApprovePending: (approvalId: string, deviceId: string) => void;
  onDenyPending: (approvalId: string, deviceId: string) => void;
  onRequestRevokeDevice: (device: AccountDeviceFixture) => void;
}

/** The devices that connect to this computer, with the ones that wait for approval first. */
export function LocalDevicesDisclosure({
  devices,
  pendingApprovals,
  defaultOpen = false,
  onToggleDeviceScope,
  onApprovePending,
  onDenyPending,
  onRequestRevokeDevice,
}: LocalDevicesDisclosureProps) {
  const locale = useLocale();
  const localApprovals = pendingApprovals.filter(
    item => item.state === "pending" || item.state === "delivering"
  );

  return (
    <div className="border-t border-line-soft px-4 py-2.5 pl-8">
      <Disclosure
        defaultOpen={defaultOpen}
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
                        <TriangleAlert aria-hidden="true" className="size-3.5 shrink-0 text-attn" />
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
  );
}
