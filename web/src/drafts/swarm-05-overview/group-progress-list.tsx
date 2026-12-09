/**
 * Overview assignments section (`_uiux.md` §S7).
 * Groups are flat with one hairline between groups: each group renders a collapsible
 * header row (chevron, title, "2 of 5 finished" in normal text, segmented meter) and
 * fixed-height 40 px assignment rows (AffectUI `agent-findings-clean.tsx` geometry).
 * At volume (80 assignments), groups start folded and finished assignments fold behind a count.
 */
import { ChevronRight, X } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  Eyebrow,
  StackedProgress,
  StateGlyph,
  cn,
  type StateGlyphState,
} from "@compozy/ui";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import {
  memberHeaderBucket,
  selectAssignmentsByGroup,
  type GroupedAssignments,
  type HeaderMemberBucket,
} from "../swarm-shared/fixtures/selectors";
import type { SwarmAssignment, SwarmGroup, SwarmMember } from "../swarm-shared/model";

export interface GroupProgressListProps {
  groups: readonly SwarmGroup[];
  assignments: readonly SwarmAssignment[];
  members: readonly SwarmMember[];
  selectedBucket: HeaderMemberBucket | null;
  onClearFilter?: () => void;
  defaultFolded?: boolean;
  hideFinishedByDefault?: boolean;
}

function assignmentGlyph(state: SwarmAssignment["state"]): StateGlyphState {
  switch (state) {
    case "finished":
      return "done";
    case "needs_you":
      return "attention";
    case "failed":
      return "failed";
    case "waiting":
      return "delegated";
    default:
      return "running";
  }
}

function AssignmentRow({
  assignment,
  dimmed,
  allowAmberGlyph,
}: {
  assignment: SwarmAssignment;
  dimmed: boolean;
  allowAmberGlyph: boolean;
}) {
  const rawGlyph = assignmentGlyph(assignment.state);
  const glyph: StateGlyphState = rawGlyph === "attention" && !allowAmberGlyph ? "idle" : rawGlyph;
  return (
    <li
      className={cn(
        "grid h-10 grid-cols-[14px_20px_minmax(0,1fr)_auto] items-center gap-2 rounded-md px-1.5",
        "transition-opacity duration-fast ease-out hover:bg-surface-2",
        assignment.state === "finished" && "text-muted-foreground",
        dimmed && "opacity-30"
      )}
      data-assignment-id={assignment.id}
    >
      <StateGlyph size="sm" state={glyph} still={assignment.state !== "open"} />
      <AgentAvatar
        appearance={{ avatar: "generated", seed: assignment.memberName }}
        label={assignment.memberName}
        quietIdle
        size={18}
        still
      />
      <span className="flex min-w-0 flex-col">
        <span
          className={cn(
            "truncate text-small-body leading-tight",
            assignment.state === "finished" ? "text-muted-foreground" : "font-medium text-fg"
          )}
          title={assignment.title}
        >
          {assignment.title}
        </span>
        <span
          className="truncate text-micro leading-tight text-subtle"
          title={assignment.statusLine}
        >
          {assignment.statusLine}
        </span>
      </span>
      <span
        className="max-w-28 shrink-0 truncate text-micro text-subtle"
        title={assignment.memberName}
      >
        {assignment.memberName}
      </span>
    </li>
  );
}

