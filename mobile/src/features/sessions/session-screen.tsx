import type { TranscriptConnection } from "@compozy/client-core";
import * as m from "@compozy/i18n/messages/mobile_session";
import { useLocale } from "@compozy/i18n/react";
import CloudOff from "lucide-react-native/icons/cloud-off";
import MessageSquareOff from "lucide-react-native/icons/message-square-off";
import MoveRight from "lucide-react-native/icons/move-right";
import type { ReactNode } from "react";
import { ActivityIndicator, View } from "react-native";
import { KeyboardAvoidingView } from "react-native-keyboard-controller";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { Button, EmptyState, Skeleton, Text, useAnnouncement } from "@/components/ui";
import type { SessionRef } from "@/data/sessions";
import { useThemeColor } from "@/theme/use-theme-color";

import type { TalkTarget } from "./agent-messages/talk-target";
import { Composer, type ComposerProps } from "./composer/composer";
import { SessionHeader, type SessionHeaderProps } from "./session-header";
import type { LoadAttachment } from "./transcript/attachment-thumbnail";
import { InteractionSlot, type InteractionSlotProps } from "./transcript/interaction-slot";
import type { OutgoingPrompt } from "./transcript/outgoing-message";
import type { SessionTranscriptProps } from "./transcript/session-transcript";

export type SessionScreenState =
  | { status: "loading" }
  /** The first read failed, so there is nothing to show. */
  | { status: "unreachable" }
  | { status: "moved"; computerName: string }
  | { status: "gone" }
  | {
      status: "ready";
      outgoing: readonly OutgoingPrompt[];
      connection: TranscriptConnection;
      loadingOlder: boolean;
      /** A turn is in progress and the agent does not wait on an answer. */
      working: boolean;
    };

export interface SessionScreenProps {
  header: SessionHeaderProps;
  state: SessionScreenState;
  computerName: string;
  composer: Omit<ComposerProps, "bottomInset">;
  /** What the agent waits for. It needs a `NeedsYouProvider` above the screen. */
  asks?: Omit<InteractionSlotProps, "bottomInset" | "children">;
  /** The password requests of the session. They show also next to a question that blocks. */
  passwords?: ReactNode;
  retrying?: boolean;
  onBack(): void;
  onRetry(): void;
  onLoadOlder?(): void;
  onRetryPrompt(id: string): void;
  /** Puts the text of a message into the composer. */
  onQuote?(text: string): void;
  /** Starts a second session with the conversation up to a message. */
  onFork?(messageId: string): void;
  /** A request or a queued message waits, so the conversation is not complete. */
  forkDisabled?: boolean;
  /** Absent while the computer does not answer. */
  onOpenChanges?(): void;
  /** Opens the messages between agents as one conversation, at one message. */
  onOpenTalk?(target: TalkTarget): void;
  /** The session that this one was forked from. */
  origin?: SessionTranscriptProps["origin"];
  loadAttachment: LoadAttachment;
  /** Draws the transcript. It reads its own rows, so new text does not render the whole screen. */
  renderTranscript(props: Omit<SessionTranscriptProps, "rows">): ReactNode;
}

/** M5: the bar of the session, its live transcript, and the composer or the pending request. */
export function SessionScreen({ header, ...body }: SessionScreenProps) {
  return (
    <View className="flex-1 bg-background">
      <SessionHeader {...header} />
      <SessionBody {...body} session={header.session} />
    </View>
  );
}

