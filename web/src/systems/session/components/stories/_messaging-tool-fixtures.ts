import type { UIMessage } from "@/systems/session/types";

export const queuedSessionPromptFixture: UIMessage = {
  id: "billing-send",
  role: "tool_result",
  content: "",
  timestamp: Date.parse("2026-10-09T11:12:00Z"),
  toolName: "compozy__session_prompt",
  toolInput: {
    session_id: "sess-billing",
    message: "Can you confirm the retry limit before we ship?",
    notify_on_complete: true,
  },
  toolResult: {
    rawOutput: {
      prompt: {
        status: "queued",
        disposition: "queued",
        delivery: "after_turn",
        target_session_id: "sess-billing",
        reply_watch: { id: "rw-billing", state: "armed" },
      },
    },
  },
};

export const runningDelegationFixture: UIMessage = {
  id: "billing-delegate",
  role: "tool_result",
  content: "",
  timestamp: Date.parse("2026-10-09T11:13:00Z"),
  toolName: "compozy__subagent_delegate",
  toolInput: {
    title: "Audit payment webhooks",
    task: "Check retries when a charge times out.",
  },
  toolResult: {
    rawOutput: {
      structured: {
        subagent_id: "sub-billing",
        status: "running",
        progress: "Reviewing duplicate charge handling.",
      },
    },
  },
};

export const failedSessionPromptFixture: UIMessage = {
  id: "review-failed",
  role: "tool_result",
  content: "",
  timestamp: Date.parse("2026-10-09T11:14:00Z"),
  toolName: "compozy__session_prompt",
  toolInput: { session_id: "sess-release", message: "Review the release notes." },
  toolError: true,
  toolResult: { error: "The release session is archived." },
};
