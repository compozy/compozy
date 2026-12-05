import type { HTMLAttributes, MouseEvent, ReactElement } from "react";
import type { ComputerId } from "@/lib/computer-scope";

import { StateGlyph, TreeBranchNode, cn } from "@compozy/ui";

import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";

import { useSubagentDrawerSelected } from "../../hooks/use-subagent-drawer-selected";
import { SESSION_TONE_WORD_CLASS } from "../../lib/session-badge-classes";
import { SubagentElapsed } from "../subagents/subagent-elapsed";
import { subagentDisplay, type SubagentDisplay } from "../subagents/subagent-format";
import { subagentRuntimeWords } from "../subagents/subagent-row-format";
import type { SubagentView } from "../subagents/types";
import { SessionListAgentMark } from "./session-list-agent-mark";
import type { SessionRowSelection } from "../../hooks/use-session-selection";
import { sessionSelectionGesture } from "../../lib/session-selection-gesture";
import { SessionListSubagentMenu, type SubagentRowVerbs } from "./session-list-subagent-menu";
import { SessionRowCheckbox } from "./session-list-row-parts";
import { SessionSelectionContextItems } from "./session-list-selection-menu";
import { SessionListProviderMark } from "./session-list-provider-mark";
import { SESSION_ROW_MARK_TOOLTIP_DELAY, SUBAGENT_ROW_FRAME } from "./session-list-row-frame";

/** A delegated row's place in the rail's bulk selection. */
export interface SubagentRowSelection {
  /** The row's selection key (`subagentSelectionKey`). */
  key: string;
  selection: SessionRowSelection;
}

/**
 * One direct subagent on its parent's rail; `SessionListSubagentBranch` pages and opens them. A
 * delegated row joins the bulk selection with the session rows' gestures: the checkbox,
 * ⌘/Ctrl-click, Shift-click, and a context menu that offers the selection's verbs inside a
 * multi-selection. A provider-native row is never selectable.
 */
