/**
 * One item in the flat Overview attention list (`_uiux.md` §S7).
 * Renders inside the single surface owned by `AttentionQueue` (no per-item bordered cards).
 * Avatars stay calm (`state="idle"`, no amber triangle); at most one item in the queue
 * carries the amber attention glyph (`showAmberGlyph`).
 */
import { Check, ChevronDown, ChevronRight } from "@compozy/ui/icons";

import { Button, Dock, StateGlyph, cn } from "@compozy/ui";

import { PermissionDockView } from "@/systems/session/components/permission-dock-view";
import { terminalPermissionDetail } from "@/systems/terminal/lib/terminal-permission";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import { AttentionQuestionBody } from "./attention-question-body";
import type { SwarmAttentionItem } from "./model";
import { AttentionRelativeTime } from "./swarm-time";

export interface AttentionCardProps {
  item: SwarmAttentionItem;
  index: number;
  totalOpen: number;
  expanded: boolean;
  highlighted: boolean;
  /** Whether this row owns the single amber attention glyph for the queue section. */
  showAmberGlyph?: boolean;
  draft: string;
  onToggleExpand: () => void;
  onDraftChange: (text: string) => void;
  onAnswer: (text: string) => void;
  onRetry: () => void;
  onHover: (id: string | null) => void;
  onAction?: (item: SwarmAttentionItem, kind: "primary" | "secondary") => void;
}

function isDestructiveKind(kind: SwarmAttentionItem["kind"]): boolean {
  return kind === "failed_member" || kind === "failed_add";
}

function decisionLabel(decision: string): string {
  if (decision === "allow-once") return "Allowed once";
  if (decision === "allow-always") return "Always allowed";
  if (decision === "reject-always") return "Never allowed";
  return "Declined";
}

function AttentionLeadGlyph({
  destructive,
  showAmberGlyph,
}: {
  destructive: boolean;
  showAmberGlyph: boolean;
}) {
  if (destructive) return <StateGlyph size="sm" state="failed" still />;
  if (showAmberGlyph) return <StateGlyph size="sm" state="attention" still />;
  return (
    <span aria-hidden="true" className="grid size-3 place-items-center">
      <span className="size-1.5 rounded-pill bg-indicator" />
    </span>
  );
}

type HoverProps = ReturnType<typeof attentionHoverProps>;

function attentionHoverProps(id: string, onHover: (id: string | null) => void) {
  return {
    onMouseEnter: () => onHover(id),
    onMouseLeave: () => onHover(null),
    onFocus: () => onHover(id),
    onBlur: () => onHover(null),
  };
}

/** Calm member avatar: attention state lives in the lead glyph, never on the avatar. */
function MemberAvatar({ name, size }: { name: string; size: number }) {
  return (
    <AgentAvatar
      appearance={{ avatar: "generated", seed: name }}
      label={name}
      quietIdle
      size={size}
      state="idle"
      still
    />
  );
}

function AnsweredAttentionRow({
  item,
  highlighted,
  hoverProps,
}: {
  item: SwarmAttentionItem;
  highlighted: boolean;
  hoverProps: HoverProps;
}) {
  return (
    <div
      className={cn(
        "flex min-h-10 items-center gap-2.5 px-3 py-2 text-meta text-muted-foreground",
        "transition-colors duration-fast ease-out",
        highlighted && "bg-surface-2"
      )}
      data-attention-id={item.id}
      data-state="answered"
      {...hoverProps}
    >
      <Check aria-hidden="true" className="size-3.5 shrink-0 text-success" />
      {item.memberName ? (
        <span className="shrink-0 font-medium text-fg">{item.memberName}</span>
      ) : null}
      <span className="min-w-0 flex-1 truncate">{item.answerText ?? "Resolved"}</span>
      <span className="shrink-0 text-micro text-subtle">Answered</span>
    </div>
  );
}

