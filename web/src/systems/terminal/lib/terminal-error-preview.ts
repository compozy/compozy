import type { ComputerId } from "@/lib/computer-scope";
import {
  fetchTerminalJournal,
  fetchTerminalJournalOutput,
  TerminalApiError,
  TerminalProtocolError,
} from "../adapters/terminal-api";

export interface TerminalFailure {
  terminalId: string | null;
  commandId?: string;
  command: string;
  profile: string;
  code: number | null;
}

type Preview = { state: "denied" } | { state: "ready"; command: string; output: string };

interface PreviewSource {
  workspaceId: string;
  computerId?: ComputerId;
}

/**
 * This read belongs to one preview. Never reuse a cached tail or substitute the
 * current screen. A terminal may have run other commands since this failure.
 */
export async function readTerminalErrorPreview(
  { workspaceId, computerId }: PreviewSource,
  failure: TerminalFailure,
  signal: AbortSignal
): Promise<Preview> {
  const scope = { profile: failure.profile };
  let { command, commandId } = failure;
  try {
    if (!commandId && failure.terminalId) {
      const page = await fetchTerminalJournal(
        workspaceId,
        { terminalId: failure.terminalId, limit: 1 },
        scope,
        null,
        signal,
        computerId
      );
      const latest = page.entries[0];
      if (
        latest &&
        latest.terminal_id === failure.terminalId &&
        latest.profile_name === failure.profile &&
        latest.exit_code === failure.code
      ) {
        command = latest.command;
        commandId = latest.command_id;
      }
    }
    signal.throwIfAborted();
    const output = commandId
      ? await fetchTerminalJournalOutput(workspaceId, commandId, scope, signal, computerId)
      : "";
    return { state: "ready", command, output };
  } catch (error) {
    if (
      (error instanceof TerminalApiError || error instanceof TerminalProtocolError) &&
      [401, 403].includes(error.status)
    ) {
      return { state: "denied" };
    }
    return { state: "ready", command, output: "" };
  }
}
