/**
 * Sections for `MemberDetailView`: compact current step well (AffectUI `agent-monitor-clean.tsx`),
 * side-by-side working copy + truthful usage row, nested helpers (`TreeBranch`), and last messages
 * rendered via real `Markdown` + `FeedClockTime`.
 */
import { GitBranch } from "@compozy/ui/icons";

import {
  Eyebrow,
  Markdown,
  StateGlyph,
  Time,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  TreeBranch,
  TreeBranchNode,
} from "@compozy/ui";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import { formatTokens } from "../fixtures/time";
import { swarmMemberSignal, type SwarmMember, type SwarmMessage } from "../model";
import { AttentionRelativeTime, FeedClockTime } from "../swarm-time";
import {
  formatAheadLabel,
  formatElapsedWords,
  formatHelperCount,
  formatUncommittedLabel,
} from "./roster-model";

/** The word before a member's relative time, by state; other states read "Updated". */
const STEP_LABELS: Partial<Record<SwarmMember["state"], string>> = {
  needs_answer: "Asked",
  needs_approval: "Requested",
  failed: "Failed",
  stuck: "Last progress",
  retired: "Retired",
};

function StepTimestamp({ member }: { member: SwarmMember }) {
  if (member.state === "working" || member.state === "starting") {
    return (
      <Tooltip>
        <TooltipTrigger
          render={
            <button
              className="shrink-0 cursor-default rounded-xxs text-micro text-subtle tabular-nums outline-none focus-visible:shadow-focus-ring"
              type="button"
            />
          }
        >
          In the swarm for {formatElapsedWords(member.elapsedLabel)}
        </TooltipTrigger>
        <TooltipContent>
          Started <Time iso={member.startedAt} mode="absolute" />
        </TooltipContent>
      </Tooltip>
    );
  }

  const label = STEP_LABELS[member.state] ?? "Updated";

  const iso =
    member.state === "retired" ? (member.retiredAt ?? member.updatedAt) : member.updatedAt;

  return (
    <span className="shrink-0 text-micro text-subtle tabular-nums">
      {label} <AttentionRelativeTime iso={iso} />
    </span>
  );
}

export function CurrentStepWell({ member }: { member: SwarmMember }) {
  const signal = swarmMemberSignal(member.state, member.waitingOn);

  if (member.sessionDeleted) {
    return (
      <div
        className="flex flex-col gap-1 rounded-md border border-line bg-surface-2 px-2.5 py-2"
        data-slot="swarm-member-well"
        data-testid="member-detail-deleted-notice"
      >
        <div className="flex items-center justify-between gap-2">
          <span className="inline-flex items-center gap-1.5 text-small-body font-medium text-fg-strong">
            <StateGlyph size="sm" state="stopped" still />
            <span>Session deleted</span>
          </span>
          <StepTimestamp member={member} />
        </div>
        <p className="m-0 text-meta leading-snug text-muted-foreground">
          This member&apos;s session was deleted from history. Its swarm record, messages, and
          working copy notes stay readable here.
        </p>
      </div>
    );
  }

  return (
    <div
      className="flex flex-col gap-1 rounded-md border border-line bg-surface-2 px-2.5 py-2"
      data-slot="swarm-member-well"
      data-testid="member-detail-well"
    >
      <div className="flex items-center justify-between gap-2">
        <span className="inline-flex min-w-0 items-center gap-1.5 text-micro font-medium text-fg">
          <StateGlyph
            className="shrink-0"
            size="sm"
            state={signal.glyph}
            still={member.state !== "working"}
          />
          <span className="truncate text-muted-foreground">{signal.word}</span>
          {member.rateLimited ? <span className="shrink-0 text-subtle">· Rate limited</span> : null}
        </span>
        <StepTimestamp member={member} />
      </div>
      <p className="m-0 text-small-body leading-snug text-fg">{member.statusLine}</p>
    </div>
  );
}

