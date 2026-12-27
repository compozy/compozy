import * as credentials from "@compozy/i18n/messages/mobile_credentials";
import * as m from "@compozy/i18n/messages/mobile_settings";
import { useLocale } from "@compozy/i18n/react";
import Bell from "lucide-react-native/icons/bell";
import CircleQuestionMark from "lucide-react-native/icons/circle-question-mark";
import ClipboardCopy from "lucide-react-native/icons/clipboard-copy";
import FileText from "lucide-react-native/icons/file-text";
import KeyRound from "lucide-react-native/icons/key-round";
import Lock from "lucide-react-native/icons/lock";
import ShieldCheck from "lucide-react-native/icons/shield-check";
import Smartphone from "lucide-react-native/icons/smartphone";
import type { ReactNode } from "react";
import { ScrollView } from "react-native";

import { Section, Text } from "@/components/ui";
import type { AccountSession } from "@/data/types";
import { AccountCard } from "@/features/account/account-card";
import {
  SubscriptionSection,
  type SubscriptionSectionProps,
} from "@/features/billing/subscription-section";
import { LINKS, SUPPORT_EMAIL, openLink, openSupport } from "@/lib/links";
import { numberFormat } from "@/lib/number-format";

import type { AppearanceMode } from "./appearance";
import { AppearanceRow } from "./appearance-row";
import { SettingsRow } from "./settings-row";
import { SettingsSwitch } from "./settings-switch";

export interface SettingsViewProps {
  session: AccountSession;
  appearance: { mode: AppearanceMode; onChange(next: AppearanceMode): void };
  /** The language row. It shows directly after the appearance. */
  language?: ReactNode;
  /** The notification kinds that are on, or "Off". Null until the phone answers. */
  notifications: string | null;
  /** Null until the account answers. */
  deviceCount: number | null;
  appLock: {
    enabled: boolean;
    /** False when the phone has no biometrics and no passcode. */
    available: boolean;
    onChange(next: boolean): void;
  };
  subscription: SubscriptionSectionProps;
  version: string;
  onAccount(): void;
  onDevices(): void;
  onNotifications(): void;
  onPasswordApprovals(): void;
  /** Copies the last error and the version for support. */
  onCopyDiagnostics(): void;
}

/** M12 settings: the account and its plan, this phone, the subscription, and about. */
export function SettingsView({
  session,
  appearance,
  language,
  notifications,
  deviceCount,
  appLock,
  subscription,
  version,
  onAccount,
  onDevices,
  onNotifications,
  onPasswordApprovals,
  onCopyDiagnostics,
}: SettingsViewProps) {
  const locale = useLocale();
  return (
    <ScrollView
      className="flex-1 bg-background"
      contentInsetAdjustmentBehavior="automatic"
      contentContainerClassName="gap-6 px-3.5 pb-8 pt-2"
    >
      <AccountCard session={session} overview={subscription.state} onPress={onAccount} />
      <Section title={m.mobile_settings_this_phone({}, { locale })}>
        <SettingsRow
          icon={Bell}
          label={m.mobile_settings_notifications({}, { locale })}
          value={notifications ?? undefined}
          onPress={onNotifications}
        />
        <AppearanceRow mode={appearance.mode} onChange={appearance.onChange} />
        {language}
        {appLock.available ? (
          <SettingsRow
            icon={Lock}
            label={m.mobile_settings_app_lock({}, { locale })}
            trailing={
              <SettingsSwitch
                label={m.mobile_settings_app_lock({}, { locale })}
                value={appLock.enabled}
                onChange={appLock.onChange}
              />
            }
          />
        ) : (
          <SettingsRow
            icon={Lock}
            label={m.mobile_settings_app_lock({}, { locale })}
            detail={m.mobile_settings_app_lock_setup({}, { locale })}
            value={m.mobile_settings_not_available({}, { locale })}
          />
        )}
        <SettingsRow
          icon={KeyRound}
          label={credentials.mobile_credentials_title({}, { locale })}
          onPress={onPasswordApprovals}
        />
        <SettingsRow
          icon={Smartphone}
          label={m.mobile_settings_devices({}, { locale })}
          value={deviceCount === null ? undefined : numberFormat(locale).format(deviceCount)}
          onPress={onDevices}
          last
        />
      </Section>
      <SubscriptionSection {...subscription} />
      <Section title={m.mobile_settings_about({}, { locale })}>
        <SettingsRow
          icon={CircleQuestionMark}
          label={m.mobile_settings_help({}, { locale })}
          value={SUPPORT_EMAIL}
          onPress={openSupport}
        />
        <SettingsRow
          icon={ClipboardCopy}
          label={m.mobile_settings_copy_diagnostics({}, { locale })}
          onPress={onCopyDiagnostics}
        />
        <SettingsRow
          icon={FileText}
          label={m.mobile_settings_terms({}, { locale })}
          onPress={() => openLink(LINKS.terms)}
        />
        <SettingsRow
          icon={ShieldCheck}
          label={m.mobile_settings_privacy({}, { locale })}
          onPress={() => openLink(LINKS.privacy)}
          last
        />
      </Section>
      <Text variant="caption" tone="muted" className="text-center" selectable>
        CompozyOS {version}
      </Text>
    </ScrollView>
  );
}
