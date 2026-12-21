import type { UIMessage } from "../types";
import { asRecord, readTerminalEnvelope } from "./session-terminal-tools";

export function toolExitCode(message: UIMessage): number | undefined {
  const result = message.toolResult;
  const raw = asRecord(result?.rawOutput);
  const envelope = readTerminalEnvelope(raw);
  for (const record of [envelope, raw, asRecord(raw.structuredContent), asRecord(result)]) {
    const code = record.exit_code ?? record.exitCode;
    if (typeof code === "number" && Number.isInteger(code)) return code;
  }
  const code = /(?:exited with (?:exit )?code|exit code|exit status)\s*:?\s*(-?\d+)\b/iu.exec(
    result?.error ?? result?.stderr ?? ""
  )?.[1];
  return code === undefined ? undefined : Number(code);
}
