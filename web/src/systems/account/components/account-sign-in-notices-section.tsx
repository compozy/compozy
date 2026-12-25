import * as m from "@compozy/i18n/messages/account";
import { useLocale } from "@compozy/i18n/react";
import { Button, ListingRow, Pill } from "@compozy/ui";

import { ComputerPlatformIcon } from "@/systems/computers/components/computer-platform-icon";
import { SettingsGroup } from "@/systems/settings/components/settings-group";

import type { AccountSignInNoticeView } from "../lib/account-view";

export interface AccountSignInNoticesSectionProps {
  notices: readonly AccountSignInNoticeView[];
  currentDeviceIsAdmin: boolean;
  isDismissing?: boolean;
  onRevokeNotice: (notice: AccountSignInNoticeView) => void;
  onDismiss: () => void;
}

/**
 * Settings → Account → New sign-in notices (`_uiux.md` U3, Rule 32, US-034 AC-3):
 * lists new devices signed in within the last 7 days with per-device Revoke and a
 * single Dismiss action scoped to this installation.
 */
export function AccountSignInNoticesSection({
  notices,
  currentDeviceIsAdmin,
  isDismissing = false,
  onRevokeNotice,
  onDismiss,
}: AccountSignInNoticesSectionProps) {
  const locale = useLocale();

  if (notices.length === 0) return null;

  return (
    <SettingsGroup
      action={
        <Button
          disabled={isDismissing}
          onClick={onDismiss}
          size="sm"
          type="button"
          variant="outline"
        >
          {m.account_dismiss({}, { locale })}
        </Button>
      }
      data-testid="account-sign-in-notices"
      description={m.account_new_devices_signed_in_to_your_account_in({}, { locale })}
      title={
        <span className="inline-flex items-center gap-2">
          <span>{m.account_new_sign_ins({}, { locale })}</span>
          <Pill size="xs" tone="warning">
            {notices.length}
          </Pill>
        </span>
      }
    >
      {notices.map(notice => (
        <ListingRow
          className="min-h-14 py-3"
          data-notice-device-id={notice.deviceId}
          interactive={false}
          key={`${notice.deviceId}-${notice.at}`}
        >
          <ListingRow.Icon>
            <ComputerPlatformIcon deviceKind={notice.kind} size="sm" tone="muted" />
          </ListingRow.Icon>

          <ListingRow.Main className="@max-md/listing-row:col-span-2">
            <ListingRow.Name>
              <ListingRow.Title className="wrap-anywhere whitespace-normal">
                {m.account_new_sign_in_on({}, { locale })}
                {notice.name}
              </ListingRow.Title>
            </ListingRow.Name>
            <ListingRow.Meta className="mt-1">
              {notice.location ? (
                <>
                  <span>{notice.location}</span>
                  <ListingRow.MetaDot />
                </>
              ) : null}
              <span>{notice.whenLabel}</span>
            </ListingRow.Meta>
          </ListingRow.Main>

          <ListingRow.Trail className="min-w-0 justify-end @max-md/listing-row:col-span-full">
            <Button
              disabled={!currentDeviceIsAdmin}
              onClick={() => onRevokeNotice(notice)}
              size="sm"
              title={
                currentDeviceIsAdmin
                  ? m.account_revoke_name({ name: notice.name }, { locale })
                  : m.account_only_a_device_trusted_for_admin_can_do({}, { locale })
              }
              type="button"
              variant="outline"
            >
              {m.account_revoke_this_device({}, { locale })}
            </Button>
          </ListingRow.Trail>
        </ListingRow>
      ))}
    </SettingsGroup>
  );
}
