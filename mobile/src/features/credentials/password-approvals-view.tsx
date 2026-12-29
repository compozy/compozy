import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_credentials";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";
import { RefreshControl, ScrollView, View } from "react-native";

import { Button, Notice, Row, Section, Surface, Text } from "@/components/ui";
import { SettingsRow, SettingsRowSkeleton } from "@/features/settings/settings-row";
import { SettingsSwitch } from "@/features/settings/settings-switch";
import { useNow } from "@/lib/use-now";
import { useThemeColor } from "@/theme/use-theme-color";

import { ApprovalCode } from "./confirm-device-card";
import { SENSOR, setupProblemText, timeLeft, usesText } from "./credential-copy";
import type { AccessEntry, ActiveAccess } from "./use-active-access";
import type { ApprovalComputer } from "./use-password-approvals";
import { visibleText } from "./visible-text";

export interface PasswordApprovalsViewProps {
  computers: readonly ApprovalComputer[];
  access: ActiveAccess;
  /** The devices that wait for a confirmation on this phone. */
  devices?: ReactNode;
  now?: Date;
  refreshing?: boolean;
  onRefresh?(): void;
  onSetUp(computer: ApprovalComputer): void;
  onTurnOff(computer: ApprovalComputer): void;
  onRevoke(entry: AccessEntry): void;
}

/** P3: this phone as an approval device, and the access that is open now. */
export function PasswordApprovalsView({
  computers,
  access,
  devices,
  now,
  refreshing = false,
  onRefresh,
  onSetUp,
  onTurnOff,
  onRevoke,
}: PasswordApprovalsViewProps) {
  const locale = useLocale();
  const clock = useNow();
  const spinner = useThemeColor("muted-foreground");
  const current = now ?? clock;
  const supported = computers.filter(computer => computer.supported);
  return (
    <ScrollView
      className="flex-1 bg-background"
      contentInsetAdjustmentBehavior="automatic"
      contentContainerClassName="gap-6 px-3.5 pb-8 pt-4"
      refreshControl={
        onRefresh && (
          <RefreshControl
            refreshing={refreshing}
            onRefresh={onRefresh}
            tintColor={spinner}
            colors={[spinner]}
          />
        )
      }
    >
      {devices}
      {/* react-doctor-disable-next-line react-doctor/rn-no-scrollview-mapped-list -- The list has one entry for each computer of the account, and SetupCode shows nothing without a setup that waits. */}
      {supported.map(computer => (
        <SetupCode key={computer.id} computer={computer} now={current} />
      ))}
      {computers.length === 0 ? (
        <Notice live={false} text={m.mobile_credentials_no_computer({}, { locale })} />
      ) : (
        <Section
          title={m.mobile_credentials_on_this_phone({}, { locale })}
          footer={supported.length > 0 ? SENSOR.about({}, { locale }) : undefined}
        >
          {computers.map((computer, index) => (
            <ComputerRow
              key={computer.id}
              computer={computer}
              last={index === computers.length - 1}
              onChange={next => (next ? onSetUp(computer) : onTurnOff(computer))}
            />
          ))}
        </Section>
      )}
      {supported.length > 0 && (
        <Access
          access={access}
          manyComputers={supported.length > 1}
          now={current}
          onRevoke={onRevoke}
        />
      )}
    </ScrollView>
  );
}

/** The state of this phone on one computer, in one short text. */
function computerDetail(computer: ApprovalComputer, locale: Locale): string | undefined {
  const { name, online, phone, problem, refused } = computer;
  if (!online) return m.mobile_credentials_computer_offline({}, { locale });
  if (problem) return setupProblemText(problem, name, locale);
  if (refused) return m.mobile_credentials_refused({}, { locale });
  if (phone?.key === "active") return m.mobile_credentials_ready({}, { locale });
  if (phone?.key === "waiting") return m.mobile_credentials_waiting({}, { locale });
  if (phone?.key === "invalid") return SENSOR.changed({}, { locale });
  if (phone?.admission === "never") {
    return m.mobile_credentials_connect_first({ computer: name }, { locale });
  }
  return undefined;
}

