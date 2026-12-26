import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_credentials";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { Pressable, View } from "react-native";

import { Row, Section, Sheet, Text } from "@/components/ui";
import type { PhoneApproval } from "@/data/credentials";
import { useNow } from "@/lib/use-now";

import { requestTitle, timeLeft } from "./credential-copy";
import { isWaiting, type ApprovalScope, type PasswordRequest } from "./credential-store";
import { PasswordPanel, PasswordResult } from "./password-card";
import { usePressGuard } from "./use-press-guard";
import { visibleText } from "./visible-text";

export interface PasswordSheetProps {
  /** The requests of the session and of its subagents, oldest first. */
  requests: readonly PasswordRequest[];
  phone?: PhoneApproval;
  now?: Date;
  onApprove?(entry: PasswordRequest, scope: ApprovalScope): void;
  onDeny?(entry: PasswordRequest): void;
  onRevoke?(entry: PasswordRequest): Promise<void>;
  onSetUp?(): void;
}

/**
 * P1 over a session. More than one request starts with a list. After a decision, the sheet shows
 * the list of the others, or the result of the last one.
 */
export function PasswordSheet({
  requests: all,
  phone,
  now,
  onApprove,
  onDeny,
  onRevoke,
  onSetUp,
}: PasswordSheetProps) {
  const locale = useLocale();
  // What ended before the sheet opened is not a result of this visit.
  const [old] = useState(
    () => new Set(all.filter(entry => !isWaiting(entry)).map(({ key }) => key))
  );
  const requests = all.filter(({ key }) => !old.has(key));
  const waiting = requests.filter(isWaiting);
  const [chosenKey, setChosenKey] = useState(() =>
    waiting.length === 1 ? (waiting[0]?.key ?? null) : null
  );
  const chosen = requests.find(({ key }) => key === chosenKey);
  const open = chosen && (isWaiting(chosen) || waiting.length === 0) ? chosen : null;

  if (open) {
    return (
      <Sheet
        testID="password-requests"
        title={m.mobile_credentials_request({}, { locale })}
        leading={waiting.length > 1 && <Back onPress={() => setChosenKey(null)} />}
      >
        <View className="px-4 pb-2 pt-1">
          <PasswordPanel
            key={open.key}
            entry={open}
            phone={phone}
            now={now}
            onApprove={scope => onApprove?.(open, scope)}
            onDeny={() => onDeny?.(open)}
            onRevoke={onRevoke && (() => onRevoke(open))}
            onSetUp={onSetUp}
          />
        </View>
      </Sheet>
    );
  }
  const settled = requests.filter(entry => !isWaiting(entry));
  return (
    <Sheet testID="password-requests" title={m.mobile_credentials_requests({}, { locale })}>
      <View className="gap-4 px-4 pb-2 pt-1">
        {settled.map(entry => (
          <View key={entry.key} className="gap-1.5">
            <Text variant="meta" tone="muted">
              {listTitle(entry, locale)}
            </Text>
            <PasswordResult entry={entry} onRevoke={onRevoke && (() => onRevoke(entry))} />
          </View>
        ))}
        {waiting.length > 0 && <WaitingList waiting={waiting} now={now} onOpen={setChosenKey} />}
        {requests.length === 0 && (
          <Text variant="callout" tone="muted">
            {m.mobile_credentials_gone({}, { locale })}
          </Text>
        )}
      </View>
    </Sheet>
  );
}

function listTitle({ subject }: PasswordRequest, locale: Locale): string {
  return subject ? requestTitle(subject, locale) : m.mobile_credentials_request({}, { locale });
}

function WaitingList({
  waiting,
  now,
  onOpen,
}: {
  waiting: readonly PasswordRequest[];
  now?: Date;
  onOpen(key: string): void;
}) {
  const locale = useLocale();
  const clock = useNow();
  const guard = usePressGuard();
  const current = now ?? clock;
  const title = m.mobile_credentials_many_wait({ count: waiting.length }, { locale });
  return (
    <View onLayout={guard.hold}>
      <Section title={waiting.length > 1 ? title : m.mobile_credentials_request({}, { locale })}>
        {waiting.map((entry, index) => {
          const time = timeLeft(new Date(entry.request.expires_at), current, locale);
          const agent = visibleText(entry.subject?.agent ?? entry.request.agent);
          const expiry = m.mobile_credentials_expires_in({ time }, { locale });
          return (
            <Row
              key={entry.key}
              title={listTitle(entry, locale)}
              subtitle={`${agent} · ${expiry}`}
              chevron
              divider={index < waiting.length - 1}
              onPress={() => guard.press(() => onOpen(entry.key))}
            />
          );
        })}
      </Section>
    </View>
  );
}

function Back({ onPress }: { onPress(): void }) {
  const locale = useLocale();
  return (
    <Pressable
      className="min-h-11 justify-center active:opacity-60"
      accessibilityRole="button"
      onPress={onPress}
    >
      <Text variant="body" tone="muted">
        {m.mobile_credentials_back({}, { locale })}
      </Text>
    </Pressable>
  );
}
