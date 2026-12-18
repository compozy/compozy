import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { SAMPLE_ATTACHMENTS, createInitialOpenSides } from "../side-chat-v2-shared/fixtures";
import { SideChatSessionWindow } from "../side-chat-v2-shared/session-window-frame";
import {
  useSideChatWorkspace,
  type SideChatWorkspaceInit,
} from "../side-chat-v2-shared/use-side-chat-workspace";

export const meta = definePrototype({
  title: "Subagents & main bridges",
  spec: "side-chat-v2",
  surface: "S5",
  route: "/sessions/$id",
  roles: ["operator", "viewer"],
  states: [
    {
      id: "subagent-delegated-approval",
      label: "Delegated subagent drill-in (child-scoped approval)",
    },
    {
      id: "subagent-provider-native",
      label: "Provider-native subagent drill-in (read-only)",
    },
    { id: "selection-ask-in-side", label: "Main text selection → Ask in side chat" },
    { id: "send-to-main", label: "Side answer → Send to main composer" },
    { id: "btw-with-attachments", label: "Main composer /btw alias + staged attachments" },
  ],
});

function buildInitForState(state: string): SideChatWorkspaceInit {
  const sides = createInitialOpenSides();

  switch (state) {
    case "subagent-provider-native": {
      return {
        openSides: sides,
        selection: { kind: "side", id: "sess-side-backfill" },
        initialSubagentDrillIn: {
          sideId: "sess-side-backfill",
          subagentId: "sub-native-explore",
        },
        mainStatusKind: "working",
      };
    }
    case "selection-ask-in-side": {
      return {
        openSides: sides,
        selection: { kind: "side", id: "sess-side-backfill" },
        mainStatusKind: "working",
      };
    }
    case "send-to-main": {
      return {
        openSides: sides,
        selection: { kind: "side", id: "sess-side-rollback" },
        mainComposerDraft:
          "Before we merge the dual-read adapter, let's document the exact rollback steps:",
        mainStatusKind: "working",
      };
    }
    case "btw-with-attachments": {
      return {
        openSides: sides,
        selection: { kind: "side", id: "sess-side-backfill" },
        mainComposerDraft:
          "/btw Why did the WAL checkpoint latency spike in sqlite-lock-trace.log?",
        mainComposerAttachments: [SAMPLE_ATTACHMENTS[0]!, SAMPLE_ATTACHMENTS[2]!],
        mainStatusKind: "working",
      };
    }
    case "subagent-delegated-approval":
    default: {
      return {
        openSides: sides,
        selection: { kind: "side", id: "sess-side-lock-order" },
        initialSubagentDrillIn: {
          sideId: "sess-side-lock-order",
          subagentId: "sub-lock-audit",
        },
        mainStatusKind: "working",
      };
    }
  }
}

function SubagentsBridgesScreen({ state, viewer }: { state: string; viewer: boolean }) {
  const workspace = useSideChatWorkspace(buildInitForState(state));
  return (
    <SideChatSessionWindow
      showBtwCommandHint={state === "btw-with-attachments"}
      showSelectionToolbar={state === "selection-ask-in-side"}
      viewer={viewer}
      workspace={workspace}
    />
  );
}

export default function SideChatV2SubagentsBridgesPrototype({ state, role }: PrototypeProps) {
  return (
    <SubagentsBridgesScreen
      key={`${state}-${role ?? "operator"}`}
      state={state}
      viewer={role === "viewer"}
    />
  );
}
