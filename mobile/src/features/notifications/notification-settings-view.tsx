import * as m from "@compozy/i18n/messages/mobile_notifications";
import { useLocale } from "@compozy/i18n/react";
import BellOff from "lucide-react-native/icons/bell-off";
import BellRing from "lucide-react-native/icons/bell-ring";
import CircleCheck from "lucide-react-native/icons/circle-check";
import Hand from "lucide-react-native/icons/hand";
import MessageSquareText from "lucide-react-native/icons/message-square-text";
import type { ReactNode } from "react";
import { ScrollView, View } from "react-native";

import {
  Button,
  IconWell,
  Notice,
  Section,
  Surface,
  Text,
  type IconComponent,
} from "@/components/ui";
import type {
  NotificationKind,
  NotificationPermission,
  NotificationPrefs,
} from "@/data/notifications";
import type { ReminderSettingsApi } from "@/data/reminder-settings";
import type { ComputerPlatform } from "@/data/types";
import { PLATFORM_ICON } from "@/features/computers/platform";
import { SettingsRow, SettingsRowSkeleton } from "@/features/settings/settings-row";
import { SettingsSwitch } from "@/features/settings/settings-switch";

import { ComputerReminders } from "./computer-reminders";

export interface NotificationComputer {
  id: string;
  name: string;
  platform: ComputerPlatform;
  connected: boolean;
}

export type NotificationComputersState =
  | { status: "loading" }
  | { status: "error" }
  | { status: "ready"; computers: NotificationComputer[] };

export interface NotificationSettingsViewProps {
  /** Null until the phone answers. */
  permission: NotificationPermission | null;
  prefs: NotificationPrefs;
  reminders: ReminderSettingsApi;
  computers: NotificationComputersState;
  /** The cloud did not take the last change, so the switch is back in its old position. */
  saveFailed?: boolean;
  /** Asks for the permission. Only a phone that did not ask yet shows the action. */
  onAllow(): void;
  onOpenSystemSettings(): void;
  onKindChange(kind: NotificationKind, enabled: boolean): void;
  onComputerChange(computerId: string, enabled: boolean): void;
  onRetryComputers(): void;
}

/** M12 Settings → Notifications (US-021): the kinds, the computers, and the system permission. */
export function NotificationSettingsView(props: NotificationSettingsViewProps) {
  const locale = useLocale();
  const { permission, prefs, saveFailed = false, onKindChange } = props;
  // Without the permission nothing arrives, so the switches show the choice but do not change it.
  const disabled = permission !== "granted";
  return (
    <ScrollView
      className="flex-1 bg-background"
      contentInsetAdjustmentBehavior="automatic"
      keyboardShouldPersistTaps="handled"
      automaticallyAdjustKeyboardInsets
      contentContainerClassName="gap-6 px-3.5 pb-8 pt-4"
    >
      <PermissionNotice {...props} />
      {saveFailed && (
        <Notice tone="destructive" text={m.mobile_notifications_save_failed({}, { locale })} />
      )}
      <Section title={m.mobile_notifications_notify_when({}, { locale })}>
        <SettingsRow
          icon={Hand}
          label={m.mobile_notifications_needs_you({}, { locale })}
          detail={m.mobile_notifications_needs_you_detail({}, { locale })}
          trailing={
            <SettingsSwitch
              label={m.mobile_notifications_needs_you({}, { locale })}
              value={prefs.needsYou}
              disabled={disabled}
              onChange={next => onKindChange("needsYou", next)}
            />
          }
        />
        <SettingsRow
          icon={CircleCheck}
          label={m.mobile_notifications_finished({}, { locale })}
          detail={m.mobile_notifications_finished_detail({}, { locale })}
          trailing={
            <SettingsSwitch
              label={m.mobile_notifications_finished({}, { locale })}
              value={prefs.finished}
              disabled={disabled}
              onChange={next => onKindChange("finished", next)}
            />
          }
        />
        <SettingsRow
          icon={MessageSquareText}
          label={m.mobile_notifications_notices({}, { locale })}
          detail={m.mobile_notifications_notices_detail({}, { locale })}
          trailing={
            <SettingsSwitch
              label={m.mobile_notifications_notices({}, { locale })}
              value={prefs.notices}
              disabled={disabled}
              onChange={next => onKindChange("notices", next)}
            />
          }
          last
        />
      </Section>
      <ComputersSection {...props} disabled={disabled} />
    </ScrollView>
  );
}