function CollapsedAttentionRow({
  item,
  highlighted,
  showAmberGlyph,
  hoverProps,
  onToggleExpand,
}: {
  item: SwarmAttentionItem;
  highlighted: boolean;
  showAmberGlyph: boolean;
  hoverProps: HoverProps;
  onToggleExpand: () => void;
}) {
  return (
    <button
      aria-expanded={false}
      className={cn(
        "flex min-h-10 w-full items-center gap-2 px-3 py-1.5 text-left outline-none",
        "transition-colors duration-fast ease-out hover:bg-surface-2 focus-visible:shadow-focus-inset",
        highlighted && "bg-surface-2"
      )}
      data-attention-id={item.id}
      data-testid={`attention-row-${item.id}`}
      onClick={onToggleExpand}
      type="button"
      {...hoverProps}
    >
      <span className="shrink-0">
        <AttentionLeadGlyph
          destructive={isDestructiveKind(item.kind)}
          showAmberGlyph={showAmberGlyph}
        />
      </span>
      {item.memberName ? (
        <span className="shrink-0">
          <MemberAvatar name={item.memberName} size={20} />
        </span>
      ) : null}
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate text-small-body leading-snug font-medium text-fg-strong">
          {item.title}
        </span>
        <span className="flex items-center gap-1 truncate text-micro leading-tight text-subtle">
          {item.memberName ? <span>{item.memberName} ·</span> : null}
          <AttentionRelativeTime focusable={false} iso={item.since} />
        </span>
      </span>
      <ChevronRight aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
    </button>
  );
}

function ApprovalAttentionCard({
  item,
  permission,
  index,
  totalOpen,
  highlighted,
  hoverProps,
  onAnswer,
}: {
  item: SwarmAttentionItem;
  permission: NonNullable<SwarmAttentionItem["permission"]>;
  index: number;
  totalOpen: number;
  highlighted: boolean;
  hoverProps: HoverProps;
  onAnswer: (text: string) => void;
}) {
  const memberLabel = item.memberName ?? "Member";
  return (
    <div
      className={cn(
        "p-1 transition-colors duration-fast ease-out",
        highlighted && "bg-surface-2/50"
      )}
      data-attention-id={item.id}
      {...hoverProps}
    >
      <PermissionDockView
        agentName={memberLabel}
        asker={<MemberAvatar name={memberLabel} size={24} />}
        countLabel={totalOpen > 1 ? `${index + 1} of ${totalOpen}` : null}
        decide={decision => onAnswer(decisionLabel(decision))}
        decisionOptions={["allow-once", "allow-always", "reject-once"]}
        isSubmitting={item.status === "sending"}
        origin={
          <span className="flex items-center gap-1 truncate text-micro text-subtle">
            <span>{memberLabel} ·</span>
            <AttentionRelativeTime iso={item.since} />
          </span>
        }
        permission={permission}
        subject={item.permissionSubject ?? null}
        terminalDetail={terminalPermissionDetail(permission.toolName, permission.toolInput)}
      />
    </div>
  );
}

function AttentionActionButton({
  item,
  kind,
  onAction,
  onAnswer,
}: {
  item: SwarmAttentionItem;
  kind: "primary" | "secondary";
  onAction?: AttentionCardProps["onAction"];
  onAnswer: (text: string) => void;
}) {
  const label = kind === "primary" ? item.primaryActionLabel : item.secondaryActionLabel;
  if (!label) return null;
  return (
    <Button
      onClick={() => {
        onAction?.(item, kind);
        onAnswer(label);
      }}
      size="sm"
      type="button"
      variant={kind}
    >
      {label}
    </Button>
  );
}