/** Compact paired Working copy + Usage metadata row so Helpers and Last messages start in view. */
export function WorkingCopyAndUsageRow({
  member,
  swarmTotalTokens,
}: {
  member: SwarmMember;
  swarmTotalTokens: number;
}) {
  const share =
    member.usage.known && member.usage.tokens !== null && swarmTotalTokens > 0
      ? Math.min(1, member.usage.tokens / swarmTotalTokens)
      : 0;
  const pct = Math.round(share * 100);

  return (
    <div className="grid grid-cols-1 gap-3 border-t border-line pt-2.5 @[360px]/detail:grid-cols-2">
      <section className="flex min-w-0 flex-col gap-1">
        <Eyebrow className="text-muted-foreground">Working copy</Eyebrow>
        {member.workspaceMode === "own" && member.branch ? (
          <div className="flex min-w-0 flex-col gap-0.5">
            <div className="flex min-w-0 items-center gap-1.5">
              <GitBranch aria-hidden="true" className="size-3 shrink-0 text-muted-foreground" />
              <span className="min-w-0 truncate font-mono text-micro font-medium text-fg-strong">
                {member.branch.name}
              </span>
            </div>
            <div className="flex flex-wrap items-center gap-x-1.5 text-micro text-muted-foreground tabular-nums">
              <span>{formatAheadLabel(member.branch.ahead)}</span>
              <span aria-hidden="true" className="text-subtle">
                ·
              </span>
              <span className={member.branch.uncommitted > 0 ? "text-fg" : "text-muted-foreground"}>
                {formatUncommittedLabel(member.branch.uncommitted)}
              </span>
            </div>
            {member.branch.keptReason ? (
              <p className="m-0 text-micro leading-snug text-muted-foreground">
                Kept: {member.branch.keptReason}
              </p>
            ) : null}
          </div>
        ) : (
          <p className="m-0 text-micro text-muted-foreground">
            {member.workspaceMode === "shared"
              ? "Shared checkout with lead."
              : "Working copy removed after retirement."}
          </p>
        )}
      </section>

      <section className="flex min-w-0 flex-col gap-1">
        <div className="flex items-center justify-between gap-2">
          <Eyebrow className="text-muted-foreground">Usage</Eyebrow>
          {member.usage.known && member.usage.tokens !== null ? (
            <span className="text-micro text-muted-foreground tabular-nums">
              <span className="font-medium text-fg-strong">
                {formatTokens(member.usage.tokens)}
              </span>{" "}
              ({pct}%)
            </span>
          ) : (
            <span className="text-micro text-subtle">partial</span>
          )}
        </div>

        {member.usage.known && member.usage.tokens !== null ? (
          <>
            <meter
              aria-label={`Member token share: ${pct}% of swarm usage`}
              className="sr-only"
              max={100}
              min={0}
              value={pct}
            />
            <div
              aria-hidden="true"
              className="mt-0.5 h-1.5 w-full overflow-hidden rounded-pill bg-surface-2"
            >
              <div
                className="h-full origin-left rounded-pill bg-viz-bar transition-transform duration-base ease-out motion-reduce:transition-none"
                style={{ transform: `scaleX(${Math.max(0.03, share)})` }}
              />
            </div>
          </>
        ) : (
          <p className="m-0 text-micro text-muted-foreground">
            Provider did not report token usage.
          </p>
        )}
      </section>
    </div>
  );
}

export function HelpersDetailSection({
  helpers,
  onSelectHelper,
}: {
  helpers: readonly SwarmMember[];
  onSelectHelper: (helper: SwarmMember) => void;
}) {
  if (helpers.length === 0) return null;
  return (
    <section className="flex flex-col gap-1 border-t border-line pt-2.5">
      <div className="flex items-center justify-between gap-2">
        <Eyebrow className="text-muted-foreground">Helpers</Eyebrow>
        <span className="text-micro text-subtle tabular-nums">
          {formatHelperCount(helpers.length)}
        </span>
      </div>
      <TreeBranch className="min-w-0">
        {helpers.map(helper => {
          const sig = swarmMemberSignal(helper.state, helper.waitingOn);
          return (
            <TreeBranchNode arm="header" className="min-w-0" key={helper.id}>
              <button
                className="flex h-7 w-full min-w-0 items-center gap-2 rounded-md px-1.5 text-left outline-none transition-colors hover:bg-surface-2 focus-visible:shadow-focus-ring"
                onClick={() => onSelectHelper(helper)}
                type="button"
              >
                <AgentAvatar
                  appearance={{ avatar: "generated", seed: helper.name }}
                  label={helper.name}
                  quietIdle
                  size={18}
                  state="idle"
                  still
                />
                <span className="min-w-0 shrink-0 truncate text-small-body font-medium text-fg-strong">
                  {helper.name}
                </span>
                <StateGlyph size="sm" state={sig.glyph} still={helper.state !== "working"} />
                <span className="min-w-0 flex-1 truncate text-micro text-muted-foreground">
                  {helper.statusLine}
                </span>
                <span className="shrink-0 text-micro text-subtle tabular-nums">
                  {helper.elapsedLabel}
                </span>
              </button>
            </TreeBranchNode>
          );
        })}
      </TreeBranch>
    </section>
  );
}

export function RecentMessagesSection({
  memberName,
  messages,
  onViewMessages,
}: {
  memberName: string;
  messages: readonly SwarmMessage[];
  onViewMessages: (memberName: string) => void;
}) {
  return (
    <section className="flex flex-col gap-1.5 border-t border-line pt-2.5">
      <div className="flex items-center justify-between gap-2">
        <Eyebrow className="text-muted-foreground">Last messages</Eyebrow>
        <button
          className="text-micro text-subtle underline decoration-line-strong underline-offset-3 outline-none hover:text-fg focus-visible:shadow-focus-ring"
          onClick={() => onViewMessages(memberName)}
          type="button"
        >
          Open in Messages
        </button>
      </div>

      {messages.length === 0 ? (
        <p className="m-0 text-meta text-muted-foreground">No messages recorded yet.</p>
      ) : (
        <ul className="m-0 flex list-none flex-col gap-2.5 p-0">
          {messages.map(msg => (
            <li className="flex flex-col gap-0.5" key={msg.id}>
              <div className="flex items-center gap-1.5 text-micro text-subtle">
                <span className="font-mono font-medium text-fg">#{msg.seq}</span>
                <span>{msg.author.name}</span>
                {msg.kind !== "note" ? (
                  <span className="rounded-xs bg-surface-2 px-1 py-0.25 text-micro text-muted-foreground">
                    {msg.kind}
                  </span>
                ) : null}
                <FeedClockTime className="ml-auto" iso={msg.time} />
              </div>
              <Markdown className="text-small-body leading-snug text-fg" compact>
                {msg.text}
              </Markdown>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