function PermissionNotice({
  permission,
  onAllow,
  onOpenSystemSettings,
}: NotificationSettingsViewProps) {
  const locale = useLocale();
  if (permission === "denied") {
    return (
      <PermissionCard
        icon={BellOff}
        title={m.mobile_notifications_blocked_title({}, { locale })}
        text={m.mobile_notifications_blocked_text({}, { locale })}
      >
        <Button
          label={m.mobile_notifications_open_settings({}, { locale })}
          onPress={onOpenSystemSettings}
        />
      </PermissionCard>
    );
  }
  if (permission === "undetermined") {
    return (
      <PermissionCard
        icon={BellRing}
        title={m.mobile_notifications_not_asked_title({}, { locale })}
        text={m.mobile_notifications_not_asked_text({}, { locale })}
      >
        <Button label={m.mobile_notifications_turn_on({}, { locale })} onPress={onAllow} />
      </PermissionCard>
    );
  }
  return null;
}

function PermissionCard({
  icon,
  title,
  text,
  children,
}: {
  icon: IconComponent;
  title: string;
  text: string;
  children: ReactNode;
}) {
  return (
    <Surface className="gap-4">
      <View className="flex-row items-center gap-3">
        <IconWell icon={icon} tone="neutral" size={42} />
        <View className="flex-1 gap-0.5">
          <Text variant="item" tone="strong">
            {title}
          </Text>
          <Text variant="meta" tone="muted">
            {text}
          </Text>
        </View>
      </View>
      {children}
    </Surface>
  );
}

function ComputersSection({
  computers,
  prefs,
  disabled,
  onComputerChange,
  onRetryComputers,
  reminders,
}: NotificationSettingsViewProps & { disabled: boolean }) {
  const locale = useLocale();
  if (computers.status === "loading") {
    return (
      <Section title={m.mobile_notifications_computers({}, { locale })}>
        <View
          accessible
          accessibilityLabel={m.mobile_notifications_loading_computers({}, { locale })}
          accessibilityState={{ busy: true }}
        >
          <SettingsRowSkeleton />
          <SettingsRowSkeleton last />
        </View>
      </Section>
    );
  }
  if (computers.status === "error") {
    return (
      <Section title={m.mobile_notifications_computers({}, { locale })}>
        <View className="gap-3 p-4">
          <Text variant="callout" tone="muted">
            {m.mobile_notifications_computers_failed({}, { locale })}
          </Text>
          <Button
            label={m.mobile_notifications_try_again({}, { locale })}
            variant="secondary"
            size="sm"
            className="self-start"
            onPress={onRetryComputers}
          />
        </View>
      </Section>
    );
  }
  // The setup guide on the Computers tab owns the empty account.
  if (computers.computers.length === 0) return null;
  const muted = new Set(prefs.mutedComputers);
  return (
    <Section title={m.mobile_notifications_computers({}, { locale })}>
      {computers.computers.map((computer, index) => (
        <View key={computer.id} className={index ? "border-t border-line-soft" : undefined}>
          <SettingsRow
            icon={PLATFORM_ICON[computer.platform]}
            label={computer.name}
            last
            trailing={
              <SettingsSwitch
                label={m.mobile_notifications_from_computer(
                  { computer: computer.name },
                  { locale }
                )}
                value={!muted.has(computer.id)}
                disabled={disabled}
                onChange={next => onComputerChange(computer.id, next)}
              />
            }
          />
          <ComputerReminders api={reminders} computer={computer} />
        </View>
      ))}
    </Section>
  );
}