function OpenAttentionHead({
  item,
  index,
  totalOpen,
  showAmberGlyph,
  onToggleExpand,
}: {
  item: SwarmAttentionItem;
  index: number;
  totalOpen: number;
  showAmberGlyph: boolean;
  onToggleExpand: () => void;
}) {
  const multiple = totalOpen > 1;
  return (
    <Dock.Head className="flex-nowrap items-start gap-2">
      <span className="mt-1 shrink-0">
        <AttentionLeadGlyph
          destructive={isDestructiveKind(item.kind)}
          showAmberGlyph={showAmberGlyph}
        />
      </span>
      {item.memberName ? <MemberAvatar name={item.memberName} size={22} /> : null}
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <Dock.Title className="text-small-body leading-snug">{item.title}</Dock.Title>
        <span className="flex items-center gap-1 text-micro text-subtle">
          {item.memberName ? <span>{item.memberName} ·</span> : null}
          <AttentionRelativeTime iso={item.since} />
        </span>
      </span>
      {multiple ? (
        <Dock.Count className="shrink-0">
          {index + 1} of {totalOpen}
        </Dock.Count>
      ) : null}
      {multiple ? (
        <Button
          aria-label="Fold item"
          className="shrink-0"
          onClick={onToggleExpand}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <ChevronDown aria-hidden="true" className="size-3.5" />
        </Button>
      ) : null}
    </Dock.Head>
  );
}

function OpenAttentionCard({
  hoverProps,
  ...props
}: Omit<AttentionCardProps, "expanded" | "onHover" | "showAmberGlyph"> & {
  showAmberGlyph: boolean;
  hoverProps: HoverProps;
}) {
  const { item, highlighted, draft, onAnswer, onDraftChange, onRetry, onAction } = props;
  return (
    <div
      className={cn(
        "flex flex-col gap-2.5 p-3 transition-colors duration-fast ease-out",
        highlighted && "bg-surface-2/50"
      )}
      data-attention-id={item.id}
      data-testid={`attention-open-${item.id}`}
      {...hoverProps}
    >
      <OpenAttentionHead
        index={props.index}
        item={item}
        onToggleExpand={props.onToggleExpand}
        showAmberGlyph={props.showAmberGlyph}
        totalOpen={props.totalOpen}
      />

      {item.kind === "question" ? (
        <AttentionQuestionBody
          draft={draft}
          item={item}
          onAnswer={onAnswer}
          onDraftChange={onDraftChange}
          onRetry={onRetry}
        />
      ) : (
        <>
          <p className="m-0 text-meta text-muted-foreground">{item.detail}</p>
          <Dock.Actions className="justify-end border-t border-line-soft pt-2.5">
            <AttentionActionButton
              item={item}
              kind="secondary"
              onAction={onAction}
              onAnswer={onAnswer}
            />
            <AttentionActionButton
              item={item}
              kind="primary"
              onAction={onAction}
              onAnswer={onAnswer}
            />
          </Dock.Actions>
        </>
      )}
    </div>
  );
}

export function AttentionCard({
  expanded,
  showAmberGlyph = true,
  onHover,
  ...props
}: AttentionCardProps) {
  const { item, highlighted } = props;
  const hoverProps = attentionHoverProps(item.id, onHover);

  if (item.status === "answered") {
    return <AnsweredAttentionRow highlighted={highlighted} hoverProps={hoverProps} item={item} />;
  }
  if (!expanded) {
    return (
      <CollapsedAttentionRow
        highlighted={highlighted}
        hoverProps={hoverProps}
        item={item}
        onToggleExpand={props.onToggleExpand}
        showAmberGlyph={showAmberGlyph}
      />
    );
  }
  if (item.kind === "approval" && item.permission) {
    return (
      <ApprovalAttentionCard
        highlighted={highlighted}
        hoverProps={hoverProps}
        index={props.index}
        item={item}
        onAnswer={props.onAnswer}
        permission={item.permission}
        totalOpen={props.totalOpen}
      />
    );
  }
  return <OpenAttentionCard {...props} hoverProps={hoverProps} showAmberGlyph={showAmberGlyph} />;
}
