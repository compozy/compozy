import { parseTimestamp } from "@compozy/client-core";
import * as m from "@compozy/i18n/messages/mobile_needs_you";
import { useLocale } from "@compozy/i18n/react";
import CloudOff from "lucide-react-native/icons/cloud-off";
import CircleCheck from "lucide-react-native/icons/circle-check";
import RotateCw from "lucide-react-native/icons/rotate-cw";
import { Fragment, type ReactNode } from "react";
import { RefreshControl, View } from "react-native";
import { KeyboardAwareScrollView } from "react-native-keyboard-controller";

import { Button, EmptyState, Icon, Notice, Skeleton, Surface, Text } from "@/components/ui";
import { useThemeColor } from "@/theme/use-theme-color";

import { CardMotion } from "./card-motion";
import type { NeedsYouEntry, NeedsYouSnapshot, QuestionAnswer } from "./needs-you-store";
import { RequestCard } from "./request-card";

const ROW_OF_CHOICES = ["refuse", "always", "once"] as const;

/** A card of another feature between the requests, at the place of its age. */
export interface QueueCard {
  key: string;
  createdAt: string;
  /** A `CardMotion` with the card. */
  content: ReactNode;
}

export interface NeedsYouListProps {
  state: Pick<
    NeedsYouSnapshot,
    "status" | "stale" | "entries" | "offlineComputers" | "unreadComputers" | "loadedAt"
  >;
  /** More cards that wait for the user. */
  extra?: readonly QueueCard[];
  /** What needs the user but is not a request of an agent. It shows above the requests. */
  header?: ReactNode;
  refreshing?: boolean;
  onRefresh?(): void;
  onDecide?(entry: NeedsYouEntry, decision: string): void;
  onAnswer?(entry: NeedsYouEntry, answer: QuestionAnswer): void;
  onDraft?(entry: NeedsYouEntry, text: NeedsYouEntry["draft"]): void;
  onOpenSession?(entry: NeedsYouEntry): void;
  onEdit?(entry: NeedsYouEntry): void;
}

/** M7: the requests of every online computer, oldest first (US-017). */
export function NeedsYouList(props: NeedsYouListProps) {
  return (
    <RequestScroll refreshing={props.refreshing} onRefresh={props.onRefresh}>
      <ListBody {...props} />
    </RequestScroll>
  );
}

/** Space between the text field and the keyboard, with the edge of its card in view. */
const KEYBOARD_SPACE = 28;

/**
 * The scroll container of the request screens. The keyboard never covers the text field. It does not
 * use `automaticallyAdjustKeyboardInsets`: with that, each keyboard of the app, also in another tab,
 * moves this list under its header.
 */
export function RequestScroll({
  refreshing = false,
  onRefresh,
  children,
}: {
  refreshing?: boolean;
  onRefresh?(): void;
  children: ReactNode;
}) {
  const spinner = useThemeColor("muted-foreground");
  const background = useThemeColor("background");
  return (
    <KeyboardAwareScrollView
      style={{ flex: 1, backgroundColor: background }}
      contentContainerStyle={{
        flexGrow: 1,
        paddingHorizontal: 14,
        paddingTop: 4,
        paddingBottom: 32,
      }}
      bottomOffset={KEYBOARD_SPACE}
      contentInsetAdjustmentBehavior="automatic"
      keyboardDismissMode="interactive"
      keyboardShouldPersistTaps="handled"
      refreshControl={
        onRefresh ? (
          <RefreshControl
            refreshing={refreshing}
            onRefresh={onRefresh}
            tintColor={spinner}
            colors={[spinner]}
          />
        ) : undefined
      }
    >
      {children}
    </KeyboardAwareScrollView>
  );
}

const NO_CARDS: readonly QueueCard[] = [];

