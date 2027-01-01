import * as m from "@compozy/i18n/messages/mobile_transcript";
import { useLocale } from "@compozy/i18n/react";
import { LegendList, type LegendListRef } from "@legendapp/list/react-native";
import Brain from "lucide-react-native/icons/brain";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ActivityIndicator, View } from "react-native";

import type { SessionRef } from "@/data/sessions";
import { useThemeColor } from "@/theme/use-theme-color";

import type { TalkTarget } from "../agent-messages/talk-target";
import { ActivityLine } from "./activity-line";
import type { LoadAttachment } from "./attachment-thumbnail";
import { DividerLine } from "./divider-line";
import { JumpToLatest } from "./jump-to-latest";
import { OutgoingMessage, type OutgoingPrompt } from "./outgoing-message";
import { TranscriptPart, type TranscriptView } from "./transcript-part";
import {
  isLiveRow,
  newsKeys,
  unreadCount,
  visibleRows,
  type TranscriptRow,
} from "./transcript-rows";

export interface SessionTranscriptProps {
  rows: readonly TranscriptRow[];
  outgoing: readonly OutgoingPrompt[];
  /** A turn is in progress and the agent does not wait on an answer. */
  working: boolean;
  /** An older page is on its way. */
  loadingOlder?: boolean;
  /** Its computer and project give the agents of the transcript their saved faces. */
  session?: SessionRef;
  /**
   * The session that this one comes from: "Forked from Partner replay". Pass it only when the
   * first message is loaded, because the line stands above it.
   */
  origin?: { text: string; onOpen?(): void };
  onStartReached?(): void;
  onRetryPrompt(id: string): void;
  loadAttachment: LoadAttachment;
  /** Puts the plain text of a message into the composer. */
  onQuote?(text: string): void;
  /** Starts a second session with the conversation up to this message of the user. */
  onFork?(messageId: string): void;
  /** The conversation still changes: a decision or a queued message waits. */
  forkDisabled?: boolean;
  /** Opens the changes of the session. */
  onOpenChanges?(): void;
  /** Opens the messages between agents as one conversation, at one message. */
  onOpenTalk?(target: TalkTarget): void;
}

type Item = TranscriptRow | { kind: "outgoing"; key: string; prompt: OutgoingPrompt };

const CONTENT = { paddingHorizontal: 16, paddingTop: 12, paddingBottom: 16 } as const;
const FOLLOW_END = {
  animated: false,
  on: { dataChange: true, footerLayout: true, itemLayout: true, layout: true },
} as const;

/** Rows of one quiet line. They form a tight group. */
const LINES: ReadonlySet<Item["kind"]> = new Set([
  "tool",
  "thought",
  "work",
  "fold",
  "subagents",
  "turn-end",
  "receipt",
  "mark",
]);

function rowSpacing(item: Item, previous: Item | undefined): string {
  if (!previous) return "";
  if (item.kind === "actions") return "";
  if (item.kind === "user" || item.kind === "outgoing") return "pt-6";
  const line = LINES.has(item.kind);
  const afterLine = LINES.has(previous.kind);
  if (line && afterLine) return "pt-1";
  // A line has its own air above and below its text.
  return line || afterLine ? "pt-2" : "pt-3.25";
}

/**
 * The virtualized transcript. It opens at the end and follows new output while the reader is at
 * the end. A reader who scrolled up keeps the place and gets "Jump to latest".
 */
