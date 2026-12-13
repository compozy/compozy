import { HttpResponse } from "msw";

import { compozyApiMock } from "@/storybook/openapi-msw";
import type { TranscriptMessage } from "@/systems/session/types";

import { releaseSession, timestamp, workspaceId } from "./swarm-release";

function line(minute: number, role: "user" | "assistant", text: string): TranscriptMessage {
  return {
    id: `pix-${minute}-${role}`,
    role,
    metadata: { timestamp: timestamp(minute) },
    parts: [{ type: "text", text, state: "done" }],
  };
}

function calls(minute: number, tools: string[], failed?: string): TranscriptMessage {
  return {
    id: `pix-${minute}-tools`,
    role: "assistant",
    metadata: { timestamp: timestamp(minute) },
    parts: tools.map((tool, index) => {
      const call = {
        type: `tool-${tool}` as const,
        toolCallId: `pix-${minute}-${index}`,
        input: {},
      };
      return tool === failed
        ? { ...call, state: "output-error" as const, errorText: "Check failed" }
        : { ...call, state: "output-available" as const, output: { ok: true } };
    }),
  };
}

const scripts: Record<string, TranscriptMessage[]> = {
  qa: [
    line(24, "user", "Verify that each Pix order has a single debit before opening traffic."),
    line(25, "assistant", "I’ll compare each retried callback with its bank receipt."),
    calls(26, ["Read", "Grep", "Bash"], "Bash"),
    line(
      27,
      "assistant",
      "Three callbacks appear twice in the journal. Each receipt shows only one debit."
    ),
    calls(29, ["Read", "Grep"]),
    line(30, "assistant", "I asked ledger for the corrected journal. Sign-off is pending."),
  ],
  ledger: [
    line(12, "user", "Match the three duplicate callbacks to their bank receipts."),
    calls(15, ["Read", "Grep", "Bash"], "Bash"),
    line(21, "assistant", "The retry check failed. Duplicate journal rows share a callback ID."),
    line(30, "user", "Reconcile the corrected entries with QA’s sample."),
    calls(31, ["Read", "Grep"]),
    line(
      32,
      "assistant",
      "Two orders reconcile. I’m checking the last callback against its receipt."
    ),
  ],
  deploy: [
    line(24, "user", "Stage Costa at 5% without opening traffic."),
    line(25, "assistant", "I’ll check the deployment lock before staging the route."),
    calls(26, ["Read", "Bash"], "Bash"),
    line(27, "assistant", "The deployment lock is still held. Traffic remains closed."),
  ],
};

export const memberActivityHandlers = [
  compozyApiMock.get(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript",
    ({ params }) => {
      const session = releaseSession(String(params.session_id));
      if (!session || params.workspace_id !== workspaceId) {
        return HttpResponse.json({ error: "Session unavailable" }, { status: 404 });
      }
      const messages = scripts[session.name ?? ""] ?? [];
      return HttpResponse.json({
        entries: messages.map((message, index) => ({
          message,
          start_sequence: index + 1,
          sequence: index + 1,
        })),
        epoch: 1,
        generation: 1,
        has_older: false,
        limit: 24,
        max_sequence: messages.length,
      });
    }
  ),
];
