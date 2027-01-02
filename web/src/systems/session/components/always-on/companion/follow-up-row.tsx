import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  HelpTip,
  MetaLine,
} from "@compozy/ui";
import { CheckCircle2, Ellipsis, MessageSquare, Paperclip } from "@compozy/ui/icons";
import { useState } from "react";
import { followUpExpectation, isWait } from "../../../lib/companion-follow-up-answer";
import {
  followUpDate,
  type CompanionFollowUps,
  type FollowUpItem,
} from "../../../lib/companion-follow-ups";
import { ProposalSnoozeMenu } from "../proposal-snooze-menu";
import { SessionTurnLink } from "../session-turn-link";
import { CompanionFollowUpDialog } from "./companion-follow-up-dialog";
import { FollowUpAnswer, FollowUpCheck } from "./follow-up-answer";

interface RowProps {
  item: FollowUpItem;
  followUps: CompanionFollowUps;
}

const WAIT = {
  approval: {
    icon: CheckCircle2,
    label: m.session_background_follow_approval,
    from: m.session_background_follow_approval_from,
  },
  reply: {
    icon: MessageSquare,
    label: m.session_background_follow_answer,
    from: m.session_background_follow_answer_from,
  },
  item: {
    icon: Paperclip,
    label: m.session_background_follow_file,
    from: m.session_background_follow_file_from,
  },
};

/** A wait says what closes it. A commitment of the person names only who it is for. */
function personLine(item: FollowUpItem, locale: Locale): string | undefined {
  if (!isWait(item)) return item.person;
  const wait = WAIT[followUpExpectation(item)];
  return item.person ? wait.from({ person: item.person }, { locale }) : wait.label({}, { locale });
}

function FollowUpMenu({ item, followUps }: RowProps) {
  const locale = useLocale();
  const [changing, setChanging] = useState(false);
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              size="icon-xs"
              variant="quiet"
              disabled={followUps.busy}
              aria-label={m.session_background_follow_options({ title: item.title }, { locale })}
            />
          }
        >
          <Ellipsis className="size-3.5" aria-hidden="true" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onClick={() => setChanging(true)}>
            {m.session_background_follow_change({}, { locale })}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {changing && (
        <CompanionFollowUpDialog
          followUps={followUps}
          item={item}
          onClose={() => setChanging(false)}
        />
      )}
    </>
  );
}

function FollowUpActions({ item, followUps }: RowProps) {
  const locale = useLocale();
  const change = (state: string, snoozed_until?: string) =>
    void followUps.onAction({
      type: "update",
      id: item.id,
      body: snoozed_until ? { state, snoozed_until } : { state },
    });
  return (
    <div className="flex flex-wrap items-center gap-1">
      <Button
        disabled={followUps.busy}
        size="xs"
        variant="secondary"
        onClick={() => change("done")}
      >
        {followUpExpectation(item) === "approval"
          ? m.session_background_follow_approve({}, { locale })
          : m.session_background_follow_done({}, { locale })}
      </Button>
      <ProposalSnoozeMenu
        followUp
        proposalTitle={item.title}
        disabled={followUps.busy}
        onSnooze={until => change("snoozed", until)}
      />
      <Button
        aria-label={m.session_background_dismiss_title({ title: item.title }, { locale })}
        disabled={followUps.busy}
        size="xs"
        variant="quiet"
        onClick={() => change("dismissed")}
      >
        {m.session_background_dismiss({}, { locale })}
      </Button>
    </div>
  );
}

function FollowUpMeta({ item, followUps }: RowProps) {
  const locale = useLocale();
  const person = personLine(item, locale);
  return (
    <MetaLine className="text-muted-foreground">
      {person && <MetaLine.Item>{person}</MetaLine.Item>}
      {item.due_at && (
        <MetaLine.Item>
          <time dateTime={item.due_at}>
            {followUpDate(item.due_at, locale, item.due_date_only, item.timezone)}
          </time>
        </MetaLine.Item>
      )}
      {item.subject && item.title !== item.subject && <MetaLine.Item>{item.subject}</MetaLine.Item>}
      {item.source_session_id && (
        <MetaLine.Item>
          <SessionTurnLink
            computer={followUps.remoteComputer}
            onOpen={followUps.onOpenMessage}
            sessionId={item.source_session_id}
            turnId={item.source_turn_id}
          >
            {m.session_background_follow_message({}, { locale })}
          </SessionTurnLink>
        </MetaLine.Item>
      )}
    </MetaLine>
  );
}

export function FollowUpRow({ item, followUps }: RowProps) {
  const locale = useLocale();
  const Icon = isWait(item) ? WAIT[followUpExpectation(item)].icon : null;
  return (
    <article
      aria-label={item.title}
      data-testid={`companion-follow-up-${item.id}`}
      className="flex min-w-0 gap-2.5 text-small-body wrap-anywhere"
    >
      {Icon && (
        <span className="flex h-lh w-4 shrink-0 items-center justify-center">
          <Icon aria-hidden="true" className="size-3.5 text-subtle" />
        </span>
      )}
      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
        <div className="flex items-start justify-between gap-2">
          <div className="flex min-w-0 items-start gap-1">
            <span className="min-w-0 font-medium text-pretty text-fg">{item.title}</span>
            {item.quote && (
              <HelpTip label={m.session_background_follow_quote({ title: item.title }, { locale })}>
                {item.quote}
              </HelpTip>
            )}
          </div>
          {!followUps.readOnly && <FollowUpMenu item={item} followUps={followUps} />}
        </div>
        <FollowUpMeta item={item} followUps={followUps} />
        {item.state === "snoozed" && item.snoozed_until && (
          <p className="text-muted-foreground">
            {m.session_background_follow_snoozed(
              { date: followUpDate(item.snoozed_until, locale) },
              { locale }
            )}
          </p>
        )}
        <FollowUpAnswer item={item} followUps={followUps} />
        <FollowUpCheck item={item} followUps={followUps} />
        {!followUps.readOnly && <FollowUpActions item={item} followUps={followUps} />}
      </div>
    </article>
  );
}
