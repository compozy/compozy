import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { Button, ConfirmDialog, ListingRow, Pill, Time } from "@compozy/ui";
import { AppWindow, Globe, KeyRound, Smartphone } from "@compozy/ui/icons";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import { KeyFingerprint } from "@/systems/computers/components/key-fingerprint";

import type { ApprovalDevice } from "../hooks/use-approval-device";
import { useDeviceRemoval } from "../hooks/use-credential-removals";
import { oldAddress, pageKeys } from "../lib/credential-device";
import { failureText } from "../lib/credential-failure";
import { APPROVERS_REREAD_MS, credentialApproversOptions } from "../lib/query-options";
import { visibleText } from "../lib/visible-text";
import type { CredentialApprover } from "../types";

const KIND_ICON = { mobile: Smartphone, desktop: AppWindow, browser: Globe } as const;
const KIND_TEXT = {
  mobile: m.credentials_device_phone,
  desktop: m.credentials_device_desktop,
  browser: m.credentials_device_browser,
} as const;

const isKnownKind = (kind: string): kind is keyof typeof KIND_ICON => kind in KIND_ICON;

/** Which keys this page made, by their relation to it. */
function ownKeys({ context, page }: ApprovalDevice): ReadonlySet<string> {
  if (!context) return new Set();
  const keys = [...pageKeys(context, page, "active"), ...pageKeys(context, page, "pending")];
  return new Set(keys.map(key => key.key_id));
}

/** All approval devices. A device that this page can confirm shows as a card, not here. */
export function ApprovalDeviceList({
  computerId,
  device,
  waiting,
}: {
  computerId: ComputerId;
  device: ApprovalDevice;
  waiting: readonly string[];
}) {
  const locale = useLocale();
  const { data, error } = useQuery(
    credentialApproversOptions(computerId, { enabled: true, rereadMs: APPROVERS_REREAD_MS })
  );
  const removal = useDeviceRemoval(computerId);
  const [target, setTarget] = useState<CredentialApprover | null>(null);
  const own = ownKeys(device);
  const onCards = new Set(waiting);
  const rows = (data ?? []).filter(approver => !onCards.has(approver.key_id));
  const active = rows.filter(approver => approver.state === "active");
  const problem = removal.error
    ? failureText(removal.error, m.credentials_remove_failed({}, { locale }))
    : null;
  if (!data)
    return error && !device.error ? (
      <p className="text-form-input text-fg-2" role="alert">
        {m.credentials_devices_read_failed({}, { locale })}
      </p>
    ) : null;
  return (
    <>
      {rows.length > 0 ? (
        <div className="overflow-hidden rounded-lg border border-line">
          {rows.map(approver => (
            <ApprovalDeviceRow
              address={
                device.context ? oldAddress(device.context, device.page, approver.key_id) : null
              }
              approver={approver}
              busy={removal.isPending}
              key={approver.key_id}
              onRemove={() =>
                // A device that nobody confirmed approved nothing yet.
                approver.state === "active" ? setTarget(approver) : removal.mutate(approver.key_id)
              }
              own={own.has(approver.key_id)}
            />
          ))}
        </div>
      ) : null}
      {problem && !target ? (
        <p className="text-form-input text-destructive" role="alert">
          {problem}
        </p>
      ) : null}
      {active.length === 1 && device.offer?.kind !== "start-again" ? (
        <p className="text-form-label leading-normal text-pretty text-muted-foreground">
          {m.credentials_second_device({}, { locale })}
        </p>
      ) : null}
      <ConfirmDialog
        cancelLabel={m.credentials_cancel({}, { locale })}
        confirmLabel={m.credentials_remove({}, { locale })}
        description={m.credentials_remove_description({}, { locale })}
        error={problem ?? undefined}
        isPending={removal.isPending}
        note={active.length === 1 ? m.credentials_remove_last_note({}, { locale }) : undefined}
        noteTone="warning"
        onConfirm={() => {
          if (target) removal.mutate(target.key_id, { onSuccess: () => setTarget(null) });
        }}
        onOpenChange={open => {
          if (open || removal.isPending) return;
          removal.reset();
          setTarget(null);
        }}
        open={target !== null}
        title={m.credentials_remove_title({ device: visibleText(target?.name ?? "") }, { locale })}
      />
    </>
  );
}

function kindText(kind: string, locale: Locale): string {
  return isKnownKind(kind) ? KIND_TEXT[kind]({}, { locale }) : visibleText(kind);
}

function ApprovalDeviceRow({
  approver,
  own,
  address,
  busy,
  onRemove,
}: {
  approver: CredentialApprover;
  own: boolean;
  address: string | null;
  busy: boolean;
  onRemove: () => void;
}) {
  const locale = useLocale();
  const name = visibleText(approver.name);
  const Icon = isKnownKind(approver.kind) ? KIND_ICON[approver.kind] : KeyRound;
  const pending = approver.state === "pending";
  return (
    <ListingRow data-testid={`credential-device-${approver.key_id}`} interactive={false}>
      <ListingRow.Icon>
        <Icon className="size-4" />
      </ListingRow.Icon>
      <ListingRow.Main>
        <ListingRow.Name>
          <ListingRow.Title>{name}</ListingRow.Title>
          {own ? <Pill size="xs">{m.credentials_this_device({}, { locale })}</Pill> : null}
        </ListingRow.Name>
        <ListingRow.Meta>
          <span>{kindText(approver.kind, locale)}</span>
          <ListingRow.MetaDot />
          {pending ? (
            <>
              <span>{m.credentials_device_pending({}, { locale })}</span>
              {approver.code ? <KeyFingerprint copyable={false} value={approver.code} /> : null}
            </>
          ) : (
            <>
              <span>{m.credentials_device_active({}, { locale })}</span>
              <ListingRow.MetaDot />
              <LastUse at={approver.last_used_at} />
            </>
          )}
          {address ? (
            <>
              <ListingRow.MetaDot />
              <span>{m.credentials_device_old_address({ address }, { locale })}</span>
            </>
          ) : null}
        </ListingRow.Meta>
      </ListingRow.Main>
      <ListingRow.Trail>
        <Button
          aria-label={
            pending && !own ? undefined : m.credentials_remove_device({ device: name }, { locale })
          }
          disabled={busy}
          onClick={onRemove}
          size="sm"
          type="button"
          variant="ghost"
        >
          {pending && !own
            ? m.credentials_not_my_device({}, { locale })
            : m.credentials_remove({}, { locale })}
        </Button>
      </ListingRow.Trail>
    </ListingRow>
  );
}

function LastUse({ at }: { at: string | null }) {
  const locale = useLocale();
  if (!at) return <span>{m.credentials_never_used({}, { locale })}</span>;
  return (
    <span>
      {m.credentials_last_used({}, { locale })} <Time iso={at} />
    </span>
  );
}