export function SessionListSubagentRow({
  subagent,
  current,
  onOpen,
  verbs,
  bulk,
  menuTestId,
  workspace,
  workspaceId,
  computerId,
  profile,
  testIdPrefix = "session-sidebar",
}: {
  subagent: SubagentView;
  current: boolean;
  workspace?: string;
  workspaceId?: string;
  computerId?: ComputerId;
  profile?: string;
  onOpen?: (event: MouseEvent<HTMLButtonElement>) => void;
  /** The row's own verbs; absent ones are hidden. */
  verbs?: SubagentRowVerbs;
  /** The list's bulk selection; absent leaves the row unselectable. */
  bulk?: SubagentRowSelection;
  /** The right-click trigger's test id; the row derives its menu items from it. */
  menuTestId?: string;
  testIdPrefix?: string;
}) {
  const drawerSelected = useSubagentDrawerSelected(subagent.id, workspaceId, computerId);
  const selection = bulk?.selection;
  const checked = bulk ? (selection?.selectedIds.has(bulk.key) ?? false) : false;
  const selected = drawerSelected || checked;
  const selectionVerbs =
    checked && selection?.verbs && selection.verbs.count > 1 ? selection.verbs : null;
  const display = subagentDisplay(subagent);
  const word = display.word;
  const identity = useAgentIdentityView(subagent.runtime.agent ?? "", { workspace, profile });
  const runtime = subagentRuntimeWords(subagent, identity.label);
  const body = (
    <>
      {/* The mark sits on the title line, where the branch elbow lands, not between both lines. */}
      <span
        className={cn(
          "flex h-5 items-center justify-center self-start",
          // The selection checkbox takes the mark's place on hover, focus, and in a selection.
          bulk &&
            "transition-opacity duration-fast motion-reduce:transition-none group-hover/session-row:opacity-0 group-focus-within/session-row:opacity-0",
          bulk && selection?.mode && "opacity-0"
        )}
      >
        <StateGlyph size="sm" state={display.glyph} />
      </span>
      <span className="flex min-w-0 flex-col">
        <span className="truncate">{subagent.title}</span>
        <SubagentRowWho
          display={display}
          subagent={subagent}
          identity={identity}
          runtime={runtime}
        />
      </span>
      <SubagentElapsed className="self-start leading-5" clock={display.clock} />
    </>
  );
  const rowClass = cn(SUBAGENT_ROW_FRAME, (current || selected) && "bg-selected");
  const resolvedMenuTestId = menuTestId ?? `session-subagent-menu-${subagent.id}`;
  const menu = (row: ReactElement<HTMLAttributes<HTMLElement>>) => (
    <SessionListSubagentMenu
      subagent={subagent}
      menuTestId={resolvedMenuTestId}
      verbs={verbs}
      render={row}
      selectionMenu={
        selectionVerbs ? (
          <SessionSelectionContextItems
            testId={`${testIdPrefix}-selection-menu`}
            verbs={selectionVerbs}
          />
        ) : undefined
      }
    />
  );
  const activate = (event: MouseEvent<HTMLButtonElement>) => {
    if (bulk) {
      const gesture = sessionSelectionGesture(event, bulk.selection.mode);
      if (gesture === "range") return bulk.selection.toggleRange(bulk.key);
      if (gesture === "toggle") return bulk.selection.toggle(bulk.key);
    }
    onOpen?.(event);
  };

  return (
    <TreeBranchNode
      data-slot="session-subagent-row"
      data-status={subagent.status}
      data-state={display.glyph}
      data-selected={checked ? "true" : undefined}
      className={bulk ? "group/session-row" : undefined}
      // Finder's retarget: a context click outside the selection selects that row alone.
      onContextMenu={
        bulk && selection?.mode && !checked ? () => selection.selectOnly(bulk.key) : undefined
      }
    >
      {bulk && selection ? (
        <SessionRowCheckbox
          title={subagent.title}
          sessionId={bulk.key}
          selected={checked}
          selection={selection}
        />
      ) : null}
      {onOpen || bulk
        ? menu(
            <button
              type="button"
              className={cn(
                rowClass,
                "transition-colors hover:bg-surface-2 focus-visible:shadow-focus-ring"
              )}
              aria-label={`Open ${subagent.title} · ${runtime.label}`}
              aria-description={word}
              aria-current={current || drawerSelected ? "true" : undefined}
              onClick={activate}
            >
              {body}
            </button>
          )
        : menu(
            <div className={rowClass}>
              {body}
              <span className="sr-only">{word}</span>
            </div>
          )}
    </TreeBranchNode>
  );
}

/**
 * Line 2 in the session rows' grammar: the agent's face and the provider mark, which name
 * themselves on a resting hover, then the model, or the needs-you words in its place.
 */
function SubagentRowWho({
  subagent,
  display,
  identity,
  runtime,
}: {
  subagent: SubagentView;
  display: SubagentDisplay;
  identity: ReturnType<typeof useAgentIdentityView>;
  runtime: ReturnType<typeof subagentRuntimeWords>;
}) {
  const { agent, provider } = subagent.runtime;
  const { modelLabel, label } = runtime;
  const needsYou = display.tone === "attention" || display.tone === "destructive";
  return (
    <span className="flex min-w-0 items-center gap-1 text-transcript-meta text-muted-foreground">
      {agent ? (
        <SessionListAgentMark
          appearance={identity.appearance}
          label={identity.label}
          sessionId={subagent.id}
        />
      ) : null}
      <SessionListProviderMark
        delay={SESSION_ROW_MARK_TOOLTIP_DELAY}
        runtime={provider ? { provider, label } : null}
        sessionId={subagent.id}
      />
      <span className="sr-only">{label}</span>
      {needsYou ? (
        <NeedsYouWord display={display} />
      ) : modelLabel ? (
        <span aria-hidden="true" className="min-w-0 shrink truncate text-fg-2">
          {modelLabel}
        </span>
      ) : null}
    </span>
  );
}

/** The words a row keeps, in the model's place: the subagent waits for you or failed. */
function NeedsYouWord({ display }: { display: SubagentDisplay }) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        "min-w-0 truncate",
        SESSION_TONE_WORD_CLASS[display.tone === "attention" ? "attn" : "destructive"]
      )}
    >
      {display.word}
    </span>
  );
}
