import { MemberSeenSlot } from "./member-seen-slot";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import {
  Button,
  cn,
  ConfirmDialog,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Spinner,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import {
  Check,
  ChevronDown,
  MoreHorizontal,
  Pause,
  Play,
  SlidersHorizontal,
} from "@compozy/ui/icons";
import { useState } from "react";

import { usePanelActionStatus } from "../../hooks/use-panel-action-status";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { hasAttentionToMark } from "../../lib/team-run/member-facts";
import type { TeamControls, TeamRun } from "../../lib/team-run/types";
import type { PanelAction } from "../../types";
import { PanelActionNote } from "../blocks/panel-action-button";

const TITLE_CLASS = "min-w-0 truncate text-item-title font-medium text-fg-strong";

/** The title. It is a menu when the lead had other swarms. */
function TitleMenu({
  run,
  onSelectRun,
  defaultOpen,
}: {
  run: TeamRun;
  onSelectRun?: (id: string) => void;
  defaultOpen: boolean;
}) {
  const locale = useLocale();
  const earlier = run.earlier ?? [];
  if (earlier.length === 0 || !onSelectRun) {
    return (
      <h2 className={cn("m-0", TITLE_CLASS)} title={run.title}>
        {run.title}
      </h2>
    );
  }
  return (
    <h2 className="m-0 flex min-w-0">
      <DropdownMenu defaultOpen={defaultOpen}>
        <DropdownMenuTrigger
          aria-description={m.swarm_overview_open_earlier({}, { locale })}
          data-panel-history-trigger=""
          render={
            <Button
              className="-ml-2 min-w-0 shrink justify-start px-2"
              size="sm"
              title={run.title}
              type="button"
              variant="quiet"
            />
          }
        >
          <span className={TITLE_CLASS}>{run.title}</span>
          <ChevronDown aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="max-w-80">
          {earlier.map(item => (
            <DropdownMenuItem
              aria-current={item.id === run.id ? "true" : undefined}
              key={item.id}
              onClick={() => onSelectRun(item.id)}
            >
              <span className="min-w-0 flex-1 truncate" title={item.title}>
                {item.title}
              </span>
              {item.id === run.id ? <Check aria-hidden="true" className="size-3.5" /> : null}
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
    </h2>
  );
}

function PauseButton({ action, paused }: { action: PanelAction; paused: boolean }) {
  const locale = useLocale();
  const { runAction, actionsDisabled } = usePanelBlockHost();
  const status = usePanelActionStatus(action.id)?.status;
  const running = status === "running";
  const label = paused
    ? m.swarm_overview_resume_swarm({}, { locale })
    : m.swarm_overview_pause_swarm({}, { locale });
  const Icon = paused ? Play : Pause;
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-busy={running || undefined}
            aria-label={label}
            data-testid={`panel-action-${action.id}`}
            disabled={running || status === "denied" || actionsDisabled}
            onClick={() => void runAction(action)}
            size="icon-sm"
            type="button"
            variant="quiet"
          />
        }
      >
        {running ? <Spinner className="size-3.5" /> : <Icon aria-hidden="true" />}
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

interface MoreMenuProps {
  controls: TeamControls;
  onLimits?: () => void;
  onFinish: () => void;
}

function MoreMenu({ controls, onLimits, onFinish }: MoreMenuProps) {
  const locale = useLocale();
  const { runAction } = usePanelBlockHost();
  if (!onLimits && !controls.finish && controls.other.length === 0) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={m.swarm_overview_more_actions({}, { locale })}
        render={<Button size="icon-sm" type="button" variant="quiet" />}
      >
        <MoreHorizontal aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="min-w-48">
        {onLimits ? (
          <DropdownMenuItem onClick={onLimits}>
            <SlidersHorizontal aria-hidden="true" className="size-3.5" />
            {m.swarm_overview_limits({}, { locale })}
          </DropdownMenuItem>
        ) : null}
        {controls.other.map(action => (
          <DropdownMenuItem
            data-testid={`panel-action-${action.id}`}
            key={action.id}
            onClick={() => void runAction(action)}
          >
            {action.label}
          </DropdownMenuItem>
        ))}
        {controls.finish ? (
          <DropdownMenuItem onClick={onFinish}>
            <Check aria-hidden="true" className="size-3.5" />
            {m.swarm_overview_finish_swarm({}, { locale })}
          </DropdownMenuItem>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

interface FinishDialogProps {
  action: PanelAction;
  open: number;
  onClose: () => void;
}

/** Asks before the end. It needs no text: the program writes the summary and derives the outcome. */
function FinishDialog({ action, open, onClose }: FinishDialogProps) {
  const locale = useLocale();
  const { runAction } = usePanelBlockHost();
  const status = usePanelActionStatus(action.id);
  const effect = m.swarm_overview_finish_effect({}, { locale });
  const unfinished =
    open === 1
      ? m.swarm_overview_finish_open_one({}, { locale })
      : m.swarm_overview_finish_open({ count: open.toLocaleString(locale) }, { locale });
  const finish = async () => {
    if (await runAction(action, { confirmed: true })) onClose();
  };
  return (
    <ConfirmDialog
      cancelLabel={m.swarm_overview_keep_working({}, { locale })}
      confirmLabel={m.swarm_overview_finish_swarm({}, { locale })}
      description={open > 0 ? `${unfinished} ${effect}` : effect}
      error={status && status.status !== "running" ? status.message : undefined}
      icon={Check}
      isPending={status?.status === "running"}
      onConfirm={finish}
      onOpenChange={next => {
        if (!next) onClose();
      }}
      open
      title={m.swarm_overview_finish_title({}, { locale })}
      tone="destructive"
    />
  );
}

export interface TeamHeaderProps {
  run: TeamRun;
  onSelectRun?: (id: string) => void;
  onOpenLimits?: () => void;
  /** For a story: the question of the end is open. */
  defaultFinishOpen?: boolean;
  /** For a story: the menu of the earlier swarms is open. */
  defaultHistoryOpen?: boolean;
}

const NO_CONTROLS: TeamControls = { other: [] };

/** Title, state word and the run controls. Every number lives in the tab below it. */
export function TeamHeader({
  run,
  onSelectRun,
  onOpenLimits,
  defaultFinishOpen = false,
  defaultHistoryOpen = false,
}: TeamHeaderProps) {
  const locale = useLocale();
  const [finishing, setFinishing] = useState(defaultFinishOpen);
  const controls = run.controls ?? NO_CONTROLS;
  const open = run.tasks.total - run.tasks.finished - run.tasks.closed;
  const paused = run.state === "paused";
  const toggle = paused ? controls.resume : controls.pause;
  const noted = [toggle, ...controls.other].filter(action => action !== undefined);
  return (
    <header className="flex flex-col px-4" data-slot="team-header" data-testid="team-header">
      <div className="flex h-12 items-center gap-2">
        <TitleMenu defaultOpen={defaultHistoryOpen} onSelectRun={onSelectRun} run={run} />
        {paused && open > 0 ? (
          <span className="shrink-0 text-meta text-muted-foreground">
            {m.swarm_overview_paused({}, { locale })}
          </span>
        ) : null}
        {run.state === "finished" ? null : (
          <span className="ml-auto flex shrink-0 items-center gap-0.5">
            {run.members.some(hasAttentionToMark) ? (
              <MemberSeenSlot
                family
                id={run.members.find(member => member.role === "lead")?.sessionId}
              />
            ) : null}
            {toggle ? <PauseButton action={toggle} paused={paused} /> : null}
            <MoreMenu
              controls={controls}
              onFinish={() => setFinishing(true)}
              onLimits={onOpenLimits}
            />
          </span>
        )}
      </div>
      {noted.map(action => (
        <PanelActionNote actionId={action.id} key={action.id} />
      ))}
      {finishing && controls.finish ? (
        <FinishDialog action={controls.finish} onClose={() => setFinishing(false)} open={open} />
      ) : null}
    </header>
  );
}
