import { CopyIconButton, Pill, cn } from "@compozy/ui";

import { commandFor } from "./details";
import { chipClass, codeBody, codePanel, panelHeader } from "./transcript-layout";
import type { ToolFixture } from "./types";
import { useTranscriptCopy } from "./use-transcript-copy";

export function CommandDetails({ call }: { call: ToolFixture }) {
  const t = useTranscriptCopy();
  const { cwd, exitCode, output, error, absorbed } = call;
  const command = commandFor(call) ?? call.target;
  return (
    <div className={codePanel}>
      <div className={cn(panelHeader, "items-start flex-wrap gap-y-1 bg-surface-2 last:border-0")}>
        {command ? (
          <div className="flex min-w-0 flex-[1_1_15rem] items-baseline gap-1.5">
            <span
              aria-hidden="true"
              className="font-mono text-transcript-body text-faint select-none"
            >
              $
            </span>
            <pre
              aria-label={t.command}
              className={cn(codeBody, "max-h-48 overflow-auto text-transcript-body")}
            >
              {command}
            </pre>
          </div>
        ) : null}
        <div className="ml-auto flex min-w-0 max-w-full items-center gap-1.5">
          {cwd ? (
            <Pill size="xs" mono className={cn(chipClass, "min-w-0 shrink text-muted-foreground")}>
              <span className="truncate" title={cwd}>
                <span className="sr-only">{t.cwd} </span>
                {cwd}
              </span>
            </Pill>
          ) : null}
          {exitCode !== undefined ? (
            <Pill
              size="xs"
              mono
              tone={exitCode !== 0 && !absorbed ? "destructive" : "neutral"}
              className={chipClass}
            >
              {t.exit} {exitCode}
            </Pill>
          ) : null}
          {command ? (
            <CopyIconButton value={command} copyLabel={t.copyCommand} className="text-subtle" />
          ) : null}
        </div>
      </div>
      {output ? (
        <pre
          aria-label={t.stdout}
          className={cn(codeBody, "max-h-56 overflow-auto px-3 py-2 tabular-nums")}
        >
          {output}
        </pre>
      ) : null}
      {error ? (
        <div
          className={cn(
            "px-3 py-2",
            output && "border-t border-line-soft",
            absorbed ? "text-subtle" : "bg-destructive-tint text-destructive"
          )}
        >
          <div className="mb-0.5 text-transcript-caption font-medium">{t.stderr}</div>
          <pre className={cn(codeBody, "max-h-48 overflow-auto text-inherit")}>{error}</pre>
        </div>
      ) : null}
    </div>
  );
}
