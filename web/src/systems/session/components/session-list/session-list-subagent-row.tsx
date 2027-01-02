import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import type { HTMLAttributes, ReactElement, ReactNode } from "react";
import type { ComputerId } from "@/lib/computer-scope";

import { StateGlyph, TreeBranchNode, cn } from "@compozy/ui";

import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";

import { useSubagentDisplay } from "../../hooks/use-subagent-display";
import { useSubagentDrawerSelected } from "../../hooks/use-subagent-drawer-selected";
import { SESSION_TONE_WORD_CLASS } from "../../lib/session-badge-classes";
import { SubagentElapsed } from "../subagents/subagent-elapsed";
import { subagentWaitsForQuota, type SubagentDisplay } from "../subagents/subagent-format";
import { SubagentComputerTag } from "../subagents/subagent-computer-tag";
import { subagentStateDescription } from "../subagents/subagent-remote-state";
import { subagentRuntimeWords } from "../subagents/subagent-row-format";
import type { SubagentView } from "../subagents/types";
import { SessionListAgentMark } from "./session-list-agent-mark";
import {
  useSubagentRowSelection,
  type OpenRow,
  type SubagentRowSelection,
} from "../../hooks/use-subagent-row-selection";
import { SessionListSubagentMenu, type SubagentRowVerbs } from "./session-list-subagent-menu";
import { SessionRowCheckbox } from "./session-list-row-parts";
import { SessionSelectionContextItems } from "./session-list-selection-menu";
import { SessionListProviderMark } from "./session-list-provider-mark";
import {
  SESSION_BRANCH_NODE_FRAME,
  SESSION_ROW_MARK_TOOLTIP_DELAY,
  SUBAGENT_ROW_FRAME,
} from "./session-list-row-frame";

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
  onOpen?: OpenRow;
  /** The row's own verbs; absent ones are hidden. */
  verbs?: SubagentRowVerbs;
  /** The list's bulk selection; absent leaves the row unselectable. */
  bulk?: SubagentRowSelection;
  /** The right-click trigger's test id; the row derives its menu items from it. */
  menuTestId?: string;
  testIdPrefix?: string;
}) {
  const locale = useLocale();

  const drawerSelected = useSubagentDrawerSelected(subagent.id, workspaceId, computerId);
  const rowSelection = useSubagentRowSelection(bulk);
  const display = useSubagentDisplay(subagent);
  const identity = useAgentIdentityView(subagent.runtime.agent ?? "", { workspace, profile });
  const runtime = subagentRuntimeWords(subagent, identity.label);
  const highlighted = current || drawerSelected || rowSelection.checked;
  const trigger = subagentRowTrigger({
    label: m.session_sidebar_open_title_label(
      { title: subagent.title, label: runtime.label },
      { locale }
    ),
    word: subagentStateDescription(subagent, display.word, locale),
    highlighted,
    current: current || drawerSelected,
    // Only a row that opens is a button; a pending child with no drawer host selects through its
    // checkbox and advertises no open action.
    onActivate: onOpen && rowSelection.activate(onOpen),
    children: (
      <>
        <SubagentRowGlyph
          display={display}
          selectable={bulk !== undefined}
          selecting={rowSelection.selecting}
        />
        <span className="flex min-w-0 flex-col gap-1">
          <span
            className={cn(
              "truncate leading-5 font-medium",
              (display.tone === "attention" || display.tone === "destructive") && "font-semibold"
            )}
            title={subagent.title}
          >
            {subagent.title}
          </span>
          <SubagentRowWho
            display={display}
            subagent={subagent}
            identity={identity}
            runtime={runtime}
          />
        </span>
        <SubagentElapsed
          className="self-start font-sans text-eyebrow leading-5"
          clock={display.clock}
        />
      </>
    ),
  });

  return (
    <TreeBranchNode
      data-slot="session-subagent-row"
      data-status={subagent.status}
      data-state={display.glyph}
      data-selected={rowSelection.checked ? "true" : undefined}
      className={cn(SESSION_BRANCH_NODE_FRAME, bulk && "group/session-row")}
      onContextMenu={rowSelection.retarget}
    >
      {bulk ? (
        <SessionRowCheckbox
          title={subagent.title}
          sessionId={bulk.key}
          selected={rowSelection.checked}
          selection={bulk.selection}
        />
      ) : null}
      <SessionListSubagentMenu
        subagent={subagent}
        menuTestId={menuTestId ?? `session-subagent-menu-${subagent.id}`}
        verbs={verbs}
        render={trigger}
        selectionMenu={
          rowSelection.selectionVerbs ? (
            <SessionSelectionContextItems
              testId={`${testIdPrefix}-selection-menu`}
              verbs={rowSelection.selectionVerbs}
            />
          ) : undefined
        }
      />
    </TreeBranchNode>
  );
}

/** The status mark on the title line; the selection checkbox takes its place in a selection. */
function SubagentRowGlyph({
  display,
  selectable,
  selecting,
}: {
  display: SubagentDisplay;
  selectable: boolean;
  selecting: boolean;
}) {
  return (
    // The mark sits on the title line, where the branch elbow lands, not between both lines.
    <span
      className={cn(
        "flex h-5 items-center justify-center self-start",
        selectable &&
          "transition-opacity duration-fast motion-reduce:transition-none group-hover/session-row:opacity-0 group-focus-within/session-row:opacity-0",
        selectable && selecting && "opacity-0"
      )}
    >
      <StateGlyph size="sm" state={display.glyph} still={display.still} />
    </span>
  );
}

/**
 * The menu's trigger element: a button when the row opens or selects, else plain text with its
 * status word. An element, not a component, so the menu merges its props and ref into it.
 */
function subagentRowTrigger({
  label,
  word,
  highlighted,
  current,
  onActivate,
  children,
}: {
  label: string;
  word: string;
  highlighted: boolean;
  current: boolean;
  onActivate?: OpenRow;
  children: ReactNode;
}): ReactElement<HTMLAttributes<HTMLElement>> {
  const rowClass = cn(SUBAGENT_ROW_FRAME, highlighted && "bg-selected");
  if (!onActivate) {
    return (
      <div className={rowClass}>
        {children}
        <span className="sr-only">{word}</span>
      </div>
    );
  }
  return (
    <button
      type="button"
      className={cn(
        rowClass,
        "transition-colors hover:bg-surface-2 focus-visible:shadow-focus-inset"
      )}
      aria-label={label}
      aria-description={word}
      aria-current={current ? "true" : undefined}
      onClick={onActivate}
    >
      {children}
    </button>
  );
}

/**
 * Line 2 in the session rows' grammar: the agent's face and the provider mark, which name
 * themselves on a resting hover, then the model, or the words of a needs-you or quota wait in its
 * place. A subagent on another computer names that computer and its state.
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
  const keepsWord =
    !needsYou &&
    Boolean(
      subagent.attention_acknowledged || subagentWaitsForQuota(subagent) || subagent.computer
    );
  return (
    <span className="flex min-w-0 items-center gap-1.5 text-eyebrow text-muted-foreground">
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
      <SubagentComputerTag className="max-w-1/2 shrink-0" subagent={subagent} />
      {keepsWord ? (
        <span
          aria-hidden="true"
          className={cn("min-w-0 truncate", display.tone === "unconfirmed" && "text-subtle")}
          title={display.word}
        >
          {display.word}
        </span>
      ) : needsYou ? (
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
