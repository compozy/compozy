import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  REVIEWER_DEFAULT_RUNTIME,
  SAMPLE_ATTACHMENTS,
  createEmptyDraftTab,
  createInitialOpenSides,
} from "../side-chat-v2-shared/fixtures";
import { SideChatSessionWindow } from "../side-chat-v2-shared/session-window-frame";
import {
  useSideChatWorkspace,
  type SideChatWorkspaceInit,
} from "../side-chat-v2-shared/use-side-chat-workspace";

export const meta = definePrototype({
  title: "Draft & active composers",
  spec: "side-chat-v2",
  surface: "S2",
  route: "/sessions/$id",
  roles: ["operator", "viewer"],
  states: [
    { id: "draft-full-composer", label: "Draft tab — full shared composer" },
    {
      id: "draft-agent-override-attachments",
      label: "Draft tab — agent & runtime override + attachments",
    },
    { id: "draft-create-failed", label: "Draft create failed — preserved draft & Retry" },
    { id: "active-full-composer", label: "Active side chat — full composer (no worktree/context)" },
    { id: "active-mcp-popover", label: "Active side chat — MCP status & Check popover" },
    { id: "agent-switch-in-place", label: "In-place agent switch (Send to switch / Switched)" },
    { id: "agent-switch-busy-refusal", label: "Agent switch refused (busy / files)" },
  ],
});

function buildInitForState(state: string): SideChatWorkspaceInit {
  const sides = createInitialOpenSides();

  switch (state) {
    case "draft-agent-override-attachments": {
      const draft = createEmptyDraftTab("draft-override", {
        agentName: "reviewer",
        runtime: { ...REVIEWER_DEFAULT_RUNTIME },
        speed: "fast",
        text: "Review the lock acquisition order in `sqlite-lock-trace.log` before we flip dual-read.",
        attachments: [SAMPLE_ATTACHMENTS[0]!, SAMPLE_ATTACHMENTS[1]!],
      });
      return {
        openSides: sides,
        draftTabs: [draft],
        selection: { kind: "draft", draftId: draft.id },
        mainStatusKind: "working",
      };
    }
    case "draft-create-failed": {
      const draft = createEmptyDraftTab("draft-failed", {
        agentName: "reviewer",
        runtime: { ...REVIEWER_DEFAULT_RUNTIME },
        text: "Inspect the WAL checkpoint flamegraph and trace why p99 spiked.",
        attachments: [SAMPLE_ATTACHMENTS[2]!],
        openingError:
          "Couldn't open the side chat. Attachment staging exceeded remaining batch quota.",
      });
      return {
        openSides: sides,
        draftTabs: [draft],
        selection: { kind: "draft", draftId: draft.id },
        mainStatusKind: "working",
      };
    }
    case "active-full-composer": {
      return {
        openSides: sides,
        selection: { kind: "side", id: "sess-side-lock-order" },
        initialSideDraftText: {
          "sess-side-lock-order":
            "Also check whether `DeleteOwnedSideChainTx` handles archived delegated children.",
        },
        initialSideDraftAttachments: {
          "sess-side-lock-order": [SAMPLE_ATTACHMENTS[1]!],
        },
        mainStatusKind: "working",
      };
    }
    case "active-mcp-popover": {
      return {
        openSides: sides,
        selection: { kind: "side", id: "sess-side-lock-order" },
        initialMcpPopoverOpen: true,
        mainStatusKind: "working",
      };
    }
    case "agent-switch-in-place": {
      return {
        openSides: sides.map(item =>
          item.id === "sess-side-rollback"
            ? {
                ...item,
                switched_from_agent: "general",
              }
            : item
        ),
        selection: { kind: "side", id: "sess-side-rollback" },
        initialAgentSwitchTarget: {
          "sess-side-rollback": "reviewer",
        },
        initialSideDraftText: {
          "sess-side-rollback":
            "Give a second opinion on whether we need a staging dry-run before promoting.",
        },
        mainStatusKind: "working",
      };
    }
    case "agent-switch-busy-refusal": {
      return {
        openSides: sides,
        selection: { kind: "side", id: "sess-side-lock-order" },
        initialAgentSwitchTarget: {
          "sess-side-lock-order": "architect",
        },
        initialAgentSwitchRefusal: {
          "sess-side-lock-order":
            "Another session or subagent is still running for this conversation. Try again when it stops.",
        },
        initialSideDraftText: {
          "sess-side-lock-order": "Switch to Schema Architect for the Goose migration review.",
        },
        mainStatusKind: "working",
      };
    }
    case "draft-full-composer":
    default: {
      const draft = createEmptyDraftTab("draft-1");
      return {
        openSides: sides,
        draftTabs: [draft],
        selection: { kind: "draft", draftId: draft.id },
        mainStatusKind: "working",
      };
    }
  }
}

function ComposersScreen({ state, viewer }: { state: string; viewer: boolean }) {
  const workspace = useSideChatWorkspace(buildInitForState(state));
  return <SideChatSessionWindow viewer={viewer} workspace={workspace} />;
}

export default function SideChatV2ComposersPrototype({ state, role }: PrototypeProps) {
  return (
    <ComposersScreen
      key={`${state}-${role ?? "operator"}`}
      state={state}
      viewer={role === "viewer"}
    />
  );
}
