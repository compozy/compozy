import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";
import { useLocale } from "@compozy/i18n/react";
import ChevronDown from "lucide-react-native/icons/chevron-down";
import CornerDownRight from "lucide-react-native/icons/corner-down-right";
import { useEffect } from "react";
import { Pressable, View } from "react-native";
import Animated, {
  Easing,
  useAnimatedStyle,
  useSharedValue,
  withTiming,
} from "react-native-reanimated";

import {
  Icon,
  LabelChip,
  ProviderMark,
  PullRequestChip,
  Skeleton,
  StateGlyph,
  Text,
  type TextTone,
} from "@/components/ui";
import { SessionAgentFace } from "@/features/agents/session-agent-face";
import { cn } from "@/lib/cn";
import { pluralForm } from "@/lib/plural";

import type { ChildBranch } from "./session-list-items";
import { sessionMenu, sessionSwipes, type SessionAction } from "./session-menu";
import { faceState, rowView, type RowDetail, type RowView } from "./session-row-model";
import { SessionRowSwipe } from "./session-row-swipe";
import type { ListedSession } from "./session-threads";

const DETAIL_TONE: Record<RowDetail["tone"], TextTone> = {
  attention: "attn",
  failed: "destructive",
  model: "secondary",
  quiet: "muted",
};

const FOLD = { duration: 180, easing: Easing.bezier(0.4, 0, 0.2, 1) } as const;
const TOGGLE_SLOP = { top: 11, bottom: 11, left: 12, right: 16 } as const;

/** Name of the screen reader action that folds a thread. The other names are session actions. */
const FOLD_ACTION = "toggle-children";

export interface SessionRowProps {
  row: ListedSession;
  now: Date;
  /** The row sits under its parent. */
  child?: boolean;
  branch?: ChildBranch | null;
  onOpen?(row: ListedSession): void;
  /** Long press. */
  onMenu?(row: ListedSession): void;
  onAction?(action: SessionAction, row: ListedSession): void;
  onToggle?(): void;
}

/**
 * One session: its state, title, and time, then the project, the agent, and what it runs. Only a
 * session that needs the user, or that failed, says its state in words.
 */
export function SessionRow({
  row,
  now,
  child = false,
  branch = null,
  onOpen,
  onMenu,
  onAction,
  onToggle,
}: SessionRowProps) {
  const locale = useLocale();
  const { session, staleLabel } = row;
  const live = staleLabel === null;
  const view = rowView(row, { child, branch, now, locale });
  const menu = sessionMenu(session, live, locale);
  const act = (action: SessionAction) => onAction?.(action, row);

  return (
    <SessionRowSwipe swipes={sessionSwipes(menu)} onAction={act}>
      <Pressable
        className={cn(
          "min-h-11 flex-row bg-background py-[9px] pr-4 active:bg-surface-2",
          child && "pl-[27px]"
        )}
        accessibilityRole="button"
        accessibilityLabel={view.accessibilityLabel}
        accessibilityState={branch ? { expanded: branch.open } : undefined}
        accessibilityActions={[
          ...(branch ? [{ name: FOLD_ACTION, label: foldLabel(branch, locale) }] : []),
          ...menu.flat().map(({ action, label }) => ({ name: action, label })),
        ]}
        onAccessibilityAction={({ nativeEvent }) => {
          if (nativeEvent.actionName === FOLD_ACTION) onToggle?.();
          else act(nativeEvent.actionName as SessionAction);
        }}
        onPress={() => onOpen?.(row)}
        onLongPress={onMenu && (() => onMenu(row))}
      >
        {child && (
          <View className="absolute -top-1.5 left-[21px] h-6 w-3.5 rounded-bl-md border-b-[1.5px] border-l-[1.5px] border-line" />
        )}
        <View className={cn("items-center pt-[5px]", child ? "w-[34px]" : "w-[42px]")}>
          <StateGlyph state={view.glyph} size={14} halo={view.needsYou} />
        </View>
        <View className="min-w-0 flex-1">
          <View className="flex-row items-baseline gap-2.5">
            <Text
              variant="item"
              weight={view.needsYou ? "medium" : "normal"}
              tone={live ? (view.needsYou ? "strong" : "default") : "muted"}
              numberOfLines={1}
              className="flex-1"
            >
              {view.title}
            </Text>
            <Text variant="caption" tone="muted" tabular>
              {view.time}
            </Text>
          </View>
          <View className="mt-0.5 flex-row items-center gap-[7px]">
            <RowFacts row={row} view={view} live={live} />
            {branch && <FoldToggle branch={branch} live={live} onPress={onToggle} />}
          </View>
          <RowChips view={view} />
        </View>
      </Pressable>
    </SessionRowSwipe>
  );
}

