import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
/** One place an agent works: what it's doing there right now, with pause and resume at hand. */
import { Archive, MessagesSquare, MoreHorizontal, Pause, Play } from "@compozy/ui/icons";
import { useId, useState, type ComponentProps } from "react";

import {
  Button,
  ConfirmDialog,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  StatusDot,
  Surface,
  Switch,
  cn,
  useRelativeTick,
} from "@compozy/ui";

import { LazyHeldAgentDialog } from "@/systems/session/components/agent-move/agent-move-on-demand";

import { agentInstanceMoving } from "../../lib/agent-instance";
import { agentCanResume, agentPlaceStatus, agentPlaceTimes } from "../../lib/agent-profile";
import { AGENT_STATE_DOT, type AgentTeamPlace } from "../../lib/agent-team";
import { AgentProjectMark } from "../agent-add-pickers";

/** The move of a copy that has no main session to open. */
export type AgentPlaceHeld = ComponentProps<typeof LazyHeldAgentDialog>;

export interface AgentPlaceActions {
  onOpen: (place: AgentTeamPlace) => void;
  /** The place whose move **Open** shows. */
  held?: AgentPlaceHeld | null;
  onToggle: (place: AgentTeamPlace) => void;
  onArchive: (place: AgentTeamPlace) => void;
  /** One field per PATCH: only `skill_auto_approve`. */
  onSkillAutoApprove: (place: AgentTeamPlace, enabled: boolean) => void;
  /** The instances whose auto-approve changes are saving. */
  savingSkillAutoApprove?: readonly string[];
}

/** The quiet overflow on a place: removing the agent from it. */
export function AgentPlaceMenu({ label, onRemove }: { label: string; onRemove: () => void }) {
  const locale = useLocale();

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={m.agent_more_for_label({ label }, { locale })}
        render={<Button size="icon-sm" type="button" variant="quiet" />}
      >
        <MoreHorizontal aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onClick={onRemove}>
          <Archive aria-hidden="true" />
          {m.agent_remove_from({}, { locale })}
          {label}…
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** Operator-only switch: this place's eligible skill lessons install without review. */
export function AgentPlaceSkillAutoApprove({
  place,
  saving,
  onChange,
}: {
  place: AgentTeamPlace;
  saving: boolean;
  onChange: (enabled: boolean) => void;
}) {
  const locale = useLocale();

  const labelId = useId();
  return (
    <div className="flex items-center justify-between gap-3 text-small-body text-fg">
      <span id={labelId}>{m.agent_auto_approve_skills({}, { locale })}</span>
      <Switch
        aria-labelledby={labelId}
        checked={place.instance.skill_auto_approve ?? false}
        data-testid={`agent-place-auto-approve-${place.scope}`}
        disabled={saving}
        onCheckedChange={onChange}
        size="sm"
      />
    </div>
  );
}

/** The dialog of `held`. The page shows it one time, and not each card. */
export function AgentPlaceMove({ held }: Pick<AgentPlaceActions, "held">) {
  return held ? <LazyHeldAgentDialog {...held} /> : null;
}

export function AgentPlaceCard({
  place,
  onOpen,
  onToggle,
  onArchive,
  onSkillAutoApprove,
  savingSkillAutoApprove,
}: AgentPlaceActions & { place: AgentTeamPlace }) {
  const locale = useLocale();

  const [archiving, setArchiving] = useState(false);
  const now = useRelativeTick(place.instance.last_wake_at);
  const paused = place.instance.state === "paused";
  const moving = agentInstanceMoving(place.instance);
  const resumable = agentCanResume(place.pauseReason);
  const live = !paused && (place.state === "working" || place.state === "needs-you");
  const { label } = place;
  const dot = AGENT_STATE_DOT[place.state];
  return (
    <Surface
      className={cn(
        "flex min-w-0 flex-col gap-3",
        place.state === "needs-you" && "shadow-inset-strong"
      )}
      data-testid={`agent-place-${place.scope}`}
      render={<article />}
    >
      <div className="flex min-w-0 items-center gap-2.5">
        <AgentProjectMark name={label} />
        <h3 className="min-w-0 flex-1 truncate text-item-title font-medium text-fg-strong">
          {label}
        </h3>
        <Button
          aria-label={m.agent_open_the_session_in_label({ label }, { locale })}
          onClick={() => onOpen(place)}
          size="icon-sm"
          type="button"
          variant="quiet"
        >
          <MessagesSquare aria-hidden="true" />
        </Button>
        {moving ? null : <AgentPlaceMenu label={label} onRemove={() => setArchiving(true)} />}
      </div>
      <div className="flex flex-col gap-1">
        <p
          className={cn(
            "flex items-start gap-2 text-small-body",
            live ? "text-fg" : "text-muted-foreground"
          )}
        >
          {dot ? <StatusDot className="mt-1.25 shrink-0" size="sm" tone={dot} /> : null}
          <span className="min-w-0">{agentPlaceStatus(place, locale)}</span>
        </p>
        <p className="pl-3.5 text-eyebrow text-subtle">{agentPlaceTimes(place, now, locale)}</p>
      </div>
      <AgentPlaceSkillAutoApprove
        onChange={enabled => onSkillAutoApprove(place, enabled)}
        place={place}
        saving={moving || (savingSkillAutoApprove?.includes(place.instance.id) ?? false)}
      />
      <div className="mt-auto flex min-h-7 items-end justify-end gap-3">
        {paused ? (
          resumable ? (
            <Button onClick={() => onToggle(place)} size="sm" type="button" variant="secondary">
              <Play aria-hidden="true" />
              {m.agent_resume({}, { locale })}
            </Button>
          ) : (
            <span className="text-eyebrow text-subtle">{m.agent_cant_resume({}, { locale })}</span>
          )
        ) : (
          <Button onClick={() => onToggle(place)} size="sm" type="button" variant="quiet">
            <Pause aria-hidden="true" />
            {m.agent_pause({}, { locale })}
          </Button>
        )}
      </div>
      <ConfirmDialog
        cancelLabel={m.agent_keep({}, { locale })}
        confirmLabel={m.agent_remove({}, { locale })}
        description={m.agent_it_stops_working_here_its_sessions_and_what({}, { locale })}
        onConfirm={() => {
          setArchiving(false);
          onArchive(place);
        }}
        onOpenChange={setArchiving}
        open={archiving}
        title={m.agent_remove_from_label({ label }, { locale })}
      />
    </Surface>
  );
}
