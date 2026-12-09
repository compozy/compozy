/**
 * Flat grouped roster list for `swarm-08-members` (`_uiux.md` §S9, US-022):
 * - Lead section, then urgency-ordered live groups (Needs you, Failed and stuck, Working,
 *   Waiting, Standing by), then folded "Previous members ({n})".
 * - Section counts include nested helpers and match the toolbar legend exactly.
 * - Rows under single-state section headers omit the repeated state word (keeping "Idle"
 *   under "Standing by" per spec, and "Failed"/"Stuck" inside combined "Failed and stuck").
 * - Flat 40 px rows separated by spacing and section hairlines; never a box per row.
 */
import { ChevronDown, ChevronRight, Users } from "@compozy/ui/icons";
import type { Ref } from "react";

import {
  Button,
  Empty,
  Eyebrow,
  ListGroup,
  TreeBranch,
  TreeBranchNode,
} from "@compozy/ui";

import {
  selectRetiredMembers,
  type HeaderMemberBucket,
} from "../swarm-shared/fixtures/selectors";
import { swarmMemberSignal, type SwarmMember } from "../swarm-shared/model";
import type { MemberActionHandlers } from "../swarm-shared/members/member-actions-menu";
import { RetiredMemberRow } from "../swarm-shared/members/retired-member-row";
import { RosterMemberRow } from "../swarm-shared/members/roster-member-row";
import { buildRosterGroups, type RosterGroup } from "../swarm-shared/members/roster-model";

export interface MembersListViewProps {
  lead: SwarmMember;
  members: readonly SwarmMember[];
  bucketFilter: HeaderMemberBucket | null;
  foldedParents: ReadonlySet<string>;
  previousOpen: boolean;
  previousSectionRef?: Ref<HTMLElement>;
  onToggleParentFold: (parentName: string) => void;
  onTogglePreviousOpen: () => void;
  onClearFilter: () => void;
  onSelectMember: (member: SwarmMember) => void;
  actions: MemberActionHandlers;
}

function GroupCount({ count }: { count: number }) {
  return <span className="shrink-0 text-micro text-subtle tabular-nums">{count}</span>;
}

/** Resolves row state text so rows never repeat their section header word (keeping "Idle" under "Standing by"). */
function rowStateLabelForGroup(group: RosterGroup, member: SwarmMember): string | null {
  if (group.key === "standing_by") return "Idle";
  if (group.mixedStates) return swarmMemberSignal(member.state, member.waitingOn).word;
  return null;
}

function PreviousMembersSection({
  retired,
  open,
  sectionRef,
  onToggle,
  onSelectMember,
  actions,
}: {
  retired: readonly SwarmMember[];
  open: boolean;
  sectionRef?: Ref<HTMLElement>;
  onToggle: () => void;
  onSelectMember: (member: SwarmMember) => void;
  actions: MemberActionHandlers;
}) {
  if (retired.length === 0) return null;

  return (
    <section
      aria-label={`Previous members (${retired.length})`}
      className="flex min-w-0 flex-col border-t border-line"
      data-slot="swarm-previous-members"
      data-testid="members-previous-section"
      ref={sectionRef}
    >
      <button
        aria-expanded={open}
        className="flex h-10 w-full items-center gap-2 px-4 text-left outline-none transition-colors hover:bg-surface-2 focus-visible:shadow-focus-inset"
        data-testid="members-previous-toggle"
        onClick={onToggle}
        type="button"
      >
        {open ? (
          <ChevronDown aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        ) : (
          <ChevronRight aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        )}
        <Eyebrow className="text-muted-foreground">
          Previous members ({retired.length})
        </Eyebrow>
        <span className="ml-auto text-micro text-subtle">{open ? "Hide" : "Show"}</span>
      </button>

      {open ? (
        <div
          className="flex min-w-0 flex-col gap-0.5 border-t border-line-soft px-2 py-1"
          data-testid="members-previous-list"
        >
          {retired.map(member => (
            <RetiredMemberRow
              key={member.id}
              member={member}
              onOpenConversation={actions.onOpenConversation}
              onSelect={onSelectMember}
            />
          ))}
        </div>
      ) : null}
    </section>
  );
}

