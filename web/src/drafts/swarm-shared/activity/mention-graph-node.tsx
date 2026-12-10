/**
 * Custom XYFlow mention node in three densities: regular, compact, and 24 px-on-screen
 * avatar-only. Each node is a focusable button that selects its member on Enter or Space.
 * Dimmed state lowers contrast via muted text and border tokens (never low node opacity) so
 * unselected elements stay legible in both light and dark themes.
 */
import { Handle, Position, type NodeProps } from "@xyflow/react";
import type { KeyboardEvent } from "react";

import {
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
  type AgentAvatarState,
  type StateGlyphState,
} from "@compozy/ui";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import type { MentionFlowNode } from "./graph-model";

type MentionNodeData = MentionFlowNode["data"];

function nodeGlyphState(state: MentionNodeData["state"]): StateGlyphState | null {
  if (state === "operator") return null;
  if (state === "needs_answer" || state === "needs_approval") return "attention";
  if (state === "failed" || state === "stuck") return "failed";
  if (state === "working") return "running";
  if (state === "waiting_on") return "delegated";
  if (state === "retired") return "stopped";
  return "idle";
}

function nodeAvatarState(state: MentionNodeData["state"]): AgentAvatarState | undefined {
  if (state === "operator") return undefined;
  if (state === "needs_answer" || state === "needs_approval") return "needs-you";
  if (state === "failed" || state === "stuck") return "failed";
  if (state === "working") return "working";
  return "idle";
}

function nodeSurfaceClass(data: MentionNodeData): string {
  if (data.dimmed) return "border-line-soft bg-canvas shadow-none";
  if (data.state === "needs_answer" || data.state === "needs_approval") {
    return "border-attn/60 bg-canvas-soft shadow-card";
  }
  if (data.state === "failed" || data.state === "stuck") {
    return "border-destructive/50 bg-canvas-soft shadow-card";
  }
  if (data.selected) return "border-line-strong bg-selected shadow-card";
  if (data.role === "lead") return "border-line-strong bg-canvas-soft shadow-card";
  return "border-line bg-canvas-soft shadow-card";
}

function mentionCountLabel(total: number): string {
  return `${total} ${total === 1 ? "mention" : "mentions"}`;
}

/** Focus, blur, and Enter/Space selection shared by every node density; keydown owns activation. */
function nodeHandlers(data: MentionNodeData) {
  return {
    onBlur: () => data.onFocusNode?.(null),
    onFocus: () => data.onFocusNode?.(data.name),
    onKeyDown: (event: KeyboardEvent<HTMLButtonElement>) => {
      if (event.key !== "Enter" && event.key !== " ") return;
      event.preventDefault();
      event.stopPropagation();
      data.onSelectNode?.(data.name);
    },
  };
}

function NodeHandles() {
  return (
    <>
      <Handle
        className="pointer-events-none opacity-0"
        id="target-top"
        position={Position.Top}
        type="target"
      />
      <Handle
        className="pointer-events-none opacity-0"
        id="source-top"
        position={Position.Top}
        type="source"
      />
      <Handle
        className="pointer-events-none opacity-0"
        id="source-bottom"
        position={Position.Bottom}
        type="source"
      />
      <Handle
        className="pointer-events-none opacity-0"
        id="target-bottom"
        position={Position.Bottom}
        type="target"
      />
    </>
  );
}

function NodeAvatar({ data, size }: { data: MentionNodeData; size: number }) {
  return (
    <AgentAvatar
      appearance={{
        avatar: "generated",
        seed: data.role === "operator" ? "operator-you" : data.name,
      }}
      label={data.displayName}
      quietIdle
      size={size}
      state={nodeAvatarState(data.state)}
      still={data.reducedMotion || data.state !== "working"}
    />
  );
}

function NodeCountTooltip({ data }: { data: MentionNodeData }) {
  return (
    <TooltipContent side="top">
      <span className="font-medium text-fg-strong">{data.displayName}</span>
      <span className="ml-1.5 text-subtle tabular-nums">
        {mentionCountLabel(data.totalMentions)}
      </span>
    </TooltipContent>
  );
}

function FloatingNodeLabel({ data }: { data: MentionNodeData }) {
  return (
    <span
      className={cn(
        "pointer-events-none absolute top-full left-1/2 z-20 mt-1 rounded-xxs border px-1.5 py-0.5 text-micro leading-none font-medium whitespace-nowrap",
        data.dimmed
          ? "border-line-soft bg-canvas text-muted-foreground"
          : "border-line bg-elevated text-fg-strong shadow-card"
      )}
      data-slot="mention-node-floating-label"
      style={{
        transform: `translateX(-50%) scale(${data.labelScale.toFixed(2)})`,
        transformOrigin: "top center",
      }}
    >
      {data.displayName}
    </span>
  );
}

