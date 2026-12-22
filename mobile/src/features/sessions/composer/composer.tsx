import type { PromptSendMode } from "@compozy/client-core";
import * as m from "@compozy/i18n/messages/mobile_composer";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { ScrollView, TextInput, View } from "react-native";

import type { RuntimeIdentity } from "@/data/session-runtime";
import { haptic } from "@/lib/haptics";
import { useThemeColor } from "@/theme/use-theme-color";

import { ComposerImageChip } from "./composer-image-chip";
import type { ComposerNotice } from "./composer-notice";
import { ComposerEditing, ComposerQuote } from "./composer-quote";
import { ComposerStatus } from "./composer-status";
import type { ComposerImage } from "./composer-store";
import { AttachMenu, ContextPercent, StopButton, type ImageSource } from "./composer-toolbar";
import type { QueueAction, QueuedPrompt } from "./queued-prompts";
import { RuntimeChip } from "./runtime-chip";
import { SendButton } from "./send-button";
import type { SendFeedback } from "./send-feedback";
import { SendModeMenu } from "./send-mode-menu";
import { openCommands, type SlashCommand } from "./slash-commands";
import { SlashMenu } from "./slash-menu";

export type { ImageSource };

export interface ComposerProps {
  text: string;
  /** A part of the transcript that goes with the message. */
  quote?: string | null;
  images: readonly ComposerImage[];
  /** What went wrong with the last image, or why the camera did not open. */
  notice?: ComposerNotice | null;
  /** What the computer did with the last message. */
  feedback?: SendFeedback | null;
  /** Messages that wait for the running turn. */
  queued?: readonly QueuedPrompt[];
  /** A turn runs, so a queued message can join it. */
  canSteer?: boolean;
  /** The field has a queued message. "Send" saves it. */
  editing?: boolean;
  canSend: boolean;
  /** A turn is in progress. Without one, "Stop" is absent (US-015.EC-1). */
  turnRunning: boolean;
  stopping?: boolean;
  /** Start of the running turn. Null when the computer did not report it. */
  workingSince?: string | null;
  /** The ways to send while a turn runs. A long press on "Send" opens them. */
  sendChoices?: readonly PromptSendMode[];
  /** The commands of the session's agent. */
  commands?: readonly SlashCommand[];
  /** What runs the next message. Null while the session does not name it. */
  runtime?: RuntimeIdentity | null;
  /** How full the agent's context is. Null without a report. */
  contextPercent?: number | null;
  /** Space of the home indicator below the field. */
  bottomInset?: number;
  onChangeText(text: string): void;
  onPickCommand(command: SlashCommand): void;
  /** Opens the runtime sheet. Absent while the computer does not answer. */
  onOpenRuntime?: () => void;
  onQueueAction(action: QueueAction, prompt: QueuedPrompt): void;
  /** Ends the edit of a queued message without a change. */
  onCancelEdit(): void;
  onRemoveQuote(): void;
  onAttach(source: ImageSource): void;
  onRemoveImage(id: string): void;
  onRetryImage(id: string): void;
  /** Without a mode, the computer's default decides what a busy session does. */
  onSend(mode?: PromptSendMode): void;
  onStop(): void;
}

/** The message field with what waits above it, and the controls of the session's turn below it. */
export function Composer({
  text,
  quote = null,
  images,
  notice = null,
  feedback = null,
  queued = [],
  canSteer = false,
  editing = false,
  canSend,
  turnRunning,
  stopping = false,
  workingSince = null,
  sendChoices = [],
  commands = [],
  runtime = null,
  contextPercent = null,
  bottomInset = 0,
  onChangeText,
  onPickCommand,
  onOpenRuntime,
  onQueueAction,
  onCancelEdit,
  onRemoveQuote,
  onAttach,
  onRemoveImage,
  onRetryImage,
  onSend,
  onStop,
}: ComposerProps) {
  const locale = useLocale();
  const placeholder = useThemeColor("muted-foreground");
  const cursor = useThemeColor("brand");
  // The text that the user chooses a send mode for. Another text closes the choices.
  const [choosingFor, setChoosingFor] = useState<string | null>(null);
  const choosing = choosingFor === text && canSend && sendChoices.length > 0;
  const matches = openCommands(commands, text);

  if (choosingFor !== null && !choosing) setChoosingFor(null);

  const send = (mode?: PromptSendMode) => {
    setChoosingFor(null);
    onSend(mode);
  };

  return (
    <View className="gap-2 bg-background px-3 pt-2" style={{ paddingBottom: bottomInset + 8 }}>
      <ComposerStatus
        turnRunning={turnRunning}
        stopping={stopping}
        workingSince={workingSince}
        queued={queued}
        canSteer={canSteer}
        onQueueAction={onQueueAction}
        feedback={feedback}
        notice={notice}
      />
      {choosing && (
        <SendModeMenu
          choices={sendChoices}
          onChoose={mode => {
            haptic("selection");
            send(mode);
          }}
        />
      )}
      {!choosing && matches.length > 0 && <SlashMenu commands={matches} onPick={onPickCommand} />}
      <View className="rounded-composer border border-line bg-card shadow-card">
        {editing && <ComposerEditing onCancel={onCancelEdit} />}
        {!editing && quote && <ComposerQuote text={quote} onRemove={onRemoveQuote} />}
        {!editing && images.length > 0 && (
          <ScrollView
            horizontal
            showsHorizontalScrollIndicator={false}
            keyboardShouldPersistTaps="handled"
            contentContainerClassName="gap-3 px-3 pt-2"
          >
            {images.map(image => (
              <ComposerImageChip
                key={image.id}
                image={image}
                onRemove={() => onRemoveImage(image.id)}
                onRetry={() => onRetryImage(image.id)}
              />
            ))}
          </ScrollView>
        )}
        <TextInput
          className="max-h-48 min-h-11 px-3.5 pb-1.5 pt-3 font-sans text-body text-foreground"
          value={text}
          onChangeText={onChangeText}
          multiline
          placeholder={
            commands.length > 0
              ? m.mobile_composer_message_or_command({}, { locale })
              : m.mobile_composer_message({}, { locale })
          }
          placeholderTextColor={placeholder}
          selectionColor={cursor}
          accessibilityLabel={m.mobile_composer_message({}, { locale })}
          textAlignVertical="top"
        />
        <View className="flex-row items-center px-1 pb-1">
          {editing ? <View className="w-2.5" /> : <AttachMenu onAttach={onAttach} />}
          <View className="flex-1 flex-row items-center gap-2">
            <RuntimeChip runtime={runtime} onPress={onOpenRuntime} />
            {contextPercent !== null && <ContextPercent percent={contextPercent} />}
          </View>
          {turnRunning && <StopButton stopping={stopping} onStop={onStop} />}
          <SendButton
            enabled={canSend}
            saves={editing}
            choices={sendChoices}
            choosing={choosing}
            onSend={send}
            onOpenChoices={() => {
              if (choosing) return;
              haptic("selection");
              setChoosingFor(text);
            }}
            onCloseChoices={() => setChoosingFor(null)}
          />
        </View>
      </View>
    </View>
  );
}