/** The project, the agent, and what the session runs or needs. */
function RowFacts({ row, view, live }: { row: ListedSession; view: RowView; live: boolean }) {
  const { ref, session, signal } = row;
  const { project, detail, notes } = view;
  return (
    <>
      {project && (
        <Text variant="meta" tone="muted" numberOfLines={1} className="shrink">
          {project}
        </Text>
      )}
      <View className={live ? undefined : "opacity-60"}>
        <SessionAgentFace
          computerId={ref.computerId}
          workspaceId={ref.workspaceId}
          agentName={session.agent_name}
          size={19}
          state={live ? faceState(signal.glyph) : "idle"}
          decorative
        />
      </View>
      <ProviderMark provider={session.provider} size={15} muted={!live} />
      <Text
        variant="meta"
        tone={DETAIL_TONE[detail.tone]}
        weight={detail.tone === "attention" ? "medium" : "normal"}
        numberOfLines={1}
        // The project gives way first. The state of the session is the last to shorten.
        style={{ flexShrink: detail.tone === "model" ? 1 : 0.25 }}
      >
        {[detail.text, ...notes].join(" · ")}
      </Text>
    </>
  );
}

function RowChips({ view }: { view: RowView }) {
  const { labels, moreLabels, pullRequest } = view;
  if (labels.length === 0 && !pullRequest) return null;
  return (
    <View className="mt-[5px] flex-row flex-wrap items-center gap-1.5">
      {pullRequest && <PullRequestChip number={pullRequest.number} state={pullRequest.state} />}
      {labels.map(label => (
        <LabelChip key={label.id} name={label.name} color={label.color} />
      ))}
      {moreLabels > 0 && (
        <Text variant="badge" tone="muted" tabular>
          {`+${moreLabels}`}
        </Text>
      )}
    </View>
  );
}

function foldLabel({ count, open }: ChildBranch, locale: Locale): string {
  const one = pluralForm(count, locale) === "one";
  if (open) {
    return one
      ? m.mobile_list_hide_children_one({ count }, { locale })
      : m.mobile_list_hide_children_other({ count }, { locale });
  }
  return one
    ? m.mobile_list_show_children_one({ count }, { locale })
    : m.mobile_list_show_children_other({ count }, { locale });
}

/** Count of the children. A folded thread takes the color of their strongest state. */
function FoldToggle({
  branch,
  live,
  onPress,
}: {
  branch: ChildBranch;
  live: boolean;
  onPress?(): void;
}) {
  const locale = useLocale();
  const turn = useSharedValue(branch.open ? 0 : -90);
  useEffect(() => {
    turn.value = withTiming(branch.open ? 0 : -90, FOLD);
  }, [branch.open, turn]);
  const chevron = useAnimatedStyle(() => ({ transform: [{ rotate: `${turn.value}deg` }] }));
  const signal = live && !branch.open ? branch.signal : null;
  const tone =
    signal === "attention"
      ? ({ text: "attn", icon: "attn" } as const)
      : signal === "failed"
        ? ({ text: "destructive", icon: "destructive" } as const)
        : ({ text: "muted", icon: "muted-foreground" } as const);

  return (
    <Pressable
      className="ml-auto flex-row items-center gap-[3px] pl-1 active:opacity-60"
      hitSlop={TOGGLE_SLOP}
      accessibilityRole="button"
      accessibilityLabel={foldLabel(branch, locale)}
      accessibilityState={{ expanded: branch.open }}
      onPress={onPress}
    >
      <Icon icon={CornerDownRight} size={13} color={tone.icon} />
      <Text variant="meta" tone={tone.text} tabular>
        {branch.count}
      </Text>
      <Animated.View style={chevron}>
        <Icon icon={ChevronDown} size={13} color={tone.icon} />
      </Animated.View>
    </Pressable>
  );
}

/** "Show 4 more" under an open thread. It aligns with the titles of the children. */
export function MoreChildrenRow({ hidden, onPress }: { hidden: number; onPress?(): void }) {
  const locale = useLocale();
  return (
    <Pressable
      className="min-h-11 justify-center bg-background pl-[61px] pr-4 active:bg-surface-2"
      accessibilityRole="button"
      onPress={onPress}
    >
      <Text variant="meta" tone="muted">
        {hidden > 0
          ? m.mobile_list_show_more({ count: hidden }, { locale })
          : m.mobile_list_show_less({}, { locale })}
      </Text>
    </Pressable>
  );
}

/** The geometry of a row while the first sessions load. `wide` varies the length of the title. */
export function SessionRowSkeleton({ wide = false, chips = false }) {
  return (
    <View className="flex-row py-[9px] pr-4">
      <View className="w-[42px] items-center pt-[5px]">
        <Skeleton className="size-3.5 rounded-pill" />
      </View>
      <View className="flex-1">
        <View className="h-[23px] flex-row items-center justify-between gap-2.5">
          <View className={wide ? "w-3/4" : "w-1/2"}>
            <Skeleton className="h-3.5 rounded-xs" />
          </View>
          <Skeleton className="h-3 w-6 rounded-xs" />
        </View>
        <View className="mt-0.5 h-[22px] flex-row items-center gap-[7px]">
          <Skeleton className="h-3 w-16 rounded-xs" />
          <Skeleton className="size-[19px] rounded-pill" />
          <Skeleton className="h-3 w-24 rounded-xs" />
        </View>
        {chips && (
          <View className="mt-[5px] flex-row gap-1.5">
            <Skeleton className="h-[22px] w-14 rounded-pill" />
            <Skeleton className="h-[22px] w-16 rounded-pill" />
          </View>
        )}
      </View>
    </View>
  );
}
