import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_settings";
import { useLocale } from "@compozy/i18n/react";
import CloudOff from "lucide-react-native/icons/cloud-off";
import Globe from "lucide-react-native/icons/globe";
import Laptop from "lucide-react-native/icons/laptop";
import Smartphone from "lucide-react-native/icons/smartphone";
import SquareTerminal from "lucide-react-native/icons/square-terminal";
import { RefreshControl, ScrollView } from "react-native";

import {
  Button,
  EmptyState,
  IconWell,
  Row,
  Section,
  Surface,
  type IconComponent,
} from "@/components/ui";
import type { AccountDevice, AccountDeviceKind } from "@/data/account";
import { formatRelativeTime } from "@/lib/time";
import { useThemeColor } from "@/theme/use-theme-color";

import { SettingsRowSkeleton } from "./settings-row";

type Label = (inputs: Record<string, never>, options: { locale: Locale }) => string;

const KIND: Record<AccountDeviceKind, { label: Label; icon: IconComponent }> = {
  mobile: { label: m.mobile_settings_device_phone, icon: Smartphone },
  desktop: { label: m.mobile_settings_device_desktop, icon: Laptop },
  cli: { label: m.mobile_settings_device_cli, icon: SquareTerminal },
  browser: { label: m.mobile_settings_device_browser, icon: Globe },
};

export type DeviceListState =
  | { status: "loading" }
  | { status: "ready"; devices: AccountDevice[] }
  | { status: "error" };

export interface DeviceListProps {
  state: DeviceListState;
  /** Reference time for "last seen" text. Stories pin it. */
  now?: Date;
  refreshing?: boolean;
  revokingId?: string | null;
  onRefresh(): void;
  onRevoke(device: AccountDevice): void;
}

/** M12 Devices: the devices of the account. A phone can revoke other phones only (Decision D6). */
export function DeviceList({
  state,
  now,
  refreshing = false,
  revokingId = null,
  onRefresh,
  onRevoke,
}: DeviceListProps) {
  const locale = useLocale();
  const spinner = useThemeColor("muted-foreground");
  return (
    <ScrollView
      className="flex-1 bg-background"
      contentInsetAdjustmentBehavior="automatic"
      contentContainerClassName="grow gap-6 px-3.5 pb-8 pt-4"
      refreshControl={
        <RefreshControl
          refreshing={refreshing}
          onRefresh={onRefresh}
          tintColor={spinner}
          colors={[spinner]}
        />
      }
    >
      {state.status === "loading" && (
        <Surface
          padded={false}
          accessible
          accessibilityLabel={m.mobile_settings_devices_loading({}, { locale })}
          accessibilityState={{ busy: true }}
        >
          <SettingsRowSkeleton />
          <SettingsRowSkeleton />
          <SettingsRowSkeleton last />
        </Surface>
      )}
      {state.status === "error" && (
        <EmptyState
          icon={CloudOff}
          title={m.mobile_settings_devices_load_failed({}, { locale })}
          description={m.mobile_settings_offline({}, { locale })}
          className="flex-1"
          actions={
            <Button
              label={m.mobile_settings_try_again({}, { locale })}
              variant="secondary"
              loading={refreshing}
              onPress={onRefresh}
            />
          }
        />
      )}
      {state.status === "ready" && (
        <DeviceGroups
          devices={state.devices}
          now={now}
          revokingId={revokingId}
          onRevoke={onRevoke}
        />
      )}
    </ScrollView>
  );
}

function DeviceGroups({
  devices,
  now,
  revokingId,
  onRevoke,
}: {
  devices: AccountDevice[];
  now?: Date;
  revokingId: string | null;
  onRevoke(device: AccountDevice): void;
}) {
  const locale = useLocale();
  const groups: { id: string; title: string; footer?: string; devices: AccountDevice[] }[] = [
    {
      id: "this_phone",
      title: m.mobile_settings_this_phone({}, { locale }),
      devices: devices.filter(device => device.thisDevice),
    },
    {
      id: "other_phones",
      title: m.mobile_settings_other_phones({}, { locale }),
      devices: devices.filter(isOtherPhone),
    },
    {
      id: "others",
      title: m.mobile_settings_computers_and_browsers({}, { locale }),
      footer: m.mobile_settings_computers_and_browsers_note({}, { locale }),
      devices: devices.filter(device => device.kind !== "mobile"),
    },
  ];
  return groups
    .filter(group => group.devices.length > 0)
    .map(group => (
      <Section key={group.id} title={group.title} footer={group.footer}>
        {group.devices.map((device, index) => (
          <DeviceRow
            key={device.id}
            device={device}
            now={now}
            revoking={revokingId === device.id}
            divider={index < group.devices.length - 1}
            onRevoke={isOtherPhone(device) ? () => onRevoke(device) : undefined}
          />
        ))}
      </Section>
    ));
}

function isOtherPhone(device: AccountDevice): boolean {
  return device.kind === "mobile" && !device.thisDevice;
}

/** The model or the kind of a device, and when the account last saw it. */
function deviceSummary(
  { kind, model, name, thisDevice, lastSeenAt }: AccountDevice,
  now: Date | undefined,
  locale: Locale
): string {
  const type = model && model !== name ? model : KIND[kind].label({}, { locale });
  if (thisDevice) return type;
  const ago = formatRelativeTime(new Date(lastSeenAt), now ?? new Date(), locale);
  return `${type} · ${m.mobile_settings_last_seen({ ago }, { locale })}`;
}

function DeviceRow({
  device,
  now,
  revoking,
  divider,
  onRevoke,
}: {
  device: AccountDevice;
  now?: Date;
  revoking: boolean;
  divider: boolean;
  onRevoke?(): void;
}) {
  const locale = useLocale();
  return (
    <Row
      title={device.name}
      subtitle={deviceSummary(device, now, locale)}
      divider={divider}
      leading={<IconWell icon={KIND[device.kind].icon} tone="neutral" size={36} />}
      trailing={
        onRevoke && (
          <Button
            label={m.mobile_settings_revoke({}, { locale })}
            size="sm"
            variant="destructive"
            accessibilityLabel={m.mobile_settings_revoke_device({ name: device.name }, { locale })}
            loading={revoking}
            onPress={onRevoke}
          />
        )
      }
    />
  );
}