function ListBody({
  state,
  extra = NO_CARDS,
  header,
  refreshing,
  onRefresh,
  onDecide,
  onAnswer,
  onDraft,
  onOpenSession,
  onEdit,
}: NeedsYouListProps) {
  const locale = useLocale();
  if (state.status === "loading" && extra.length === 0) {
    return (
      <View
        accessible
        accessibilityLabel={m.mobile_needs_you_loading({}, { locale })}
        accessibilityState={{ busy: true }}
        className="gap-3"
      >
        <SkeletonCard />
        <SkeletonCard />
      </View>
    );
  }

  if (state.status === "error" && extra.length === 0) {
    return (
      <EmptyState
        icon={CloudOff}
        title={m.mobile_needs_you_load_failed({}, { locale })}
        description={m.mobile_needs_you_unreachable({}, { locale })}
        className="flex-1"
        actions={
          onRefresh && (
            <Button
              label={m.mobile_needs_you_try_again({}, { locale })}
              variant="secondary"
              loading={refreshing}
              onPress={onRefresh}
            />
          )
        }
      />
    );
  }

  // The time of the load, so the ages change together and not in the middle of a tap.
  const now = new Date(state.loadedAt);
  const requests = state.entries.map(entry => ({
    key: entry.item.key,
    createdAt: entry.item.interaction.created_at,
    content: (
      <CardMotion>
        <RequestCard
          entry={entry}
          now={now}
          onEdit={onEdit && (() => onEdit(entry))}
          onDecide={onDecide && (decision => onDecide(entry, decision))}
          onAnswer={onAnswer && (answer => onAnswer(entry, answer))}
          onDraft={onDraft && (text => onDraft(entry, text))}
          onOpenSession={onOpenSession && (() => onOpenSession(entry))}
        />
      </CardMotion>
    ),
  }));
  const cards = withExtra(requests, extra);
  return (
    <View className="flex-1 gap-3">
      {state.status === "error" && (
        <Notice icon={CloudOff} text={m.mobile_needs_you_load_failed({}, { locale })} />
      )}
      {state.stale && <Notice icon={CloudOff} text={m.mobile_needs_you_stale({}, { locale })} />}
      {/* Above the requests: below them, a long list hides that requests are missing. */}
      <ComputerLines offline={state.offlineComputers} unread={state.unreadComputers} />
      {header}
      {cards.length === 0 && !header ? (
        <EmptyState
          icon={CircleCheck}
          title={m.mobile_needs_you_empty({}, { locale })}
          className="flex-1"
        />
      ) : (
        cards.map(({ key, content }) => <Fragment key={key}>{content}</Fragment>)
      )}
    </View>
  );
}

/** The queue is already sorted, so only the cards of other features need a place in it. */
function withExtra(requests: QueueCard[], extra: readonly QueueCard[]): QueueCard[] {
  if (extra.length === 0) return requests;
  return [...requests, ...extra].sort(
    (a, b) => parseTimestamp(a.createdAt) - parseTimestamp(b.createdAt)
  );
}

/** Names the computers whose requests the phone cannot read now (US-017.EC-2). */
function ComputerLines({
  offline,
  unread,
}: {
  offline: NeedsYouSnapshot["offlineComputers"];
  unread: NeedsYouSnapshot["unreadComputers"];
}) {
  const locale = useLocale();
  const lines = [
    ...offline.map(({ id, name }) => ({
      id,
      icon: CloudOff,
      text: m.mobile_needs_you_computer_offline({ computer: name }, { locale }),
    })),
    ...unread.map(({ id, name }) => ({
      id,
      icon: RotateCw,
      text: m.mobile_needs_you_computer_unread({ computer: name }, { locale }),
    })),
  ];
  if (lines.length === 0) return null;
  return (
    <View className="gap-2 px-1 pb-1">
      {lines.map(({ id, icon, text }) => (
        <View key={id} accessible className="flex-row items-start gap-2">
          <View className="pt-0.5">
            <Icon icon={icon} size={16} color="muted-foreground" />
          </View>
          <Text variant="meta" tone="muted" className="flex-1">
            {text}
          </Text>
        </View>
      ))}
    </View>
  );
}

/** A placeholder in the shape of a permission card. */
export function SkeletonCard() {
  return (
    <Surface className="gap-3">
      <View className="min-h-11 flex-row items-center gap-3">
        <Skeleton className="size-8.5 rounded-pill" />
        <View className="flex-1 gap-2">
          <Skeleton className="h-4 w-3/5" />
          <Skeleton className="h-3 w-2/5" />
        </View>
      </View>
      <View className="flex-row items-center gap-3">
        <Skeleton className="size-8.5 rounded-md" />
        <Skeleton className="h-4 w-2/5" />
      </View>
      <Skeleton className="h-12 w-full rounded-lg" />
      <View className="flex-row gap-1.75 border-t border-line-soft pt-3">
        {ROW_OF_CHOICES.map(key => (
          <View key={key} className="flex-1">
            <Skeleton className="h-11 w-full rounded-pill" />
          </View>
        ))}
      </View>
    </Surface>
  );
}
