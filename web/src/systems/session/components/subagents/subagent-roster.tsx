import { SubagentSeenSlot } from "./subagent-seen-slot";
import * as m from "@compozy/i18n/messages/session_subagents";
import { useLocale } from "@compozy/i18n/react";
import { useSubagentDisplay, useSubagentWordClock } from "../../hooks/use-subagent-display";
import { useSubagentDrawerSelected } from "../../hooks/use-subagent-drawer-selected";
import { SubagentRuntimeMeta } from "./subagent-runtime-meta";
import { useState, type MouseEvent } from "react";
import { ChevronRight, Square } from "@compozy/ui/icons";

import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  StateGlyph,
  cn,
} from "@compozy/ui";

import { SubagentBranch, type SubagentOpenOptions } from "./subagent-card";
import { SubagentComputerTag } from "./subagent-computer-tag";
import { SubagentElapsed } from "./subagent-elapsed";
import { isSubagentStoppable, subagentElapsedClock, subagentRosterGroups } from "./subagent-format";
import {
  SUBAGENT_ROSTER_FIRST_PAGE,
  SUBAGENT_ROSTER_LIST_FRAME,
  SUBAGENT_ROSTER_MAIN_FRAME,
  SUBAGENT_ROSTER_ROW_FRAME,
} from "./subagent-roster-frame";
import { subagentStateDescription } from "./subagent-remote-state";
import { SubagentPullRequestLink } from "./subagent-row-trail";
import { subagentLiveLine, type SubagentLiveLine } from "./subagent-row-format";
import { isSubagentOpenable } from "./subagent-status";
import { SubagentTile } from "./subagent-tile";
import { subagentPullRequest, subagentWorktree } from "./subagent-worktree-format";
import type { SubagentView } from "./types";
import { useSubagentStop } from "./use-subagent-stop";

const SUBAGENT_ROSTER_PAGE = 12;

export interface SubagentRosterProps {
  /** Direct children of this session; grandchildren are reached by opening a child. */
  subagents: readonly SubagentView[];
  onOpen?: (subagent: SubagentView, options: SubagentOpenOptions) => void;
  /**
   * The rows open the detail in this panel, which needs no session. Else a row of another computer
   * opens only after that computer confirms its session.
   */
  opensDetail?: boolean;
  /** Cancels one live delegated subagent. */
  onStop?: (subagent: SubagentView) => Promise<unknown>;
  defaultPreviousOpen?: boolean;
  /** How far the list is unfolded, for a host that unmounts it and comes back. */
  view?: SubagentRosterView;
  onViewChange?: (view: SubagentRosterView) => void;
  stale?: boolean;
  className?: string;
}

export interface SubagentRosterView {
  limit: number;
  previousOpen: boolean;
}

interface RosterRowProps {
  subagent: SubagentView;
  onOpen?: SubagentRosterProps["onOpen"];
  onStop?: SubagentRosterProps["onStop"];
  stale: boolean;
}

/**
 * What the subagent does now, or the state that outranks it. `wrap` keeps the end of a state beside
 * the name of its computer, as the time in "Offline · last contact 4m ago".
 */
function RosterRowLine({ line, wrap }: { line: SubagentLiveLine; wrap: boolean }) {
  return (
    <span
      className={cn(
        "min-w-0 text-transcript-meta",
        wrap ? "line-clamp-2" : "truncate",
        line.tone === "destructive" ? "text-destructive" : "text-muted-foreground"
      )}
      data-slot="subagent-live-line"
      title={line.text}
    >
      {line.verb ? <span className="text-success">{line.verb} </span> : null}
      {line.text}
    </span>
  );
}

