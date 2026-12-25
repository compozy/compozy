import * as m from "@compozy/i18n/messages/mobile_composer";
import { useLocale } from "@compozy/i18n/react";
import ListPlus from "lucide-react-native/icons/list-plus";
import { useState } from "react";
import { Pressable, View } from "react-native";

import { Elapsed, Icon, Text, useAnnouncement } from "@/components/ui";
import { composerNoticeText, type ComposerNotice } from "./composer-notice";
import { QueuedMessages } from "./queued-messages";
import type { QueueAction, QueuedPrompt } from "./queued-prompts";
import { sendFeedbackText, type SendFeedback } from "./send-feedback";

export interface ComposerStatusProps {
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
  const waitingText = m.mobile_composer_queued_count({ count: queued.length }, { locale });
  const outcome = feedback && sendFeedbackText(feedback, locale);
  const problem = notice && composerNoticeText(notice, locale);
  useAnnouncement(outcome && `${outcome.lead}. ${outcome.rest}`);
  useAnnouncement(problem);
  return (
    <>
      {(turnRunning || waiting) && (
        <View className="min-h-8 flex-row items-center justify-between gap-3 px-1.5">
          <View className="shrink" accessible={turnRunning}>
            {turnRunning && <WorkingText stopping={stopping} since={workingSince} />}
          </View>
          {waiting && (
            <Pressable
              className="min-h-8 flex-row items-center gap-1.5 active:opacity-60"
              hitSlop={8}
              accessibilityRole="button"
              accessibilityLabel={waitingText}
              accessibilityState={{ expanded: open }}
              onPress={() => setOpen(!open)}
            >
              <Icon icon={ListPlus} size={15} color="muted-foreground" />
              <Text variant="meta" tone="muted" numberOfLines={1}>
                {waitingText}
              </Text>
            </Pressable>
          )}
        </View>
      )}
      {waiting && open && (
        <QueuedMessages queued={queued} canSteer={canSteer} onAction={onQueueAction} />
      )}
      {feedback && outcome && (
        <Text
          variant="meta"
          tone={feedback.kind === "refused" ? "destructive" : "muted"}
          accessibilityLiveRegion="polite"
          accessibilityRole={feedback.kind === "refused" ? "alert" : undefined}
          className="px-1.5"
        >
          <Text
            variant="meta"
            weight="medium"
            tone={feedback.kind === "refused" ? "destructive" : "default"}
          >
            {outcome.lead}
          </Text>
          {` · ${outcome.rest}`}
        </Text>
      )}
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
