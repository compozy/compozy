import { Braces } from "@compozy/ui/icons";
import { useId, useState } from "react";

import { Eyebrow, ToolCallRow, TranscriptDisclosure, cn } from "@compozy/ui";

import { useTranscriptCopy } from "./use-transcript-copy";
import { PermissionReceipt } from "./permissions";
import type { PermissionFixture, ToolFixture } from "./types";

export interface InspectorProps {
  call: ToolFixture;
  permissions?: readonly PermissionFixture[];
}

const codeClass = "font-mono text-transcript-meta leading-prose wrap-anywhere whitespace-pre-wrap";

export function UnifiedToolInspector({ call, permissions = [] }: InspectorProps) {
  const t = useTranscriptCopy();
  const [raw, setRaw] = useState(false);
  const id = useId();
  return (
    <div className="flex min-w-0 shrink-0 flex-col gap-2.5">
      {call.command ? (
        <div>
          <Eyebrow className="text-subtle">{t.command}</Eyebrow>
          <pre className={codeClass}>{call.command}</pre>
        </div>
      ) : call.input && Object.keys(call.input).length ? (
        <ToolCallRow.Input>
          <pre aria-label={t.args} className={codeClass}>
            {JSON.stringify(call.input, null, 2)}
          </pre>
        </ToolCallRow.Input>
      ) : null}
      {call.output ? (
        <ToolCallRow.Output>
          <pre className={codeClass}>{call.output}</pre>
        </ToolCallRow.Output>
      ) : null}
      {call.error ? (
        <div>
          <Eyebrow className="text-subtle">{t.error}</Eyebrow>
          <pre
            className={cn(
              codeClass,
              call.outcome === "failed" && !call.absorbed && "text-destructive"
            )}
          >
            {call.error}
          </pre>
        </div>
      ) : null}
      {permissions.length ? (
        <div>
          <Eyebrow className="text-subtle">{t.permission}</Eyebrow>
          {permissions.map(permission => (
            <PermissionReceipt key={permission.id} permission={permission} attached />
          ))}
        </div>
      ) : null}
      <div className="border-t border-line-soft pt-1.5">
        <TranscriptDisclosure
          expanded={raw}
          onToggle={() => setRaw(!raw)}
          aria-controls={raw ? id : undefined}
          label={t.raw}
          className="text-transcript-meta"
          icon={<Braces className="size-3.5" aria-hidden="true" />}
        />
        {raw ? (
          <pre className={codeClass} id={id}>
            {JSON.stringify(
              {
                tool_call_id: call.id,
                tool_name: call.toolName,
                input: call.input,
                outcome: call.outcome,
                output: call.output,
                error: call.error,
                exit_code: call.exitCode,
              },
              null,
              2
            )}
          </pre>
        ) : null}
      </div>
    </div>
  );
}
