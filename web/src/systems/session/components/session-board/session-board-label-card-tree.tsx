import { useLocale } from "@compozy/i18n/react";
import { Button, TreeBranch, TreeBranchNode, cn } from "@compozy/ui";

import { sessionBoardColumns, type SessionBoardPayload } from "../../lib/session-board-contract";
import type { BoardLabelDescendantNode } from "../../lib/session-board-label-tree";
import { getSessionDisplayTitle } from "../../lib/session-display-title";
import { SessionsBoardColumnGlyph } from "./sessions-board-column-glyph";

/** Cap only visual indentation inside narrow Kanban cards so deep descendants stay readable. */
const MAX_VISUAL_INDENT_DEPTH = 6;

export function SessionBoardLabelCardBranch({
  nodes,
  depth = 1,
  onOpen,
}: {
  nodes: readonly BoardLabelDescendantNode[];
  depth?: number;
  onOpen: (session: SessionBoardPayload) => void;
}) {
  const locale = useLocale();

  if (nodes.length === 0) return null;
  const clampIndent = depth > MAX_VISUAL_INDENT_DEPTH;
  return (
    <TreeBranch className={clampIndent ? "pl-0" : undefined}>
      {nodes.map(node => {
        const child = node.session;
        const childStatus = sessionBoardColumns(locale).find(c => c.id === child.board_column);
        return (
          <TreeBranchNode
            key={child.id}
            arm="header"
            className={clampIndent ? "before:hidden after:hidden" : undefined}
          >
            <Button
              type="button"
              size="sm"
              variant="quiet"
              draggable={false}
              data-depth={depth}
              data-context-row={child.listContext ? "true" : undefined}
              data-testid={`board-label-child-${child.id}`}
              title={
                getSessionDisplayTitle(child, undefined, locale) +
                (childStatus ? ` · ${childStatus.label}` : "")
              }
              onPointerDown={event => event.stopPropagation()}
              onClick={event => {
                event.stopPropagation();
                onOpen(child as SessionBoardPayload);
              }}
              className={cn(
                "h-7 w-full justify-start gap-2 px-2 text-eyebrow",
                child.listContext && "text-muted-foreground"
              )}
            >
              {childStatus ? <SessionsBoardColumnGlyph id={childStatus.id} /> : null}
              <span className="min-w-0 flex-1 truncate text-left">
                {getSessionDisplayTitle(child, undefined, locale)}
              </span>
              <span className="sr-only">{childStatus?.label ?? child.state}</span>
            </Button>
            {node.children.length > 0 ? (
              <SessionBoardLabelCardBranch
                nodes={node.children}
                depth={depth + 1}
                onOpen={onOpen}
              />
            ) : null}
          </TreeBranchNode>
        );
      })}
    </TreeBranch>
  );
}
