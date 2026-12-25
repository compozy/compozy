import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/swarm_conversation";
import { useLocale } from "@compozy/i18n/react";
import { Button, cn, Spinner, Textarea } from "@compozy/ui";
import { ArrowUp, AtSign, PauseCircle, Users } from "@compozy/ui/icons";
import { useEffect, useId, useRef } from "react";

import { useTeamComposer } from "../../../hooks/use-team-composer";
import { useTeamDraft } from "../../../hooks/use-team-draft";
import { memberOf } from "../../../lib/team-run/identity";
import type { TeamFocus, TeamRun } from "../../../lib/team-run/types";
import type { PanelBlock } from "../../../types";
import { PanelActionNote } from "../../blocks/panel-action-button";
import { GroupMark } from "../parts/group-mark";
import { MemberMark } from "../parts/member-mark";

/** The mention that reaches every member and the lead. */
const ALL = "all";

function membersText(count: number, locale: Locale): string {
  return count === 1
    ? m.swarm_conversation_group_member({}, { locale })
    : m.swarm_conversation_group_members({ count: count.toLocaleString(locale) }, { locale });
}

/** Who the name reaches: one member with its task, a group with its size, or everybody. */
function MentionFace({ name, run }: { name: string; run: TeamRun }) {
  const locale = useLocale();
  const member = memberOf(run, name);
  const group = run.groups.find(({ id, title }) => id === name || title === name);
  let mark = <Users aria-hidden="true" className="size-4.5 p-0.5 text-muted-foreground" />;
  let detail: string | undefined;
  if (member) {
    mark = <MemberMark name={name} provider={member.provider} size={18} />;
    detail = member.task;
  } else if (group) {
    mark = <GroupMark groupId={group.id} run={run} />;
    detail = membersText(run.members.filter(({ groupId }) => groupId === group.id).length, locale);
  } else if (name === ALL) {
    detail = m.swarm_conversation_mention_all({}, { locale });
  }
  return (
    <>
      <span className="grid size-5 shrink-0 place-items-center">{mark}</span>
      <span className="max-w-44 shrink-0 truncate font-medium">@{name}</span>
      <span className="ml-auto min-w-0 truncate text-meta text-subtle">{detail}</span>
    </>
  );
}

interface MentionListProps {
  id: string;
  names: readonly string[];
  active: number;
  run: TeamRun;
  onActive: (index: number) => void;
  onPick: (name: string) => void;
}

function MentionList({ id, names, active, run, onActive, onPick }: MentionListProps) {
  const locale = useLocale();
  const listRef = useRef<HTMLDivElement>(null);
  const pointedRef = useRef(false);

  // The keyboard can reach a hidden name. The pointer is already on its name, and a scroll would
  // put another name there.
  useEffect(() => {
    if (!pointedRef.current)
      listRef.current?.children[active]?.scrollIntoView({ block: "nearest" });
    pointedRef.current = false;
  }, [active]);

  return (
    <div
      aria-label={m.swarm_conversation_mention({}, { locale })}
      className="absolute right-3 bottom-full left-3 z-20 mb-1.5 flex max-h-68 flex-col overflow-y-auto rounded-lg bg-popover p-1 shadow-pop @min-[56rem]/team-panel:right-auto @min-[56rem]/team-panel:left-6 @min-[56rem]/team-panel:w-[28rem]"
      id={id}
      ref={listRef}
      role="listbox"
    >
      {names.map((name, index) => (
        <button
          aria-selected={index === active}
          className={cn(
            "flex min-h-8 w-full min-w-0 shrink-0 items-center gap-2 rounded-md px-2 py-1 text-left text-small-body outline-none",
            index === active ? "bg-selected text-fg-strong" : "text-fg hover:bg-hover"
          )}
          id={`${id}-${index}`}
          key={name}
          onClick={() => onPick(name)}
          onMouseDown={event => event.preventDefault()}
          onMouseEnter={() => {
            pointedRef.current = index !== active;
            onActive(index);
          }}
          role="option"
          tabIndex={-1}
          type="button"
        >
          <MentionFace name={name} run={run} />
        </button>
      ))}
    </div>
  );
}