/** Title, then the model and kind, then what it is doing now; settled titles dim in place. */
function RosterRowLabel({
  subagent,
  stale,
  settled,
}: {
  subagent: SubagentView;
  stale: boolean;
  settled: boolean;
}) {
  const locale = useLocale();

  const now = useSubagentWordClock(subagent);
  const line = subagentLiveLine(subagent, { stale, now }, locale);
  const branch = subagentWorktree(subagent)?.branch;
  return (
    <>
      <SubagentTile stale={stale} subagent={subagent} />
      <span className="flex min-w-0 flex-col gap-0.5">
        <span
          className={cn(
            "truncate text-small-body font-medium",
            settled ? "text-fg-2" : "text-fg-strong"
          )}
        >
          {subagent.title}
        </span>
        <SubagentRuntimeMeta subagent={subagent} providerMark={false} />
        {line || subagent.computer ? (
          <span className="flex min-w-0 items-start gap-1.5">
            <SubagentComputerTag
              className="max-w-1/2 shrink-0 text-transcript-meta"
              subagent={subagent}
            />
            {line ? <RosterRowLine line={line} wrap={Boolean(subagent.computer)} /> : null}
          </span>
        ) : null}
        {branch ? <SubagentBranch branch={branch} className="min-w-0 text-micro" /> : null}
      </span>
    </>
  );
}

function RosterRowStop({ pending, onStop }: { pending: boolean; onStop: () => void }) {
  const locale = useLocale();

  return (
    <Button
      type="button"
      variant="ghost"
      size="icon-xs"
      aria-label={
        pending
          ? m.session_subagents_stopping_subagent({}, { locale })
          : m.session_subagents_stop_subagent({}, { locale })
      }
      disabled={pending}
      onClick={onStop}
      className={cn(
        "text-muted-foreground",
        !pending &&
          "hidden pointer-coarse:inline-flex group-hover/roster-row:inline-flex group-has-focus-visible/roster-row:inline-flex"
      )}
    >
      {pending ? (
        <StateGlyph size="sm" state="running" />
      ) : (
        <Square aria-hidden="true" className="size-3 fill-current" />
      )}
    </Button>
  );
}

function RosterRow({ subagent, onOpen, onStop, stale }: RosterRowProps) {
  const locale = useLocale();

  const selected = useSubagentDrawerSelected(subagent.id);
  const stoppable = isSubagentStoppable(subagent) && onStop !== undefined;
  const { pending, stop } = useSubagentStop(
    stoppable ? () => onStop(subagent) : undefined,
    m.session_subagents_could_not_stop_subagent({}, { locale }),
    [subagent]
  );
  const display = useSubagentDisplay(subagent, { stale });
  const description = subagentStateDescription(subagent, display.word, locale);
  const clock = subagentElapsedClock(subagent, { stale });
  const pullRequest = subagentPullRequest(subagent);
  const label = <RosterRowLabel settled={display.settled} stale={stale} subagent={subagent} />;

  const handleOpen = (event: MouseEvent<HTMLButtonElement>) => {
    onOpen?.(subagent, { newWindow: event.metaKey || event.ctrlKey });
  };

  return (
    <li
      data-slot="subagent-roster-row"
      data-status={subagent.status}
      data-state={display.glyph}
      data-stopping={pending ? "true" : undefined}
      data-subagent-id={subagent.id}
      className={cn(
        SUBAGENT_ROSTER_ROW_FRAME,
        selected && "bg-selected ring-1 ring-inset ring-line-strong"
      )}
    >
      {onOpen ? (
        <button
          type="button"
          aria-label={m.session_subagents_open_title({ title: subagent.title }, { locale })}
          aria-description={description}
          aria-current={selected ? "true" : undefined}
          className={SUBAGENT_ROSTER_MAIN_FRAME}
          onClick={handleOpen}
        >
          {label}
        </button>
      ) : (
        // Not drillable, still reachable: the row names its state to the keyboard.
        <div
          role="group"
          tabIndex={0}
          aria-label={`${subagent.title}, ${description}`}
          className={SUBAGENT_ROSTER_MAIN_FRAME}
        >
          {label}
        </div>
      )}
      <span className="inline-flex shrink-0 items-center gap-1 pt-2">
        {pullRequest ? <SubagentPullRequestLink pr={pullRequest} size="row" /> : null}
        <SubagentElapsed
          className="font-sans text-transcript-meta text-muted-foreground"
          clock={clock}
        />
        {onOpen ? (
          <ChevronRight
            aria-hidden="true"
            className={cn(
              "size-3.5 shrink-0 text-subtle",
              stoppable &&
                "pointer-coarse:hidden group-hover/roster-row:hidden group-has-focus-visible/roster-row:hidden",
              pending && "hidden"
            )}
          />
        ) : null}
        <SubagentSeenSlot subagent={subagent} />
        {stoppable ? <RosterRowStop pending={pending} onStop={stop} /> : null}
      </span>
    </li>
  );
}

