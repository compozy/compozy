import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_credentials";
import { useLocale } from "@compozy/i18n/react";
import KeyRound from "lucide-react-native/icons/key-round";
import { useEffect, useState } from "react";
import { View } from "react-native";
import Animated, { FadeInDown, FadeOut, ReduceMotion } from "react-native-reanimated";

import { Button, Icon, useAnnouncement } from "@/components/ui";
import type { SessionRef } from "@/data/sessions";

import { requestTitle } from "./credential-copy";
import { isWaiting, type PasswordRequest } from "./credential-store";
import { usePasswordActions, useSessionPasswords } from "./credentials-context";
import { TextWithName } from "./credential-text";
import { PasswordResult } from "./password-card";
import { usePressGuard } from "./use-press-guard";

/** Time to read a result. After it, the line leaves the screen. */
const RESULT_MS = 8_000;

/** `--duration-base` and `--duration-fast`. */
const ROW_ENTER = FadeInDown.duration(180).reduceMotion(ReduceMotion.System);
const ROW_LEAVE = FadeOut.duration(120).reduceMotion(ReduceMotion.System);

const decidedAt = ({ request }: PasswordRequest) => Date.parse(request.decided_at ?? "") || 0;

function waitingText(
  waiting: readonly PasswordRequest[],
  locale: Locale,
  mark: (name: string) => string = name => name
): string {
  const [first] = waiting;
  if (waiting.length > 1) {
    return m.mobile_credentials_many_wait({ count: waiting.length }, { locale });
  }
  if (first?.subject) return requestTitle(first.subject, locale, mark);
  return mark(m.mobile_credentials_request({}, { locale }));
}

/**
 * P2: the password requests of a session and of its subagents, above the composer. It never hides
 * the composer or a question, and it stays until each request closes.
 */
export function PasswordRow({ session, onReview }: { session: SessionRef; onReview(): void }) {
  const locale = useLocale();
  const guard = usePressGuard();
  const { revoke } = usePasswordActions();
  const requests = useSessionPasswords(session);
  const waiting = requests.filter(isWaiting);
  const settled = requests.filter(entry => !isWaiting(entry));
  // A result from before this screen opened is old news.
  const [seen, setSeen] = useState<ReadonlySet<string>>(
    () => new Set(settled.map(({ key }) => key))
  );
  const news = settled.filter(({ key }) => !seen.has(key));
  const newKeys = JSON.stringify(news.map(({ key }) => key));

  useEffect(() => {
    const keys: string[] = JSON.parse(newKeys);
    if (keys.length === 0) return;
    const timer = setTimeout(() => setSeen(known => new Set([...known, ...keys])), RESULT_MS);
    return () => clearTimeout(timer);
  }, [newKeys]);

  // One announcement for a new request. The focus stays in the composer.
  useAnnouncement(waiting.length > 0 ? waitingText(waiting, locale) : null);

  const latest = [...news].sort((a, b) => decidedAt(a) - decidedAt(b)).at(-1);
  if (!latest && waiting.length === 0) return null;
  return (
    <View className="gap-2 bg-background px-3 pt-2">
      {latest && (
        <Animated.View key={latest.key} exiting={ROW_LEAVE} className="px-1.5">
          <PasswordResult entry={latest} onRevoke={() => revoke(latest)} />
        </Animated.View>
      )}
      {waiting.length > 0 && (
        <Animated.View entering={ROW_ENTER} exiting={ROW_LEAVE} onLayout={guard.hold}>
          <View className="min-h-13 flex-row items-center gap-2.75 rounded-xl border border-line bg-card px-3.75 py-2">
            <Icon icon={KeyRound} size={18} color="attn" />
            <TextWithName
              variant="callout"
              className="min-w-0 flex-1"
              accessibilityLiveRegion="polite"
            >
              {mark => waitingText(waiting, locale, mark)}
            </TextWithName>
            <Button
              label={m.mobile_credentials_review({}, { locale })}
              size="sm"
              onPress={() => guard.press(onReview)}
            />
          </View>
        </Animated.View>
      )}
    </View>
  );
}
