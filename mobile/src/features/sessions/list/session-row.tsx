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
import { SessionAgentFace, useAgentName } from "@/features/agents/session-agent-face";
import { cn } from "@/lib/cn";
import { pluralForm } from "@/lib/plural";

import type { ChildBranch } from "./session-list-items";
import { sessionMenu, sessionSwipes, type SessionAction } from "./session-menu";
import {
  agentFaceState,
  faceState,
  rowView,
  type RowDetail,
  type RowView,
} from "./session-row-model";
import { SessionRowSwipe } from "./session-row-swipe";
import type { ListedSession } from "./session-threads";

const DETAIL_TONE: Record<RowDetail["tone"], TextTone> = {
  attention: "attn",
  failed: "destructive",
  warning: "warning",
  working: "brand",
  model: "secondary",
  quiet: "muted",
};

const FOLD = { duration: 180, easing: Easing.bezier(0.4, 0, 0.2, 1) } as const;
const MODEL_SHRINK = { flexShrink: 1 } as const;
/** The project gives way first. The state of the session is the last to shorten. */
const STATE_SHRINK = { flexShrink: 0.25 } as const;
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
  const agentName = useAgentName({ ...row.ref, agentName: row.agent ? session.agent_name : "" });
  const view = rowView(row, { child, branch, now, locale, agentName });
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
        <StateCell row={row} view={view} child={child} />
        <View className="min-w-0 flex-1">
          <TitleLine view={view} live={live} />
          <View className="mt-0.5 flex-row items-center gap-[7px]">
            {row.agent ? (
              <AgentFacts view={view} />
            ) : (
              <RowFacts row={row} view={view} live={live} />
            )}
            {branch && <FoldToggle branch={branch} live={live} onPress={onToggle} />}
          </View>
          <RowChips view={view} />
        </View>
      </Pressable>
    </SessionRowSwipe>
  );
}

function StateCell({ row, view, child }: { row: ListedSession; view: RowView; child: boolean }) {
  if (row.agent) return <AgentCell row={row} child={child} />;
  return (
    <View className={cn("items-center pt-[5px]", child ? "w-[34px]" : "w-[42px]")}>
      <StateGlyph state={view.glyph} size={14} halo={view.needsYou} />
    </View>
  );
}

/** What the row is, then its time. The count of an agent that waits takes the place of the time. */
function TitleLine({ view, live }: { view: RowView; live: boolean }) {
  return (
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
      {view.attentionCount > 0 ? (
        <AttentionCount count={view.attentionCount} />
      ) : (
        <Text variant="caption" tone="muted" tabular>
          {view.time}
        </Text>
      )}
    </View>
  );
}

/** The face of an always-on agent shows its state in the place of the glyph. */
function AgentCell({ row, child }: { row: ListedSession; child: boolean }) {
  const { ref, session, staleLabel } = row;
  return (
    <View
      className={cn(
        "items-center self-start pt-1.5",
        child ? "w-[34px]" : "w-[42px]",
        staleLabel !== null && "opacity-60"
      )}
    >
      <SessionAgentFace
        computerId={ref.computerId}
        workspaceId={ref.workspaceId}
        agentName={session.agent_name}
        size={child ? 22 : 28}
        state={agentFaceState(row)}
        decorative
      />
    </View>
  );
}

/** How many things wait for the user on one agent. */
export function AttentionCount({ count }: { count: number }) {
  return (
    <View className="min-h-[18px] min-w-[18px] items-center justify-center rounded-pill bg-attn px-[5px]">
      <Text variant="count" tone="inverse" tabular>
        {count > 99 ? "99+" : count}
      </Text>
    </View>
  );
}

/** The project, the state of the always-on agent in words, then the title of its session. */
function AgentFacts({ view }: { view: RowView }) {
  const { project, detail, notes, subtitle } = view;
  return (
    <>
      {project && (
        <Text variant="meta" tone="muted" numberOfLines={1} className="shrink">
          {project}
        </Text>
      )}
      <Text
        variant="meta"
        tone={DETAIL_TONE[detail.tone]}
        weight={detail.tone === "warning" || detail.tone === "failed" ? "medium" : "normal"}
        numberOfLines={1}
        style={STATE_SHRINK}
      >
        {[detail.text, ...notes].join(" · ")}
      </Text>
      {/* It takes only the room that is left, so the state of the agent stays whole. */}
      {subtitle && (
        <Text variant="meta" tone="subtle" numberOfLines={1} className="min-w-0 flex-1">
          {subtitle}
        </Text>
      )}
    </>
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
        style={detail.tone === "model" ? MODEL_SHRINK : STATE_SHRINK}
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
