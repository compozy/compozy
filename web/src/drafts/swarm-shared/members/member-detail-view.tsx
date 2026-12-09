/**
 * Member detail view composing the condensed AffectUI `agent-monitor-clean.tsx` step well,
 * `agent-crew-clean.tsx` identity block, brief link, paired working copy + usage row,
 * nested helpers, last Markdown messages, and calm same-family actions (destructive tone
 * lives only in the confirmation dialog).
 */
import {
  ArrowLeft,
  ArrowUpRight,
  Cpu,
  FileText,
  MessageSquare,
  Square,
  UserCheck,
} from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import type { SwarmMember, SwarmMessage } from "../model";
import { MemberActionsMenu, type MemberActionHandlers } from "./member-actions-menu";
import {
  CurrentStepWell,
  HelpersDetailSection,
  RecentMessagesSection,
  WorkingCopyAndUsageRow,
} from "./member-detail-sections";

export interface MemberDetailViewProps {
  member: SwarmMember;
  helpers: readonly SwarmMember[];
  recentMessages: readonly SwarmMessage[];
  swarmTotalTokens: number;
  onBack: () => void;
  onSelectHelper: (helper: SwarmMember) => void;
  onOpenBrief: (briefSeq: number) => void;
  onViewMessages: (memberName: string) => void;
  actions: MemberActionHandlers;
}

export function MemberDetailView({
  member,
  helpers,
  recentMessages,
  swarmTotalTokens,
  onBack,
  onSelectHelper,
  onOpenBrief,
  onViewMessages,
  actions,
}: MemberDetailViewProps) {
  const isLive = !member.retired;
  const canOpenConversation = !member.sessionDeleted;
  const canStopTurn = isLive && member.state === "working";
  const canRetire = isLive && member.role !== "lead";

  const roleText =
    member.role === "lead"
      ? "Lead"
      : member.helperOf
        ? `Helper of ${member.helperOf}`
        : "Member";

  return (
    <div
      className="@container/detail flex flex-col gap-2.5 px-4 py-2.5"
      data-member-detail={member.name}
      data-slot="swarm-member-detail"
      data-testid="member-detail-view"
    >
      <div className="flex items-center justify-between gap-2 border-b border-line pb-2">
        <Button
          className="-ml-1.5"
          data-testid="member-detail-back"
          onClick={onBack}
          size="xs"
          type="button"
          variant="quiet"
        >
          <ArrowLeft aria-hidden="true" className="size-3.5" />
          Members
        </Button>
        <MemberActionsMenu handlers={actions} member={member} />
      </div>

      <div className="flex items-start gap-2.5">
        <AgentAvatar
          appearance={{ avatar: "generated", seed: member.name }}
          label={member.name}
          quietIdle
          size={28}
          state="idle"
          still
        />
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <div className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
            <h3 className="m-0 text-item-title font-semibold text-fg-strong break-all">
              {member.name}
            </h3>
            <span className="text-micro text-muted-foreground">
              {roleText} · {member.model} ({member.effort})
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-small-body leading-snug text-fg">
            <span className="min-w-0">{member.assignmentTitle}</span>
            <span aria-hidden="true" className="text-micro text-subtle">
              ·
            </span>
            <button
              className="inline-flex shrink-0 items-center gap-1 rounded-xs text-micro text-fg underline decoration-line-strong underline-offset-3 outline-none hover:text-fg-strong focus-visible:shadow-focus-ring"
              data-testid="member-detail-brief-link"
              onClick={() => onOpenBrief(member.briefSeq)}
              type="button"
            >
              <FileText aria-hidden="true" className="size-3" />
              <span>
                Brief <span className="font-mono">#{member.briefSeq}</span>
              </span>
            </button>
          </div>
        </div>
      </div>

      <CurrentStepWell member={member} />

      <div className="flex flex-wrap items-center gap-1.5">
        {canOpenConversation ? (
          <Button
            data-testid="member-detail-open-conversation"
            onClick={() => actions.onOpenConversation(member)}
            size="xs"
            type="button"
            variant="secondary"
          >
            <ArrowUpRight aria-hidden="true" className="size-3.5" />
            Open conversation
          </Button>
        ) : null}
        {isLive ? (
          <Button
            data-testid="member-detail-message"
            onClick={() => actions.onMessage(member)}
            size="xs"
            type="button"
            variant="secondary"
          >
            <MessageSquare aria-hidden="true" className="size-3.5" />
            Message
          </Button>
        ) : null}
        {canStopTurn ? (
          <Button
            data-testid="member-detail-stop-turn"
            onClick={() => actions.onStopTurn(member)}
            size="xs"
            type="button"
            variant="secondary"
          >
            <Square aria-hidden="true" className="size-3" />
            Stop turn
          </Button>
        ) : null}
        {isLive ? (
          <Button
            data-testid="member-detail-change-model"
            onClick={() => actions.onChangeModel(member)}
            size="xs"
            type="button"
            variant="secondary"
          >
            <Cpu aria-hidden="true" className="size-3.5" />
            Change model
          </Button>
        ) : null}
        {canRetire ? (
          <Button
            data-testid="member-detail-retire"
            onClick={() => actions.onRetire(member)}
            size="xs"
            type="button"
            variant="secondary"
          >
            <UserCheck aria-hidden="true" className="size-3.5" />
            Retire
          </Button>
        ) : null}
      </div>

      <WorkingCopyAndUsageRow member={member} swarmTotalTokens={swarmTotalTokens} />
      <HelpersDetailSection helpers={helpers} onSelectHelper={onSelectHelper} />
      <RecentMessagesSection
        memberName={member.name}
        messages={recentMessages}
        onViewMessages={onViewMessages}
      />
    </div>
  );
}
