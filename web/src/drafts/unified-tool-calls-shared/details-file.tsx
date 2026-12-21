import { CodeBlock, CopyIconButton, Pill, cn } from "@compozy/ui";

import { codeLines, lineRange } from "./details";
import { StructuredDetails } from "./details-mcp";
import { DiffStat, FileTarget } from "./tool-target";
import { chipClass, codePanel, panelHeader } from "./transcript-layout";
import type { ToolFixture } from "./types";
import { useTranscriptCopy } from "./use-transcript-copy";

interface PreviewLine {
  number?: number;
  text: string;
  kind: "add" | "remove" | "context" | "header";
}

// A deletion has an old file position. All other source lines use the new position.
function patchLines(patch: string) {
  let oldLine = 1;
  let newLine = 1;
  return codeLines(patch).map((line): PreviewLine => {
    const hunk = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(line);
    if (hunk) {
      oldLine = Number(hunk[1]);
      newLine = Number(hunk[2]);
      return { kind: "header", text: line };
    }
    const text = line.slice(1);
    if (line.startsWith("-")) return { kind: "remove", number: oldLine++, text };
    if (line.startsWith("+")) return { kind: "add", number: newLine++, text };
    oldLine++;
    return { kind: "context", number: newLine++, text: line.startsWith(" ") ? text : line };
  });
}

function SourceLine({ line, diff }: { line: PreviewLine; diff: boolean }) {
  const add = line.kind === "add";
  const remove = line.kind === "remove";
  return (
    <span
      className={cn(
        "flex min-h-5 items-baseline border-l-2 border-transparent pr-3",
        add && "border-success bg-success-tint",
        remove && "border-destructive bg-destructive-tint",
        line.kind === "header" && "text-subtle"
      )}
    >
      <span
        aria-hidden="true"
        className="w-10 shrink-0 pr-2 text-right text-transcript-caption text-faint tabular-nums select-none"
      >
        {line.number}
      </span>
      {diff ? (
        <span
          aria-hidden="true"
          className={cn(
            "w-4 shrink-0 font-medium select-none",
            add && "text-success",
            remove && "text-destructive"
          )}
        >
          {add ? "+" : remove ? "−" : null}
        </span>
      ) : null}
      <span className={cn(diff && line.kind === "context" && "text-fg-2")}>{line.text || " "}</span>
    </span>
  );
}

function fileSource(call: ToolFixture) {
  if (call.category === "delete" || call.category === "move") return undefined;
  if (call.category === "write" && typeof call.input?.content === "string") {
    return call.input.content;
  }
  return call.output;
}

function previewLines(call: ToolFixture, source: string): PreviewLine[] | undefined {
  if (call.diff) return patchLines(source);
  const firstLine = call.firstLine ?? 1;
  if (firstLine === 1) return undefined;
  return codeLines(source).map((text, index): PreviewLine => ({
    text,
    number: firstLine + index,
    kind: "context",
  }));
}

export function FileDetails({ call }: { call: ToolFixture }) {
  const t = useTranscriptCopy();
  const source = fileSource(call);
  if (!call.target || !source) {
    return <StructuredDetails call={call} />;
  }
  const range = lineRange(call);
  const lines = previewLines(call, source);
  const isDiff = Boolean(call.diff);
  const language = !isDiff && call.target.endsWith(".json") ? "json" : undefined;

  return (
    <section className={codePanel}>
      <div className={panelHeader}>
        <span className="flex min-w-0 flex-1">
          <FileTarget path={call.target} />
        </span>
        {call.diff ? <DiffStat diff={call.diff} t={t} /> : null}
        {range ? (
          <Pill size="xs" mono className={chipClass}>
            {range}
          </Pill>
        ) : null}
        <CopyIconButton
          value={source}
          copyLabel={isDiff ? t.copyDiff : t.copyFile}
          className="text-subtle"
        />
      </div>
      <CodeBlock
        className={cn(
          "rounded-none border-0 [&_pre]:max-h-[268px] [&_pre]:text-transcript-meta [&_pre]:leading-5",
          lines && "[&_pre]:px-0 [&_pre]:py-1"
        )}
        code={source}
        language={language}
        caption=""
        copyable={false}
        density="compact"
        showLineNumbers
        highlighted={
          lines ? (
            <code>
              {lines.map(line => (
                <SourceLine
                  key={`${line.kind}-${line.number ?? line.text}`}
                  line={line}
                  diff={isDiff}
                />
              ))}
            </code>
          ) : undefined
        }
      />
    </section>
  );
}