function AvatarOnlyMentionNode({ data }: { data: MentionNodeData }) {
  const tileSize = Math.max(32, data.avatarSize + 6);
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            aria-label={`${data.displayName}, ${mentionCountLabel(data.totalMentions)}`}
            className={cn(
              "relative flex items-center justify-center overflow-visible rounded-full border outline-none transition-colors duration-fast ease-out focus-visible:shadow-focus-ring",
              nodeSurfaceClass(data),
              data.retired && "border-dashed"
            )}
            data-avatar-only="true"
            data-dim={data.dimmed ? "true" : undefined}
            data-node-name={data.name}
            data-slot="mention-graph-node"
            type="button"
            style={{ width: tileSize, height: tileSize }}
            tabIndex={0}
            {...nodeHandlers(data)}
          />
        }
      >
        <NodeHandles />
        <span className={data.dimmed ? "opacity-75" : undefined}>
          <NodeAvatar data={data} size={data.avatarSize} />
        </span>
        {data.showName ? <FloatingNodeLabel data={data} /> : null}
      </TooltipTrigger>
      <NodeCountTooltip data={data} />
    </Tooltip>
  );
}

function CompactMentionNode({ data }: { data: MentionNodeData }) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            className={cn(
              "relative flex h-[48px] w-[60px] flex-col items-center justify-center gap-0.5 rounded-md border px-1 outline-none transition-colors duration-fast ease-out focus-visible:shadow-focus-ring",
              nodeSurfaceClass(data),
              data.retired && "border-dashed"
            )}
            data-compact="true"
            data-dim={data.dimmed ? "true" : undefined}
            data-node-name={data.name}
            data-slot="mention-graph-node"
            type="button"
            tabIndex={0}
            {...nodeHandlers(data)}
          />
        }
      >
        <NodeHandles />
        <span className={data.dimmed ? "opacity-75" : undefined}>
          <NodeAvatar data={data} size={24} />
        </span>
        <span
          className={cn(
            "w-full truncate text-center text-micro leading-tight font-medium",
            data.dimmed ? "text-muted-foreground" : "text-fg-strong"
          )}
        >
          {data.displayName}
        </span>
      </TooltipTrigger>
      <NodeCountTooltip data={data} />
    </Tooltip>
  );
}

function NodeStateLine({ data }: { data: MentionNodeData }) {
  const glyph = nodeGlyphState(data.state);
  let mark = null;
  if (data.role === "lead") {
    mark = <span>Lead</span>;
  } else if (glyph) {
    mark = (
      <StateGlyph size="sm" state={glyph} still={data.reducedMotion || data.state !== "working"} />
    );
  }
  return (
    <span className="flex items-center gap-1 text-micro leading-tight text-subtle tabular-nums">
      {mark}
      <span>{data.totalMentions}</span>
    </span>
  );
}

function RegularMentionNode({ data }: { data: MentionNodeData }) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            className={cn(
              "relative flex h-[40px] w-[98px] items-center gap-1.5 rounded-md border px-2 outline-none transition-colors duration-fast ease-out focus-visible:shadow-focus-ring",
              nodeSurfaceClass(data),
              data.retired && "border-dashed"
            )}
            data-dim={data.dimmed ? "true" : undefined}
            data-node-name={data.name}
            data-slot="mention-graph-node"
            type="button"
            tabIndex={0}
            {...nodeHandlers(data)}
          />
        }
      >
        <NodeHandles />
        <span className={data.dimmed ? "shrink-0 opacity-75" : "shrink-0"}>
          <NodeAvatar data={data} size={20} />
        </span>
        <span className="flex min-w-0 flex-1 flex-col">
          <span
            className={cn(
              "truncate text-small-body leading-tight font-medium",
              data.dimmed ? "text-muted-foreground" : "text-fg-strong"
            )}
          >
            {data.displayName}
          </span>
          <NodeStateLine data={data} />
        </span>
      </TooltipTrigger>
      <TooltipContent side="top">
        {data.displayName} · {mentionCountLabel(data.totalMentions)}
      </TooltipContent>
    </Tooltip>
  );
}

export function MentionGraphNode({ data }: NodeProps<MentionFlowNode>) {
  if (data.avatarOnly) return <AvatarOnlyMentionNode data={data} />;
  if (data.compact) return <CompactMentionNode data={data} />;
  return <RegularMentionNode data={data} />;
}