function ComputerRow({
  computer,
  last,
  onChange,
}: {
  computer: ApprovalComputer;
  last: boolean;
  onChange(next: boolean): void;
}) {
  const locale = useLocale();
  const { name, online, supported, phone, busy } = computer;
  const on = phone?.key === "active" || phone?.key === "waiting";
  const canChange = phone !== undefined && (on || phone.admission !== "never");
  return (
    <SettingsRow
      label={
        supported ? name : m.mobile_credentials_update_computer({ computer: name }, { locale })
      }
      detail={supported ? computerDetail(computer, locale) : undefined}
      last={last}
      trailing={
        <SettingsSwitch
          label={m.mobile_credentials_on_this_phone_for({ computer: name }, { locale })}
          value={supported && on}
          disabled={!supported || !online || busy || !canChange}
          onChange={onChange}
        />
      }
    />
  );
}

/** Where a person confirms the code of this phone. */
function codeHelp({ name, phone }: ApprovalComputer, locale: Locale): string {
  if (phone?.admission === "open") {
    return m.mobile_credentials_code_first({ computer: name }, { locale });
  }
  if (phone?.admission === "never") {
    return m.mobile_credentials_connect_first({ computer: name }, { locale });
  }
  return phone && phone.activeApprovers > 0
    ? m.mobile_credentials_code_next({}, { locale })
    : m.mobile_credentials_start_again({ computer: name }, { locale });
}

function SetupCode({ computer, now }: { computer: ApprovalComputer; now: Date }) {
  const locale = useLocale();
  const waiting = computer.phone?.waiting;
  if (!waiting) return null;
  const time = timeLeft(new Date(waiting.expiresAt), now, locale);
  return (
    <Surface className="gap-3">
      <Text variant="item" tone="strong" accessibilityRole="header">
        {m.mobile_credentials_code_for({ computer: computer.name }, { locale })}
      </Text>
      <ApprovalCode code={waiting.code} />
      <Text variant="callout">{codeHelp(computer, locale)}</Text>
      <Text variant="meta" tone="muted" tabular>
        {m.mobile_credentials_expires_in({ time }, { locale })}
      </Text>
    </Surface>
  );
}

function Access({
  access: { entries, unread },
  manyComputers,
  now,
  onRevoke,
}: {
  access: ActiveAccess;
  manyComputers: boolean;
  now: Date;
  onRevoke(entry: AccessEntry): void;
}) {
  const locale = useLocale();
  // A computer that did not answer can still have access, so the empty message would be wrong.
  const unknown = entries?.length === 0 && unread.length > 0;
  return (
    <View className="gap-3">
      {!unknown && (
        <Section title={m.mobile_credentials_active_access({}, { locale })}>
          {entries === null && (
            <View
              accessible
              accessibilityLabel={m.mobile_credentials_active_access_loading({}, { locale })}
              accessibilityState={{ busy: true }}
            >
              <SettingsRowSkeleton last />
            </View>
          )}
          {entries?.length === 0 && (
            <Text variant="callout" tone="muted" className="px-4 py-3">
              {m.mobile_credentials_nothing_open({}, { locale })}
            </Text>
          )}
          {entries?.map((entry, index) => (
            <AccessRow
              key={entry.key}
              entry={entry}
              place={manyComputers ? entry.computerName : null}
              now={now}
              last={index === entries.length - 1}
              onRevoke={() => onRevoke(entry)}
            />
          ))}
        </Section>
      )}
      {unread.map(computer => (
        <Notice
          key={computer}
          text={m.mobile_credentials_access_unread({ computer }, { locale })}
        />
      ))}
    </View>
  );
}

function AccessRow({
  entry: { grant, session, revoking },
  place,
  now,
  last,
  onRevoke,
}: {
  entry: AccessEntry;
  place: string | null;
  now: Date;
  last: boolean;
  onRevoke(): void;
}) {
  const locale = useLocale();
  const item = [...new Set(grant.fields.map(field => visibleText(field.item)))].join(", ");
  const time = timeLeft(new Date(grant.expires_at), now, locale);
  const details = [
    session && visibleText(session),
    place,
    grant.scope === "once"
      ? m.mobile_credentials_one_use({}, { locale })
      : usesText(grant.uses, locale),
    m.mobile_credentials_time_left({ time }, { locale }),
  ];
  return (
    <Row
      title={item}
      subtitle={details.filter(Boolean).join(" · ")}
      divider={!last}
      trailing={
        <Button
          label={m.mobile_credentials_revoke({}, { locale })}
          accessibilityLabel={m.mobile_credentials_revoke_item({ item }, { locale })}
          size="sm"
          variant="destructive"
          loading={revoking}
          onPress={onRevoke}
        />
      }
    />
  );
}