export function SessionTranscript({
  rows,
  outgoing,
  working,
  loadingOlder = false,
  session,
  origin,
  onStartReached,
  onRetryPrompt,
  loadAttachment,
  onQuote,
  onFork,
  forkDisabled = false,
  onOpenChanges,
  onOpenTalk,
}: SessionTranscriptProps) {
  const locale = useLocale();
  const list = useRef<LegendListRef>(null);
  const loadedRows = useRef(rows);
  /** What the reader saw before leaving the end. Null while the reader is at the end. */
  const [seen, setSeen] = useState<ReadonlySet<string> | null>(null);
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());
  const background = useThemeColor("background");
  const spinner = useThemeColor("muted-foreground");

  const items = useMemo<Item[]>(
    () => [
      ...visibleRows(rows, open),
      ...outgoing.map(prompt => ({
        kind: "outgoing" as const,
        key: `outgoing:${prompt.id}`,
        prompt,
      })),
    ],
    [rows, open, outgoing]
  );

  useEffect(() => {
    loadedRows.current = rows;
  }, [rows]);

  useEffect(
    () =>
      list.current
        ?.getState()
        .listen("isNearEnd", atEnd =>
          setSeen(atEnd ? null : new Set(newsKeys(loadedRows.current)))
        ),
    []
  );

  // A session reference has the same three values in a new object at each read of the session.
  const { computerId, workspaceId, sessionId } = session ?? {};
  const view = useMemo<TranscriptView>(
    () => ({
      isOpen: key => open.has(key),
      toggle: key =>
        setOpen(current => {
          const next = new Set(current);
          if (!next.delete(key)) next.add(key);
          return next;
        }),
      session:
        computerId && workspaceId && sessionId ? { computerId, workspaceId, sessionId } : null,
      loadAttachment,
      onQuote,
      onFork,
      forkDisabled: working || forkDisabled,
      onOpenChanges,
      onOpenTalk,
    }),
    [
      open,
      computerId,
      workspaceId,
      sessionId,
      loadAttachment,
      onQuote,
      onFork,
      working,
      forkDisabled,
      onOpenChanges,
      onOpenTalk,
    ]
  );

  const renderItem = useCallback(
    ({ item, index }: { item: Item; index: number }) => (
      <View className={rowSpacing(item, items[index - 1])}>
        {item.kind === "outgoing" ? (
          <OutgoingMessage prompt={item.prompt} onRetry={onRetryPrompt} />
        ) : (
          <TranscriptPart row={item} view={view} />
        )}
      </View>
    ),
    [items, view, onRetryPrompt]
  );

  const last = rows.at(-1);
  // Text that arrives and a call that runs already show the work. The time is above the composer.
  const thinking = working && last?.kind !== "text" && !(last && isLiveRow(last));

  return (
    <View className="flex-1">
      <LegendList
        ref={list}
        style={{ flex: 1, backgroundColor: background }}
        contentContainerStyle={CONTENT}
        data={items}
        extraData={view}
        keyExtractor={item => item.key}
        getItemType={item => item.kind}
        estimatedItemSize={72}
        initialScrollAtEnd
        alignItemsAtEnd
        maintainScrollAtEnd={FOLLOW_END}
        maintainVisibleContentPosition
        keyboardDismissMode="interactive"
        keyboardShouldPersistTaps="handled"
        onStartReached={onStartReached}
        onStartReachedThreshold={1}
        ListHeaderComponent={
          loadingOlder ? (
            <View
              className="py-4"
              accessible
              accessibilityLabel={m.mobile_transcript_loading_older({}, { locale })}
            >
              <ActivityIndicator color={spinner} />
            </View>
          ) : origin ? (
            <DividerLine
              row={{
                icon: "origin",
                tone: "default",
                text: origin.text,
                detail: null,
                busy: false,
              }}
              onPress={origin.onOpen}
            />
          ) : null
        }
        renderItem={renderItem}
        ListFooterComponent={
          thinking ? (
            <View className="pt-2" accessibilityLiveRegion="polite">
              <ActivityLine
                icon={Brain}
                live
                label={m.mobile_transcript_thinking({}, { locale })}
              />
            </View>
          ) : null
        }
      />
      {seen && (
        <JumpToLatest
          unread={unreadCount(rows, seen)}
          onPress={() => void list.current?.scrollToEnd({ animated: true })}
        />
      )}
    </View>
  );
}
