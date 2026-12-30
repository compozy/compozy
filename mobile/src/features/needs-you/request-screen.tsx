import * as m from "@compozy/i18n/messages/mobile_needs_you";
import { useLocale } from "@compozy/i18n/react";
import CircleAlert from "lucide-react-native/icons/circle-alert";
import CloudOff from "lucide-react-native/icons/cloud-off";

import { Button, EmptyState } from "@/components/ui";

import { HeldActionCard } from "./held-action-card";
import { presentOutcome } from "./interaction-copy";
import { RequestScroll, SkeletonCard } from "./needs-you-list";
import type { NeedsYouEntry, QuestionAnswer, RequestLookup } from "./needs-you-store";
import { RequestCard } from "./request-card";

export interface RequestScreenProps {
  lookup: RequestLookup;
  startEditing?: boolean;
  now?: Date;
  onRetry?(): void;
  onDecide?(entry: NeedsYouEntry, decision: string): void;
  onAnswer?(entry: NeedsYouEntry, answer: QuestionAnswer): void;
  onDraft?(entry: NeedsYouEntry, text: NeedsYouEntry["draft"]): void;
  onOpenSession?(entry: NeedsYouEntry): void;
}

/**
 * One request by its ID, for a notification or a link. The request can be old, so the screen also
 * says who answered it or that it is gone (US-018.EC-1).
 */
export function RequestScreen(props: RequestScreenProps) {
  if (props.lookup.status === "found" && props.lookup.entry.held) {
    const { entry } = props.lookup;
    return (
      <HeldActionCard
        key={entry.item.key}
        screen
        entry={entry}
        action={props.lookup.entry.held}
        now={props.now}
        startEditing={props.startEditing}
        onOpenSession={props.onOpenSession && (() => props.onOpenSession?.(entry))}
      />
    );
  }
  return (
    <RequestScroll>
      <RequestBody {...props} />
    </RequestScroll>
  );
}

function RequestBody({
  lookup,
  now,
  onRetry,
  onDecide,
  onAnswer,
  onDraft,
  onOpenSession,
}: RequestScreenProps) {
  const locale = useLocale();
  if (lookup.status === "loading") return <SkeletonCard />;

  if (lookup.status === "rule-changed") {
    return (
      <EmptyState
        icon={CircleAlert}
        title={m.mobile_needs_you_held_changed({}, { locale })}
        className="flex-1"
      />
    );
  }

  if (lookup.status === "unreachable") {
    return (
      <EmptyState
        icon={CloudOff}
        title={m.mobile_needs_you_request_load_failed({}, { locale })}
        description={m.mobile_needs_you_request_load_failed_text({}, { locale })}
        className="flex-1"
        actions={
          onRetry && (
            <Button
              label={m.mobile_needs_you_try_again({}, { locale })}
              variant="secondary"
              onPress={onRetry}
            />
          )
        }
      />
    );
  }

  if (lookup.status === "outcome") {
    const { icon, title, detail } = presentOutcome(
      lookup.state,
      { question: lookup.question },
      locale
    );
    return (
      <EmptyState icon={icon} title={title} description={detail ?? undefined} className="flex-1" />
    );
  }

  const { entry } = lookup;
  return (
    <RequestCard
      entry={entry}
      now={now}
      onDecide={onDecide && (decision => onDecide(entry, decision))}
      onAnswer={onAnswer && (answer => onAnswer(entry, answer))}
      onDraft={onDraft && (text => onDraft(entry, text))}
      onOpenSession={onOpenSession && (() => onOpenSession(entry))}
    />
  );
}
