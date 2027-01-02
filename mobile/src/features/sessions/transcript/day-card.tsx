import {
  briefingText,
  webLink,
  type DayItem,
  type DaySection,
} from "@compozy/client-core/always-on";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import CalendarClock from "lucide-react-native/icons/calendar-clock";
import Check from "lucide-react-native/icons/check";
import TriangleAlert from "lucide-react-native/icons/triangle-alert";
import type { ReactNode } from "react";
import { Pressable, View } from "react-native";

import { Icon, Skeleton, Text, type TextTone } from "@/components/ui";
import { openLink } from "@/lib/links";

import { ActivityLine } from "./activity-line";
import { formatClock } from "./clock";
import { CardHead } from "./message-cards";
import { countText, type CountMessages } from "./messages";
import type { DayCardRow } from "./transcript-rows";

const NEW_ITEMS: CountMessages = {
  one: m.session_background_day_new_one,
  other: m.session_background_day_new_other,
};
const DONE_ITEMS: CountMessages = {
  one: m.session_background_day_done_one,
  other: m.session_background_day_done_other,
};

/** Two items have a gap of 10 pt, so each link takes one half of it. */
const LINK_SLOP = { top: 5, bottom: 5 };

function ItemRow({
  item,
  tone,
  fresh = false,
  children,
}: {
  item: DayItem;
  tone: TextTone;
  fresh?: boolean;
  /** The mark before the text. */
  children: ReactNode;
}) {
  const locale = useLocale();
  const url = webLink(item.resource_ref);
  const mark = m.session_background_day_new({}, { locale });
  const label = fresh ? `${item.title}, ${mark}` : item.title;
  const content = (
    <>
      <View className="w-3 items-center justify-center">
        {/* The empty text has the height of one line, so the mark stays on the first line. */}
        <Text variant="callout">{"\u200B"}</Text>
        <View className="absolute">{children}</View>
      </View>
      <Text
        variant="callout"
        tone={tone}
        weight={fresh ? "medium" : "normal"}
        className={url ? "flex-1 underline" : "flex-1"}
      >
        {item.title}
        {fresh && (
          <Text variant="callout" tone="brand" weight="medium">
            {` ${mark}`}
          </Text>
        )}
      </Text>
    </>
  );
  if (!url) {
    return (
      <View className="flex-row items-start gap-2.5" accessible accessibilityLabel={label}>
        {content}
      </View>
    );
  }
  return (
    <Pressable
      className="flex-row items-start gap-2.5 active:opacity-60"
      hitSlop={LINK_SLOP}
      accessibilityRole="link"
      accessibilityLabel={label}
      onPress={() => openLink(url)}
    >
      {content}
    </Pressable>
  );
}

const DOT = <View className="size-1.5 rounded-pill bg-line-strong" />;

function DoneItems({
  items,
  open,
  onToggle,
}: {
  items: readonly DayItem[];
  open: boolean;
  onToggle(): void;
}) {
  const locale = useLocale();
  if (items.length === 0) return null;
  return (
    <View className="gap-2">
      <ActivityLine
        icon={Check}
        label={countText(DONE_ITEMS, items.length, locale)}
        open={open}
        onToggle={onToggle}
      />
      {open &&
        items.map(item => (
          <ItemRow key={item.key} item={item} tone="muted">
            <Icon icon={Check} size={12} color="subtle" />
          </ItemRow>
        ))}
    </View>
  );
}

function Incomplete({ empty }: { empty: boolean }) {
  const locale = useLocale();
  const text = empty
    ? m.session_background_day_incomplete_empty
    : m.session_background_day_incomplete;
  return (
    <View className="flex-row items-start gap-2" accessible>
      <View className="pt-0.5">
        <Icon icon={TriangleAlert} size={14} color="warning" />
      </View>
      <Text variant="meta" tone="secondary" className="flex-1">
        {text({}, { locale })}
      </Text>
    </View>
  );
}

function ScheduleItems({
  section,
  doneOpen,
  onToggleDone,
}: {
  section: DaySection;
  doneOpen: boolean;
  onToggleDone(): void;
}) {
  const { fresh, open, done, body, incomplete } = section;
  const listed = fresh.length + open.length + done.length > 0;
  // The items say the same as the words of the schedule.
  const words = listed ? "" : briefingText(body);
  return (
    <View className="gap-2.5">
      <Text variant="caption" tone="muted" weight="medium" accessibilityRole="header">
        {section.title}
      </Text>
      {incomplete && <Incomplete empty={!listed && !words} />}
      {words !== "" && (
        <Text variant="callout" tone="secondary">
          {words}
        </Text>
      )}
      {fresh.map(item => (
        <ItemRow key={item.key} item={item} tone="strong" fresh>
          {DOT}
        </ItemRow>
      ))}
      {open.map(item => (
        <ItemRow key={item.key} item={item} tone="default">
          {DOT}
        </ItemRow>
      ))}
      <DoneItems items={done} open={doneOpen} onToggle={onToggleDone} />
    </View>
  );
}

export interface DayCardProps {
  row: DayCardRow;
  /** The keys of the finished items that the user opened. The list keeps them. */
  isOpen(key: string): boolean;
  onToggle(key: string): void;
}

/** The day of an always-on agent, with the items as they are now. */
export function DayCard({ row, isOpen, onToggle }: DayCardProps) {
  const locale = useLocale();
  const { content } = row;
  if (!content) {
    return (
      <View
        className="gap-3 rounded-lg border border-line bg-card px-3.5 py-3"
        accessible
        accessibilityLabel={row.title}
        accessibilityState={{ busy: true }}
      >
        <CardHead icon={CalendarClock}>{row.title}</CardHead>
        <Skeleton className="h-3.5 w-full" />
        <Skeleton className="h-3.5 w-3/5" />
      </View>
    );
  }
  const { sections, fresh, checkedAt } = content;
  return (
    <View className="gap-4 rounded-lg border border-line bg-card px-3.5 py-3">
      <CardHead
        icon={CalendarClock}
        trailing={
          fresh > 0 && (
            <Text variant="caption" tone="brand" weight="medium">
              {countText(NEW_ITEMS, fresh, locale)}
            </Text>
          )
        }
      >
        {row.title}
      </CardHead>
      {sections.map(section => {
        const key = `${row.key}:${section.id}:done`;
        return (
          <ScheduleItems
            key={section.id}
            section={section}
            doneOpen={isOpen(key)}
            onToggleDone={() => onToggle(key)}
          />
        );
      })}
      {checkedAt !== null && (
        <Text variant="caption" tone="muted" tabular className="border-t border-line-soft pt-2.5">
          {m.session_background_day_checked_at({ time: formatClock(checkedAt) }, { locale })}
        </Text>
      )}
    </View>
  );
}
