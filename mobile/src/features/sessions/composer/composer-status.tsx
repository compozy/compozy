import * as m from "@compozy/i18n/messages/mobile_composer";
import { useLocale } from "@compozy/i18n/react";
import ListPlus from "lucide-react-native/icons/list-plus";
import { useState } from "react";
import { Pressable, View } from "react-native";

import { Button, Elapsed, Icon, Text, useAnnouncement } from "@/components/ui";
import { composerNoticeText, type ComposerNotice } from "./composer-notice";
import { QueuedMessages } from "./queued-messages";
import type { QueueAction, QueuedPrompt } from "./queued-prompts";
import { sendFeedbackText, type SendFeedback } from "./send-feedback";

export interface ComposerStatusProps {
  computerName?: string;
  onRestoreDraft?: () => void;
  turnRunning: boolean;
  stopping: boolean;
  workingSince: string | null;
  queued: readonly QueuedPrompt[];
  /** A turn runs, so a queued message can join it. */
  canSteer: boolean;
  feedback: SendFeedback | null;
  notice: ComposerNotice | null;
  onQueueAction(action: QueueAction, prompt: QueuedPrompt): void;
}

/** Everything that the user must know about the turn and the last message, above the field. */
export function ComposerStatus({
  computerName,
  onRestoreDraft,
  turnRunning,
  stopping,
  workingSince,
  queued,
  canSteer,
  feedback,
  notice,
  onQueueAction,
}: ComposerStatusProps) {
  const locale = useLocale();
  const [open, setOpen] = useState(true);
  const waiting = queued.length > 0;
  const outcome = feedback && sendFeedbackText(feedback, locale, computerName);
  const problem = notice && composerNoticeText(notice, locale);
  useAnnouncement(outcome && `${outcome.lead}. ${outcome.rest}`);
  useAnnouncement(problem);
  return (
    <>
      {onRestoreDraft && (
        <Button
          label={m.mobile_composer_restore_previous_draft({}, { locale })}
          variant="ghost"
          size="sm"
          onPress={onRestoreDraft}
        />
      )}
      {(turnRunning || waiting) && (
        <View className="min-h-8 flex-row items-center justify-between gap-3 px-1.5">
          <View className="shrink" accessible={turnRunning}>
            {turnRunning && <WorkingText stopping={stopping} since={workingSince} />}
          </View>
          {waiting && (
            <QueueToggle count={queued.length} open={open} onPress={() => setOpen(!open)} />
          )}
        </View>
      )}
      {waiting && open && (
        <QueuedMessages queued={queued} canSteer={canSteer} onAction={onQueueAction} />
      )}
      {feedback && outcome && <SendOutcome refused={feedback.kind === "refused"} {...outcome} />}
      {problem && (
        <Text
          variant="meta"
          tone="destructive"
          accessibilityLiveRegion="polite"
          accessibilityRole="alert"
          className="px-1.5"
        >
          {problem}
        </Text>
      )}
    </>
  );
}

function QueueToggle({ count, open, onPress }: { count: number; open: boolean; onPress(): void }) {
  const locale = useLocale();
  const text = m.mobile_composer_queued_count({ count }, { locale });
  return (
    <Pressable
      className="min-h-8 flex-row items-center gap-1.5 active:opacity-60"
      hitSlop={8}
      accessibilityRole="button"
      accessibilityLabel={text}
      accessibilityState={{ expanded: open }}
      onPress={onPress}
    >
      <Icon icon={ListPlus} size={15} color="muted-foreground" />
      <Text variant="meta" tone="muted" numberOfLines={1}>
        {text}
      </Text>
    </Pressable>
  );
}

function SendOutcome({ refused, lead, rest }: { refused: boolean; lead: string; rest: string }) {
  return (
    <Text
      variant="meta"
      tone={refused ? "destructive" : "muted"}
      accessibilityLiveRegion="polite"
      accessibilityRole={refused ? "alert" : undefined}
      className="px-1.5"
    >
      <Text variant="meta" weight="medium" tone={refused ? "destructive" : "default"}>
        {lead}
      </Text>
      {` · ${rest}`}
    </Text>
  );
}

function WorkingText({ stopping, since }: { stopping: boolean; since: string | null }) {
  const locale = useLocale();
  if (stopping || !since) {
    return (
      <Text variant="meta" tone="muted" numberOfLines={1}>
        {stopping
          ? m.mobile_composer_stopping({}, { locale })
          : m.mobile_composer_working({}, { locale })}
      </Text>
    );
  }
  return (
    <View className="flex-row items-center gap-1">
      <Text variant="meta" tone="muted" numberOfLines={1}>
        {m.mobile_composer_working_for({}, { locale })}
      </Text>
      <Elapsed since={since} variant="meta" tone="secondary" weight="medium" />
    </View>
  );
}