function SessionBody(props: Omit<SessionScreenProps, "header"> & { session: SessionRef }) {
  const { state, computerName, composer, asks, retrying, onBack, onRetry } = props;
  const locale = useLocale();
  const insets = useSafeAreaInsets();
  const field = <Composer {...composer} bottomInset={insets.bottom} />;
  const backToSessions = (
    <Button
      label={m.mobile_session_back_to_sessions({}, { locale })}
      variant="secondary"
      onPress={onBack}
    />
  );
  switch (state.status) {
    case "loading":
      return <TranscriptSkeleton />;
    case "unreachable":
      return (
        <Message
          icon={CloudOff}
          title={m.mobile_session_unreachable_title({}, { locale })}
          description={m.mobile_session_unreachable_body({ computer: computerName }, { locale })}
          action={
            <Button
              label={m.mobile_session_try_again({}, { locale })}
              variant="secondary"
              loading={retrying}
              onPress={onRetry}
            />
          }
        />
      );
    case "moved":
      return (
        <Message
          icon={MoveRight}
          title={
            state.computerName
              ? m.mobile_session_moved({ computer: state.computerName }, { locale })
              : m.mobile_session_moved_unnamed({}, { locale })
          }
          action={backToSessions}
        />
      );
    case "gone":
      return (
        <Message
          icon={MessageSquareOff}
          title={m.mobile_session_gone({}, { locale })}
          action={backToSessions}
        />
      );
    case "ready":
      return (
        <KeyboardAvoidingView
          behavior="padding"
          automaticOffset
          // The composer already keeps the space of the home indicator.
          keyboardVerticalOffset={-insets.bottom}
          style={{ flex: 1 }}
        >
          <View className="flex-1 bg-background">
            {state.connection === "reconnecting" && <ReconnectingLine />}
            {props.renderTranscript({
              session: props.session,
              origin: props.origin,
              outgoing: state.outgoing,
              working: state.working,
              loadingOlder: state.loadingOlder,
              onStartReached: props.onLoadOlder,
              onRetryPrompt: props.onRetryPrompt,
              loadAttachment: props.loadAttachment,
              onQuote: props.onQuote,
              onFork: props.onFork,
              forkDisabled: props.forkDisabled,
              onOpenChanges: props.onOpenChanges,
              onOpenTalk: props.onOpenTalk,
            })}
          </View>
          {props.passwords}
          {asks ? (
            <InteractionSlot {...asks} bottomInset={insets.bottom}>
              {field}
            </InteractionSlot>
          ) : (
            field
          )}
        </KeyboardAvoidingView>
      );
  }
}

function Message({
  action,
  ...text
}: {
  icon: typeof CloudOff;
  title: string;
  description?: string;
  action: ReactNode;
}) {
  return (
    <View className="flex-1 bg-background">
      <EmptyState {...text} className="flex-1" actions={action} />
    </View>
  );
}

function ReconnectingLine() {
  const locale = useLocale();
  const spinner = useThemeColor("muted-foreground");
  const spoken = m.mobile_session_reconnecting_spoken({}, { locale });
  useAnnouncement(spoken);
  return (
    <View
      className="flex-row items-center justify-center gap-2 border-b border-line-soft bg-surface-2 py-2"
      accessible
      accessibilityLiveRegion="polite"
      accessibilityLabel={spoken}
    >
      <ActivityIndicator size="small" color={spinner} />
      <Text variant="meta" tone="muted" weight="medium">
        {m.mobile_session_reconnecting({}, { locale })}
      </Text>
    </View>
  );
}

/** The shape of a transcript: a prompt on the right, then an answer. */
function TranscriptSkeleton() {
  const locale = useLocale();
  return (
    <View
      className="flex-1 justify-end gap-6 bg-background px-4 pb-10"
      accessible
      accessibilityLabel={m.mobile_session_loading({}, { locale })}
      accessibilityState={{ busy: true }}
    >
      <View className="items-end">
        <Skeleton className="h-11 w-56 rounded-xl" />
      </View>
      <View className="gap-2.5">
        <Skeleton className="h-4 w-11/12" />
        <Skeleton className="h-4 w-4/5" />
        <Skeleton className="h-4 w-3/5" />
      </View>
      <View className="items-end">
        <Skeleton className="h-11 w-40 rounded-xl" />
      </View>
      <View className="gap-2.5">
        <Skeleton className="h-4 w-full" />
        <Skeleton className="h-4 w-2/3" />
      </View>
    </View>
  );
}
