import type { ComponentType } from "react";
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

type ExpandedToolRendererKind =
  | "structured"
  | "bash"
  | "terminal"
  | "read"
  | "write"
  | "edit"
  | "search"
  | "todo"
  | "generic";

function firstDefined(...values: unknown[]): unknown {
  return values.find(value => value !== undefined && value !== null && value !== "");
}

function resolveExpandedToolPlan(original: UIMessage): {
  kind: ExpandedToolRendererKind;
  message: UIMessage;
} {
  const name = toolIdentity(original);
  const args = toolArguments(original.toolInput);
  const message: UIMessage = { ...original, toolName: name, toolInput: args };

  if (
    mcpServerName(message) ||
    name.startsWith("ext__") ||
    (message.toolCategory === "mcp" && !name.startsWith("compozy__"))
  ) {
    return { kind: "structured", message };
  }

  const filePath = firstDefined(
    args.file_path,
    args.filePath,
    args.AbsolutePath,
    args.TargetFile,
    args.path,
    args.Path,
    args.source,
    original.toolTarget
  );
  const fileMessage: UIMessage = { ...message, toolInput: { ...args, file_path: filePath } };

  if (name === "Bash") {
    return {
      kind: "bash",
      message: {
        ...message,
        toolInput: {
          ...args,
          command: firstDefined(args.command, args.cmd, args.CommandLine, original.toolTarget),
        },
      },
    };
  }
  if (name === "compozy__terminal_exec" || name === "compozy__terminal_open") {
    return { kind: "terminal", message };
  }
  if (name === "Read" || name === "Move" || name === "Delete") {
    return { kind: "read", message: fileMessage };
  }
  if (name === "Write") {
    return { kind: "write", message: fileMessage };
  }
  if (name === "Edit") {
    return { kind: "edit", message: fileMessage };
  }
  if (name === "Grep" || name === "Glob") {
    return {
      kind: "search",
      message: {
        ...message,
        toolInput: {
          ...args,
          pattern: firstDefined(args.pattern, args.Query, args.query, message.toolTarget),
        },
      },
    };
  }
  if (name === "compozy__plan_update" || name === "compozy__todo_write" || name === "TodoWrite") {
    return { kind: "todo", message };
  }
  if (name.startsWith("compozy__") || name === "ToolSearch" || name === "Agent") {
    return { kind: "structured", message };
  }
  return { kind: bashViewHoldsPayload(message) ? "bash" : "generic", message };
}

const RENDERERS: Record<ExpandedToolRendererKind, ComponentType<{ message: UIMessage }>> = {
  structured: StructuredToolContent,
  bash: BashContent,
  terminal: TerminalContent,
  read: ReadContent,
  write: WriteContent,
  edit: EditContent,
  search: SearchContent,
  todo: TodoContent,
  generic: GenericContent,
};

/** Routes a UIMessage to its tool-specific expanded renderer. */
export function ExpandedToolContent({ message: original }: { message: UIMessage }) {
  const plan = resolveExpandedToolPlan(original);
  const Renderer = RENDERERS[plan.kind];
  return <Renderer message={plan.message} />;
}