export function MembersListView({
  lead,
  members,
  bucketFilter,
  foldedParents,
  previousOpen,
  previousSectionRef,
  onToggleParentFold,
  onTogglePreviousOpen,
  onClearFilter,
  onSelectMember,
  actions,
}: MembersListViewProps) {
  const groups = buildRosterGroups(members, bucketFilter);
  const retired = selectRetiredMembers(members);
  const hasAnyLiveMember = members.some(member => !member.retired);
  const leadSignal = swarmMemberSignal(lead.state, lead.waitingOn);

  return (
    <div
      className="flex w-full min-w-0 flex-col pb-3"
      data-slot="swarm-members-list"
      data-testid="members-list"
    >
      {bucketFilter === null ? (
        <ListGroup
          actions={<GroupCount count={1} />}
          headerProps={{ className: "border-line-soft py-1" }}
          itemsProps={{ className: "px-2 py-0.5" }}
          label="Lead"
        >
          <RosterMemberRow
            actions={actions}
            member={lead}
            onSelect={onSelectMember}
            stateLabel={leadSignal.word}
          />
        </ListGroup>
      ) : null}

      {!hasAnyLiveMember && retired.length === 0 ? (
        <div className="border-t border-line px-4 py-6" data-testid="members-lead-only-empty">
          <Empty
            description="The lead will add members as soon as it divides the objective."
            icon={Users}
            size="compact"
            title="No members yet"
          />
        </div>
      ) : null}

      {hasAnyLiveMember && groups.length === 0 && bucketFilter !== null ? (
        <div className="flex flex-col items-center gap-2 px-4 py-8 text-center">
          <p className="m-0 text-small-body text-muted-foreground">
            No live members match this state filter.
          </p>
          <Button onClick={onClearFilter} size="xs" type="button" variant="secondary">
            Show all members
          </Button>
        </div>
      ) : null}

      {groups.map(group => (
        <ListGroup
          actions={<GroupCount count={group.totalCount} />}
          className="border-t border-line"
          data-group={group.key}
          headerProps={{ className: "border-line-soft py-1" }}
          itemsProps={{ className: "flex min-w-0 flex-col gap-0.5 px-2 py-0.5" }}
          key={group.key}
          label={group.title}
        >
          {group.entries.map(entry => {
            const hasHelpers = entry.helpers.length > 0;
            const isFolded = foldedParents.has(entry.member.name);
            return (
              <div className="flex min-w-0 flex-col" key={entry.member.id}>
                <RosterMemberRow
                  actions={actions}
                  helperFold={
                    hasHelpers
                      ? {
                          count: entry.helpers.length,
                          folded: isFolded,
                          onToggle: () => onToggleParentFold(entry.member.name),
                        }
                      : undefined
                  }
                  member={entry.member}
                  onSelect={onSelectMember}
                  stateLabel={rowStateLabelForGroup(group, entry.member)}
                  surfacedHelper={entry.surfacedHelper}
                />

                {hasHelpers && !isFolded ? (
                  <TreeBranch className="min-w-0 pl-7">
                    {entry.helpers.map(helper => (
                      <TreeBranchNode arm="row" className="min-w-0" key={helper.id}>
                        <RosterMemberRow
                          actions={actions}
                          member={helper}
                          onSelect={onSelectMember}
                          rowDensity="helper"
                          stateLabel={rowStateLabelForGroup(group, helper)}
                        />
                      </TreeBranchNode>
                    ))}
                  </TreeBranch>
                ) : null}
              </div>
            );
          })}
        </ListGroup>
      ))}

      {bucketFilter === null ? (
        <PreviousMembersSection
          actions={actions}
          onSelectMember={onSelectMember}
          onToggle={onTogglePreviousOpen}
          open={previousOpen}
          retired={retired}
          sectionRef={previousSectionRef}
        />
      ) : null}
    </div>
  );
}
