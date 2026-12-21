import { toolArguments, toolIdentity, mcpServerName } from "../../lib/tool-identity";
import { StructuredToolContent } from "./structured-tool-content";
import type { UIMessage } from "../../types";
import { BashContent } from "./bash-content";
import { ReadContent } from "./read-content";
import { WriteContent } from "./write-content";
import { EditContent } from "./edit-content";
import { SearchContent } from "./search-content";
import { GenericContent } from "./generic-content";
import { TodoContent } from "./todo-content";
import { TerminalContent } from "./terminal-content";

/** Input and result fields the Bash view renders; anything else needs the generic view. */
const BASH_INPUT_FIELDS = new Set(["command"]);
const BASH_RESULT_FIELDS = new Set(["stdout", "stderr", "content", "error"]);

function isPresent(value: unknown): boolean {
  if (Array.isArray(value)) return value.length > 0;
  return value !== undefined && value !== null && value !== "" && value !== false;
}

function bashViewHoldsPayload(message: UIMessage): boolean {
  const input = message.toolInput;
  if (typeof input?.command !== "string") return false;
  if (Object.keys(input).some(key => !BASH_INPUT_FIELDS.has(key) && isPresent(input[key]))) {
    return false;
  }
  const result = message.toolResult ?? {};
  return Object.entries(result).every(
    ([key, value]) => BASH_RESULT_FIELDS.has(key) || !isPresent(value)
  );
}

/** Routes a UIMessage to its tool-specific expanded renderer. */
export function ExpandedToolContent({ message: original }: { message: UIMessage }) {
  const name = toolIdentity(original);
  const args = toolArguments(original.toolInput);
  const message = { ...original, toolName: name, toolInput: args };
  if (
    mcpServerName(message) ||
    name.startsWith("ext__") ||
    (message.toolCategory === "mcp" && !name.startsWith("compozy__"))
  )
    return <StructuredToolContent message={message} />;
  const path =
    args.file_path ??
    args.filePath ??
    args.AbsolutePath ??
    args.TargetFile ??
    args.path ??
    args.Path ??
    args.source ??
    original.toolTarget;
  const file = { ...message, toolInput: { ...args, file_path: path } };
  switch (message.toolName) {
    case "Bash":
      return (
        <BashContent
          message={{
            ...message,
            toolInput: {
              ...args,
              command: args.command ?? args.cmd ?? args.CommandLine ?? original.toolTarget,
            },
          }}
        />
      );
    // Deliberate terminal use renders as the terminal it ran in, not as generic
    // tool output — the contrast with an agent's own reported output is the
    // point (US-011 vs US-025). Pipe exec (no terminal object) stays in this
    // dispatcher; a supervised id is intercepted earlier as its own row.
    case "compozy__terminal_exec":
    case "compozy__terminal_open":
      return <TerminalContent message={message} />;
    case "Read":
    case "Move":
    case "Delete":
      return <ReadContent message={file} />;
    case "Write":
      return <WriteContent message={file} />;
    case "Edit":
      return <EditContent message={file} />;
    case "Grep":
    case "Glob":
      return (
        <SearchContent
          message={{
            ...message,
            toolInput: {
              ...args,
              pattern: args.pattern ?? args.Query ?? args.query ?? message.toolTarget,
            },
          }}
        />
      );
    case "compozy__plan_update":
    case "compozy__todo_write":
    case "TodoWrite":
      return <TodoContent message={message} />;
    default:
      if (name.startsWith("compozy__") || name === "ToolSearch" || name === "Agent")
        return <StructuredToolContent message={message} />;
      // A provider that names its shell tool by title ("Terminal") still sent
      // a command: it reads as the command and its output when that view holds
      // the whole payload; any other field keeps the generic Input/Output.
      return bashViewHoldsPayload(message) ? (
        <BashContent message={message} />
      ) : (
        <GenericContent message={message} />
      );
  }
}