function PausedLine({ text }: { text: string }) {
  return (
    <p className="m-0 flex items-start gap-1.5 text-meta text-muted-foreground" role="status">
      <PauseCircle aria-hidden="true" className="mt-px size-3.5 shrink-0 text-subtle" />
      {text}
    </p>
  );
}

export interface ConversationComposerProps {
  run: TeamRun;
  block: PanelBlock;
  /** Another surface asked to write to a member or a group. */
  request?: Extract<TeamFocus, { tab: "messages" }>;
  onSent: () => void;
}

/** Writes to the team. Without a name, the lead gets the message. */
export function ConversationComposer({ run, block, request, onSent }: ConversationComposerProps) {
  const locale = useLocale();
  const listId = useId();
  const inputRef = useRef<HTMLTextAreaElement>(null);
  const composer = useTeamComposer({
    block,
    draft: useTeamDraft({ swarmId: run.id, initial: block.text ?? "", request }),
    takesFocus: request?.to !== undefined,
    inputRef,
    onSent,
  });
  const { names, active, disabled, sending, notes } = composer;
  const open = names.length > 0;
  const label = m.swarm_conversation_write({}, { locale });
  const paused =
    run.state === "paused" ? m.swarm_conversation_paused({}, { locale }) : (block.hint ?? "");
  return (
    <div
      className="relative flex shrink-0 flex-col gap-1.5 border-t border-line-soft px-3 py-2.5 wrap-anywhere @min-[56rem]/team-panel:px-6"
      data-testid="team-composer"
    >
      {paused ? <PausedLine text={paused} /> : null}
      {open ? (
        <MentionList
          active={active}
          id={listId}
          names={names}
          onActive={composer.setActive}
          onPick={composer.pick}
          run={run}
        />
      ) : null}
      <div
        className={cn(
          "flex flex-col gap-1 rounded-lg border border-line bg-card px-2.5 py-1.5 focus-within:border-line-focus",
          disabled && "opacity-60"
        )}
      >
        <Textarea
          aria-activedescendant={open ? `${listId}-${active}` : undefined}
          aria-autocomplete="list"
          aria-controls={open ? listId : undefined}
          aria-label={label}
          className="max-h-32 min-h-6 w-full resize-none border-0 bg-transparent p-0 py-0.5 text-small-body shadow-none focus-visible:shadow-none"
          disabled={disabled}
          onChange={event => composer.setDraft(event.target.value)}
          onKeyDown={composer.onKeyDown}
          placeholder={label}
          ref={inputRef}
          rows={1}
          value={composer.draft}
        />
        <div className="flex items-center gap-1.5">
          {composer.canMention ? (
            <Button
              aria-label={m.swarm_conversation_mention({}, { locale })}
              className="-ml-1"
              disabled={disabled}
              onClick={composer.mention}
              size="icon-xs"
              type="button"
              variant="quiet"
            >
              <AtSign aria-hidden="true" className="size-3.5" />
            </Button>
          ) : null}
          <span className="min-w-0 truncate text-micro text-subtle">
            {m.swarm_conversation_keys({}, { locale })}
          </span>
          <Button
            aria-busy={sending || undefined}
            aria-label={m.swarm_conversation_send({}, { locale })}
            className="ml-auto"
            disabled={!composer.canSend}
            onClick={composer.send}
            size="icon-xs"
            type="button"
            variant="primary"
          >
            {sending ? (
              <Spinner aria-hidden="true" className="size-3.5" />
            ) : (
              <ArrowUp aria-hidden="true" className="size-3.5" />
            )}
          </Button>
        </div>
      </div>
      {notes.length > 0 ? (
        <p className="m-0 text-meta text-muted-foreground" role="status">
          {notes.join(" · ")}
        </p>
      ) : null}
      {block.submit ? <PanelActionNote actionId={block.submit.action.id} /> : null}
    </div>
  );
}
