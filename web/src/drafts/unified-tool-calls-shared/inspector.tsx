import { Braces } from "@compozy/ui/icons";
import { useId, useState } from "react";

import { CodeBlock, Eyebrow, TranscriptDisclosure, cn } from "@compozy/ui";

import { attachedApprovals, toolFamily } from "./details";
import { CommandDetails } from "./details-command";
import { FileDetails } from "./details-file";
import { StructuredDetails } from "./details-mcp";
import { NativeDetails } from "./details-native";
import { SearchDetails } from "./details-search";
import { PermissionReceipt } from "./permissions";
import { codeBody } from "./transcript-layout";
import type { PermissionFixture, ToolFixture } from "./types";
import { useTranscriptCopy } from "./use-transcript-copy";

export interface InspectorProps {
  call: ToolFixture;
  permissions?: readonly PermissionFixture[];
}

const emptyPermissions: readonly PermissionFixture[] = [];

function DetailBody({ call }: { call: ToolFixture }) {
  switch (toolFamily(call)) {
    case "read":
    case "write":
    case "edit":
    case "move":
    case "delete":
      return <FileDetails call={call} />;
    case "terminal":
    case "execute":
      return <CommandDetails call={call} />;
    case "list":
    case "search":
    case "toolSearch":
      return <SearchDetails call={call} />;
    case "mcp":
    case "extension":
    case "other":
      return <StructuredDetails call={call} />;
    default:
      return <NativeDetails call={call} />;
  }
}

function RawPayload({ call, className }: { call: ToolFixture; className?: string }) {
  const t = useTranscriptCopy();
  const [raw, setRaw] = useState(false);
  const id = useId();
  return (
    <div className={cn("min-w-0 border-t border-line-soft pt-1", className)}>
      <TranscriptDisclosure
        expanded={raw}
        onToggle={() => setRaw(!raw)}
        aria-controls={raw ? id : undefined}
        label={t.raw}
        className="flex text-transcript-meta text-subtle hover:bg-hover"
        icon={<Braces className="size-3.5" aria-hidden="true" />}
      />
      {raw ? (
        <CodeBlock
          id={id}
          language="json"
          density="compact"
          className="mt-1 border-line-soft [&_pre]:max-h-72"
          wrapLines
          code={JSON.stringify(
            {
              tool_call_id: call.id,
              tool_name: call.toolName,
              input: call.input,
              command: call.command,
              cwd: call.cwd,
              outcome: call.outcome,
              absorbed: call.absorbed,
              output: call.output,
              error: call.error,
              exit_code: call.exitCode,
              duration_ms: call.durationMs,
              http_status: call.httpStatus,
              steps: call.steps,
            },
            null,
            2
          )}
        />
      ) : null}
    </div>
  );
}

export function UnifiedToolInspector({ call, permissions = emptyPermissions }: InspectorProps) {
  const t = useTranscriptCopy();
  const family = toolFamily(call);
  const shell = family === "execute" || family === "terminal";
  const attached = attachedApprovals(call, permissions);
  const branchIndent = call.steps?.length ? "pl-8" : undefined;
  return (
    <div className="flex min-w-0 flex-col gap-2 text-small-body text-muted-foreground select-text">
      <DetailBody call={call} />
      {call.error && !shell ? (
        <div className={cn("min-w-0", branchIndent)}>
          <Eyebrow className="text-subtle">{t.error}</Eyebrow>
          <pre
            className={cn(
              codeBody,
              "mt-0.5 max-h-48 overflow-auto",
              call.absorbed ? "text-subtle" : "text-destructive"
            )}
          >
            {call.error}
          </pre>
        </div>
      ) : null}
      {attached.length ? (
        <section aria-label={t.permission} className={branchIndent}>
          {attached.map(permission => (
            <PermissionReceipt key={permission.id} permission={permission} paired />
          ))}
        </section>
      ) : null}
      <RawPayload call={call} className={branchIndent} />
    </div>
  );
}