/**
 * One session's subagent rows (nav VC-01/03): failed pinned on top, then live
 * (waiting first), then the collapsible `Previous subagents (N)`. Six rows
 * first, then `Show 12 more` per page. The inspector section and the composer
 * panel host it.
 */
export function SubagentRoster({
  subagents,
  onOpen,
  opensDetail = false,
  onStop,
  defaultPreviousOpen = false,
  view,
  onViewChange,
  stale = false,
  className,
}: SubagentRosterProps) {
  const locale = useLocale();

  const [ownView, setOwnView] = useState<SubagentRosterView>({
    limit: SUBAGENT_ROSTER_FIRST_PAGE,
    previousOpen: defaultPreviousOpen,
  });
  const { limit, previousOpen } = view ?? ownView;
  const changeView = (next: SubagentRosterView) => {
    setOwnView(next);
    onViewChange?.(next);
  };

  const groups = subagentRosterGroups(subagents, locale);
  const pinned = [...groups.failed, ...groups.live];
  const visible = previousOpen ? [...pinned, ...groups.previous] : pinned;
  const remaining = Math.max(0, visible.length - limit);
  const shownPinned = pinned.slice(0, limit);
  const shownPrevious = groups.previous.slice(0, Math.max(0, limit - pinned.length));
  const row = (subagent: SubagentView) => (
    <RosterRow
      key={subagent.id}
      subagent={subagent}
      onOpen={opensDetail || isSubagentOpenable(subagent) ? onOpen : undefined}
      onStop={onStop}
      stale={stale}
    />
  );

  return (
    <>
      <div className={cn(SUBAGENT_ROSTER_LIST_FRAME, className)} data-slot="subagent-roster-list">
        {shownPinned.length > 0 ? (
          <ul className="flex flex-col gap-px">{shownPinned.map(row)}</ul>
        ) : null}
        {groups.previous.length > 0 ? (
          <Collapsible
            open={previousOpen}
            onOpenChange={open => changeView({ limit, previousOpen: open })}
          >
            <CollapsibleTrigger
              render={
                <button
                  type="button"
                  className="group/previous mt-1 flex w-full items-center gap-1.5 rounded-sm p-1.5 text-left text-transcript-caption text-muted-foreground outline-none hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-ring"
                />
              }
            >
              <ChevronRight
                aria-hidden="true"
                className="size-3 shrink-0 text-subtle transition-transform duration-base ease-out group-aria-expanded/previous:rotate-90 motion-reduce:transition-none"
              />
              {m.session_subagents_previous_subagents({}, { locale })}
              {groups.previous.length})
            </CollapsibleTrigger>
            <CollapsibleContent>
              <ul className="flex flex-col gap-px">{shownPrevious.map(row)}</ul>
            </CollapsibleContent>
          </Collapsible>
        ) : null}
      </div>
      {remaining > 0 ? (
        <Button
          type="button"
          variant="ghost"
          size="xs"
          className="self-start"
          onClick={() => changeView({ limit: limit + SUBAGENT_ROSTER_PAGE, previousOpen })}
        >
          {m.session_subagents_show({}, { locale })} {Math.min(SUBAGENT_ROSTER_PAGE, remaining)}{" "}
          {m.session_subagents_more({}, { locale })}
        </Button>
      ) : null}
    </>
  );
}
