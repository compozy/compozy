// Suite: Kanban label card nested descendant display tree (#100, _uiux.md §F, UT-007)
// Invariant: Board label cards reuse the shared session display hierarchy (continuations,
//            spawned children, and subagents), count only direct children when rollup is absent,
//            and render nested branches in parent->child order even when a grandchild has a higher
//            ID and arrives before its context-only parent.
// Owning layer: component (systems/session/components/session-board)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { UIProvider } from "@compozy/ui";

import type { SessionBoardPayload } from "../../lib/session-board-contract";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionPayload } from "../../types";
import { SessionBoardLabelCard } from "../session-board/session-board-label-card";

function makeBoardSession(
  id: string,
  overrides: Partial<SessionBoardPayload> = {}
): SessionBoardPayload {
  return {
    ...primarySessionFixture,
    id,
    name: id,
    board_column: "working",
    ...overrides,
  };
}

describe("SessionBoardLabelCard nested display tree (#100, UT-007)", () => {
  it("Should count only direct children without rollup and expand a 3-level tree with parent before higher-ID grandchild via keyboard", async () => {
    const user = userEvent.setup();
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });

    const root = makeBoardSession("sess-root", {
      name: "Root thread",
      label_root_id: "sess-root",
      label_revision: "r1",
      children: undefined,
    });
    // Adverse ordering: grandchild has a lexicographically higher ID ("sess-zzz-grandchild") and
    // arrives BEFORE its context-only parent ("sess-aaa-child") in the flat descendants list.
    const grandchild: SessionPayload = makeBoardSession("sess-zzz-grandchild", {
      name: "Deep grandchild hit",
      label_root_id: "sess-root",
      lineage: { parent_session_id: "sess-aaa-child" } as SessionPayload["lineage"],
    });
    const middleParentContext: SessionPayload = makeBoardSession("sess-aaa-child", {
      name: "Intermediate parent context",
      label_root_id: "sess-root",
      listContext: true,
      lineage: { parent_session_id: "sess-root" } as SessionPayload["lineage"],
    });

    const onOpen = vi.fn();
    const onDragStartCard = vi.fn();

    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionBoardLabelCard
            root={root}
            descendants={[grandchild, middleParentContext]}
            computerId="local"
            columns={[]}
            planMoveToColumn={() => ({ kind: "noop" })}
            onMoveToColumn={vi.fn()}
            onDragStartCard={onDragStartCard}
            onOpen={onOpen}
          />
        </UIProvider>
      </QueryClientProvider>
    );

    // Without rollup, disclosure counts ONLY direct children (1), not all descendants (2).
    const toggle = screen.getByTestId("board-label-card-children-toggle-sess-root");
    expect(toggle).toHaveAccessibleName("Expand 1 child session for Root thread");
    expect(toggle).toHaveAttribute("aria-expanded", "false");

    // Keyboard Enter expands the nested tree without opening root or starting drag.
    toggle.focus();
    await user.keyboard("{Enter}");
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(onOpen).not.toHaveBeenCalled();
    expect(onDragStartCard).not.toHaveBeenCalled();

    const list = screen.getByTestId("board-label-card-children-list-sess-root");
    const childBtn = within(list).getByTestId("board-label-child-sess-aaa-child");
    const grandchildBtn = within(list).getByTestId("board-label-child-sess-zzz-grandchild");

    // Parent context renders at depth 1 and precedes grandchild at depth 2 inside its nested TreeBranchNode.
    expect(childBtn).toHaveAttribute("data-depth", "1");
    expect(childBtn).toHaveAttribute("data-context-row", "true");
    expect(grandchildBtn).toHaveAttribute("data-depth", "2");
    expect(
      Boolean(childBtn.compareDocumentPosition(grandchildBtn) & Node.DOCUMENT_POSITION_FOLLOWING)
    ).toBe(true);
    const childTreeNode = childBtn.closest('[data-slot="tree-branch-node"]');
    expect(childTreeNode).not.toBeNull();
    expect(childTreeNode!.contains(grandchildBtn)).toBe(true);

    // Descendants remain navigable and carry no drag handles or label editors.
    expect(childBtn).toHaveAttribute("draggable", "false");
    expect(grandchildBtn).toHaveAttribute("draggable", "false");
    await user.click(grandchildBtn);
    expect(onOpen).toHaveBeenCalledWith(expect.objectContaining({ id: "sess-zzz-grandchild" }));

    qc.clear();
  });

  it("Should nest continued children via tree_parent_session_id and delegated subagents under their parent", async () => {
    const user = userEvent.setup();
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });

    const root = makeBoardSession("sess-root", {
      name: "Orchestrator",
      label_root_id: "sess-root",
      children: {
        total: 1,
        working: 1,
        needs_you: 0,
        waiting: 0,
        in_review: 0,
        done: 0,
      },
    });
    const subagent: SessionPayload = makeBoardSession("sess-subagent-9", {
      name: "Research subagent",
      label_root_id: "sess-root",
      lineage: {
        parent_session_id: "sess-child-cont",
        spawn_role: "subagent",
      } as SessionPayload["lineage"],
    });
    const continuedChild: SessionPayload = makeBoardSession("sess-child-cont", {
      name: "Continued worker",
      label_root_id: "sess-root",
      tree_parent_session_id: "sess-root",
      lineage: {
        kind: "continue",
        parent_session_id: "sess-child-old",
      } as SessionPayload["lineage"],
    });

    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionBoardLabelCard
            root={root}
            descendants={[subagent, continuedChild]}
            computerId="local"
            columns={[]}
            planMoveToColumn={() => ({ kind: "noop" })}
            onMoveToColumn={vi.fn()}
            onOpen={vi.fn()}
          />
        </UIProvider>
      </QueryClientProvider>
    );

    const toggle = screen.getByTestId("board-label-card-children-toggle-sess-root");
    await user.click(toggle);

    const contBtn = screen.getByTestId("board-label-child-sess-child-cont");
    const subBtn = screen.getByTestId("board-label-child-sess-subagent-9");
    expect(contBtn).toHaveAttribute("data-depth", "1");
    expect(subBtn).toHaveAttribute("data-depth", "2");
    expect(contBtn.closest('[data-slot="tree-branch-node"]')!.contains(subBtn)).toBe(true);

    qc.clear();
  });
});
