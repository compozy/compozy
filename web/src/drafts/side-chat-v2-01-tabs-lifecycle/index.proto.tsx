import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  createEmptyDraftTab,
  createInitialOpenSides,
  createOverflowOpenSides,
} from "../side-chat-v2-shared/fixtures";
import { SideChatSessionWindow } from "../side-chat-v2-shared/session-window-frame";
import {
  useSideChatWorkspace,
  type SideChatWorkspaceInit,
} from "../side-chat-v2-shared/hooks/use-side-chat-workspace";

export const meta = definePrototype({
  title: "Side chat switcher & lifecycle",
  spec: "side-chat-v2",
  surface: "S1",
  route: "/sessions/$id",
  roles: ["operator", "viewer"],
  states: [
    { id: "multi-parallel", label: "Side chats in progress" },
    { id: "empty-new", label: "Empty — new side chat draft" },
    { id: "overflow-20", label: "Side chat switcher (24 open side chats)" },
    { id: "inline-rename", label: "Inline rename (F2 / double-click)" },
    { id: "stopped", label: "Stopped side chat (resumes on send)" },
    { id: "closed-popover", label: "Closed popover (Reopen & Delete)" },
    { id: "delete-confirm", label: "Delete confirmation (loss summary)" },
    { id: "delete-family-changed", label: "Delete after a new subagent starts" },
    { id: "promoted-toast", label: "Promoted to session (toast + Open session)" },
    { id: "more-actions-menu", label: "More session actions menu & attention trigger" },
  ],
});

function buildInitForState(state: string): SideChatWorkspaceInit {
  switch (state) {
    case "empty-new": {
      const draft = createEmptyDraftTab("draft-1");
      return {
        openSides: [],
        draftTabs: [draft],
        selection: { kind: "draft", draftId: draft.id },
        mainStatusKind: "working",
      };
    }
    case "overflow-20": {
      const sides = createOverflowOpenSides();
      return {
        initialSwitcherOpen: true,
        openSides: sides,
        selection: { kind: "side", id: sides[0]!.id },
        mainStatusKind: "working",
      };
    }
    case "inline-rename": {
      const sides = createInitialOpenSides();
      return {
        openSides: sides,
        selection: { kind: "side", id: sides[1]!.id },
        initialRenameSideId: sides[1]!.id,
        mainStatusKind: "working",
      };
    }
    case "stopped": {
      const sides = createInitialOpenSides();
      return {
        openSides: sides,
        selection: { kind: "side", id: "sess-side-stopped" },
        mainStatusKind: "finished",
      };
    }
    case "closed-popover": {
      const sides = createInitialOpenSides();
      return {
        openSides: sides,
        selection: { kind: "side", id: sides[0]!.id },
        initialClosedPopoverOpen: true,
        mainStatusKind: "working",
      };
    }
    case "delete-confirm": {
      const sides = createInitialOpenSides();
      return {
        openSides: sides,
        selection: { kind: "side", id: "sess-side-lock-order" },
        initialDeleteSideId: "sess-side-lock-order",
        initialSideDraftText: {
          "sess-side-lock-order": "Also verify the lock order when parent stops asynchronously.",
        },
        mainStatusKind: "working",
      };
    }
    case "delete-family-changed": {
      const sides = createInitialOpenSides();
      return {
        openSides: sides,
        selection: { kind: "side", id: "sess-side-lock-order" },
        initialDeleteSideId: "sess-side-lock-order",
        initialDeleteConflict: {
          updatedSubagentCount: 3,
        },
        initialSideDraftText: {
          "sess-side-lock-order": "Check whether this also removes archived subagents.",
        },
        mainStatusKind: "working",
      };
    }
    case "promoted-toast": {
      const sides = createInitialOpenSides().filter(item => item.id !== "sess-side-rollback");
      return {
        openSides: sides,
        selection: { kind: "side", id: sides[0]!.id },
        initialPromotedBanner: { title: "Rollback plan if dual-read diverges" },
        mainStatusKind: "working",
      };
    }
    case "more-actions-menu": {
      const sides = createInitialOpenSides();
      return {
        openSides: sides,
        panelOpen: false,
        initialMoreActionsOpen: true,
        mainStatusKind: "needs-approval",
      };
    }
    case "multi-parallel":
    default: {
      const sides = createInitialOpenSides();
      return {
        openSides: sides,
        selection: { kind: "side", id: "sess-side-backfill" },
        mainStatusKind: "working",
      };
    }
  }
}

function SideChatLifecycleScreen({ state, viewer }: { state: string; viewer: boolean }) {
  const workspace = useSideChatWorkspace(buildInitForState(state));
  return <SideChatSessionWindow viewer={viewer} workspace={workspace} />;
}

export default function SideChatV2TabsLifecyclePrototype({ state, role }: PrototypeProps) {
  return (
    <SideChatLifecycleScreen
      key={`${state}-${role ?? "operator"}`}
      state={state}
      viewer={role === "viewer"}
    />
  );
}