function GroupSection({
  entry,
  memberMap,
  selectedBucket,
  defaultFolded,
  defaultShowFinished,
  hideFinishedByDefault,
  amberAssignmentId,
}: {
  entry: GroupedAssignments;
  memberMap: ReadonlyMap<string, SwarmMember>;
  selectedBucket: HeaderMemberBucket | null;
  defaultFolded: boolean;
  /** Seeds the local "show finished" toggle once; later prop changes do not reset it. */
  defaultShowFinished: boolean;
  hideFinishedByDefault: boolean;
  amberAssignmentId: string | null;
}) {
  const [folded, setFolded] = useState(defaultFolded);
  const [showFinished, setShowFinished] = useState(defaultShowFinished);

  const activeRows = entry.assignments.filter(a => a.state !== "finished");
  const finishedRows = entry.assignments.filter(a => a.state === "finished");
  const visibleRows = showFinished ? [...activeRows, ...finishedRows] : activeRows;

  const matchesBucket = (assignment: SwarmAssignment): boolean => {
    if (!selectedBucket) return true;
    const member = memberMap.get(assignment.memberName);
    if (member) return memberHeaderBucket(member) === selectedBucket;
    if (selectedBucket === "needs_you") return assignment.state === "needs_you";
    if (selectedBucket === "failed") return assignment.state === "failed";
    if (selectedBucket === "waiting") return assignment.state === "waiting";
    return assignment.state === "open";
  };

  return (
    <div className="flex flex-col py-2 first:pt-0 last:pb-0" data-group-id={entry.group.id}>
      <button
        aria-expanded={!folded}
        className="flex flex-col gap-1.5 rounded-md px-1 py-1.5 text-left outline-none transition-colors hover:bg-surface-2 focus-visible:shadow-focus-ring"
        data-testid={`overview-group-toggle-${entry.group.id}`}
        onClick={() => setFolded(prev => !prev)}
        type="button"
      >
        <span className="flex w-full items-center gap-2">
          <ChevronRight
            aria-hidden="true"
            className={cn(
              "size-3.5 shrink-0 text-subtle transition-transform duration-base ease-out motion-reduce:transition-none",
              !folded && "rotate-90"
            )}
          />
          <span className="min-w-0 flex-1 truncate text-small-body font-medium text-fg-strong">
            {entry.group.title}
          </span>
          <span className="shrink-0 text-micro text-subtle tabular-nums">
            {entry.finishedCount} of {entry.assignments.length} finished
          </span>
        </span>
        <StackedProgress
          ariaLabel={`${entry.group.title}: ${entry.finishedCount} of ${entry.assignments.length} finished`}
          segments={[
            { value: entry.finishedCount, tone: "neutral", label: "Finished" },
            { value: entry.failedCount, tone: "destructive", label: "Failed" },
          ]}
          total={entry.assignments.length}
        />
      </button>

      {!folded ? (
        <div className="flex flex-col gap-0.5 pt-1">
          <ul className="m-0 flex list-none flex-col gap-0.5 p-0">
            {visibleRows.map(assignment => (
              <AssignmentRow
                allowAmberGlyph={assignment.id === amberAssignmentId}
                assignment={assignment}
                dimmed={!matchesBucket(assignment)}
                key={assignment.id}
              />
            ))}
          </ul>
          {finishedRows.length > 0 && hideFinishedByDefault ? (
            <Button
              className="mx-1 mt-0.5 w-fit text-micro text-subtle"
              data-testid={`overview-group-finished-${entry.group.id}`}
              onClick={() => setShowFinished(prev => !prev)}
              size="xs"
              type="button"
              variant="ghost"
            >
              {showFinished
                ? `Hide ${finishedRows.length} finished`
                : `Show ${finishedRows.length} finished`}
            </Button>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}

export function GroupProgressList({
  groups,
  assignments,
  members,
  selectedBucket,
  onClearFilter,
  defaultFolded = false,
  hideFinishedByDefault = false,
}: GroupProgressListProps) {
  const memberMap = new Map(members.map(member => [member.name, member]));
  const grouped = selectAssignmentsByGroup(groups, assignments);
  const finishedTotal = assignments.filter(a => a.state === "finished").length;
  const amberAssignmentId = assignments.find(a => a.state === "needs_you")?.id ?? null;

  if (grouped.length === 0) {
    return (
      <section aria-label="Assignments" className="flex flex-col gap-2">
        <Eyebrow className="text-muted-foreground">Assignments</Eyebrow>
        <p className="m-0 flex items-center gap-2 text-small-body text-muted-foreground">
          <StateGlyph size="sm" state="running" />
          <span>Lead is splitting the objective into groups and adding members.</span>
        </p>
      </section>
    );
  }

  return (
    <section aria-label="Assignments" className="flex flex-col gap-2" data-slot="swarm-groups">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Eyebrow className="text-muted-foreground">Assignments</Eyebrow>
          {selectedBucket ? (
            <button
              className="inline-flex items-center gap-1 rounded-pill bg-surface-2 px-2 py-0.5 text-micro text-fg outline-none hover:bg-selected focus-visible:shadow-focus-ring"
              onClick={onClearFilter}
              type="button"
            >
              <span>Filtered: {selectedBucket.replace("_", " ")}</span>
              <X aria-hidden="true" className="size-2.5" />
            </button>
          ) : null}
        </div>
        <span className="text-micro text-subtle tabular-nums">
          {finishedTotal} of {assignments.length} finished
        </span>
      </div>

      <div className="flex flex-col divide-y divide-line-soft">
        {grouped.map(entry => (
          <GroupSection
            amberAssignmentId={amberAssignmentId}
            defaultFolded={defaultFolded}
            defaultShowFinished={!hideFinishedByDefault}
            entry={entry}
            hideFinishedByDefault={hideFinishedByDefault}
            key={entry.group.id}
            memberMap={memberMap}
            selectedBucket={selectedBucket}
          />
        ))}
      </div>
    </section>
  );
}
