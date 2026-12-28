import * as list from "@compozy/i18n/messages/session_list";
import { getLocale, type Locale } from "@compozy/i18n";
import { mobile_composer_worktree_changing } from "@compozy/i18n/messages/mobile_composer";
import * as m from "@compozy/i18n/messages/mobile_list";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useSyncExternalStore } from "react";
import { AccessibilityInfo, ActivityIndicator, Pressable, View } from "react-native";
import Animated, { FadeInDown, FadeOutDown, ReduceMotion } from "react-native-reanimated";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { Text } from "@/components/ui";
import { useDataSource } from "@/data/data-source-context";
import { numberFormat } from "@/lib/number-format";
import { pluralForm } from "@/lib/plural";
import { useThemeColor } from "@/theme/use-theme-color";

import {
  sessionNoticeStoreFor,
  type SessionNotice,
  type SessionNoticeText,
} from "./session-notice-store";

const VISIBLE_MS = 6_000;
/** A screen reader needs time to reach "Undo" or "Open". */
const SCREEN_READER_MS = 20_000;
/** The bar floats over the tab bar and the composer. */
const BOTTOM_GAP = 64;

const ENTER = FadeInDown.duration(200).reduceMotion(ReduceMotion.System);
const LEAVE = FadeOutDown.duration(140).reduceMotion(ReduceMotion.System);

function noticeText(notice: SessionNoticeText, locale: Locale): string {
  switch (notice.kind) {
    case "seen": {
      const number = numberFormat(locale);
      const one = (n: number) => pluralForm(n, locale) === "one";
      const done = one(notice.marked) ? list.session_list_seen_one : list.session_list_seen_other;
      const pending = one(notice.acknowledged)
        ? list.session_list_still_pending_one
        : list.session_list_still_pending_other;
      const skipped = one(notice.skipped)
        ? list.session_list_seen_skipped_one
        : list.session_list_seen_skipped_other;
      return [
        `${done({ count: number.format(notice.marked) }, { locale })}.`,
        notice.acknowledged
          ? pending({ count: number.format(notice.acknowledged) }, { locale })
          : null,
        notice.skipped ? skipped({ count: number.format(notice.skipped) }, { locale }) : null,
        notice.failed ? m.mobile_list_couldnt_mark_as_seen({}, { locale }) : null,
      ]
        .filter(Boolean)
        .join(" ");
    }

    case "archived":
      return notice.count === 1
        ? m.mobile_list_notice_archived({}, { locale })
        : m.mobile_list_notice_archived_many({ count: notice.count }, { locale });
    case "later":
      return m.mobile_list_notice_later({}, { locale });
    case "changingFolder":
      return mobile_composer_worktree_changing({}, { locale });
    case "forking":
      return m.mobile_list_notice_forking({}, { locale });
    case "started":
      return m.mobile_list_notice_started({}, { locale });
  }
}

/** The notice, with the action that its button offers. */
function spokenNotice(notice: SessionNotice, locale: Locale): string {
  const text = noticeText(notice, locale);
  if (notice.onUndo) return m.mobile_list_undo_available({ notice: text }, { locale });
  if (notice.onOpen) return m.mobile_list_open_available({ notice: text }, { locale });
  return text;
}

/** Shows the notices of the session verbs over every screen. The root layout mounts it once. */
export function SessionNoticeHost() {
  const { sessions } = useDataSource();
  const store = sessionNoticeStoreFor(sessions);
  const notice = useSyncExternalStore(store.subscribe, store.getSnapshot);
  const { bottom } = useSafeAreaInsets();

  useEffect(() => {
    if (!notice) return;
    // A new language does not say the notice again.
    AccessibilityInfo.announceForAccessibility(spokenNotice(notice, getLocale()));
    if (notice.busy) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let left = false;
    void AccessibilityInfo.isScreenReaderEnabled().then(enabled => {
      if (left) return;
      timer = setTimeout(() => store.clear(notice), enabled ? SCREEN_READER_MS : VISIBLE_MS);
    });
    return () => {
      left = true;
      clearTimeout(timer);
    };
  }, [notice, store]);

  if (!notice) return null;
  return (
    <View
      pointerEvents="box-none"
      className="absolute inset-x-0 items-center px-4"
      style={{ bottom: bottom + BOTTOM_GAP }}
    >
      <Animated.View entering={ENTER} exiting={LEAVE} style={{ maxWidth: "100%" }}>
        <SessionNoticeBar notice={notice} onClose={() => store.clear(notice)} />
      </Animated.View>
    </View>
  );
}

export function SessionNoticeBar({ notice, onClose }: { notice: SessionNotice; onClose?(): void }) {
  const { busy = false, onUndo, onOpen } = notice;
  const onPress = onUndo ?? onOpen;
  const locale = useLocale();
  const ink = useThemeColor("background");
  return (
    <View className="min-h-11 max-w-full flex-row items-center gap-2.5 rounded-pill bg-fg-strong px-4 shadow-dock">
      {busy && <ActivityIndicator size="small" color={ink} />}
      <Text variant="meta" weight="medium" tone="inverse" className="shrink py-2.5">
        {noticeText(notice, locale)}
      </Text>
      {onPress && (
        <Pressable
          accessibilityRole="button"
          hitSlop={{ left: 8, right: 16 }}
          className="min-h-11 min-w-11 items-center justify-center active:opacity-60"
          onPress={() => {
            onClose?.();
            onPress();
          }}
        >
          <Text variant="meta" weight="semibold" tone="inverse" className="underline">
            {onUndo ? m.mobile_list_undo({}, { locale }) : m.mobile_list_open({}, { locale })}
          </Text>
        </Pressable>
      )}
    </View>
  );
}
