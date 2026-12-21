import { FileText, FolderOpen } from "@compozy/ui/icons";
import { Fragment } from "react";

import { Pill, cn } from "@compozy/ui";

import { StructuredDetails } from "./details-mcp";
import { ToolIcon } from "./tool-icon";
import { FileTarget } from "./tool-target";
import { chipClass, codePanel, panelHeader } from "./transcript-layout";
import type { SearchFile, ToolFixture } from "./types";
import { countLabel, descriptorLabel, useTranscriptCopy } from "./use-transcript-copy";

function splitHighlights(text: string, queries: readonly string[]) {
  const patterns: string[] = [];
  for (const term of queries) {
    if (term) patterns.push(term.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
  }
  if (!patterns.length) return null;
  const segments: Array<{ key: string; text: string; hit: boolean }> = [];
  const parts = text.split(new RegExp(`(${patterns.join("|")})`, "gi"));
  let offset = 0;
  for (const [index, part] of parts.entries()) {
    segments.push({ key: `${offset}:${part}`, text: part, hit: index % 2 === 1 });
    offset += part.length;
  }
  return segments;
}

function HighlightedMatch({ text, queries }: { text: string; queries: readonly string[] }) {
  const segments = splitHighlights(text, queries);
  if (!segments) return text;
  return segments.map(segment =>
    segment.hit ? (
      <mark key={segment.key} className="rounded-[2px] bg-attn-tint px-0.5 text-fg">
        {segment.text}
      </mark>
    ) : (
      segment.text
    )
  );
}

function FileMatches({ file, queries }: { file: SearchFile; queries: readonly string[] }) {
  return (
    <section className="min-w-0">
      <div className={cn(panelHeader, "bg-surface-2")}>
        <FileText className="size-3.5 shrink-0 text-subtle" aria-hidden="true" />
        <FileTarget path={file.path} />
      </div>
      <div className="grid grid-cols-[2.5rem_minmax(0,1fr)] py-1.5 pr-3 font-mono text-transcript-meta leading-5">
        {file.lines.map(line => (
          <Fragment key={line.number}>
            <span className="pr-2.5 text-right text-transcript-caption text-faint tabular-nums select-none">
              {line.number}
            </span>
            <code className="wrap-anywhere whitespace-pre-wrap text-fg-2">
              <HighlightedMatch text={line.text} queries={queries} />
            </code>
          </Fragment>
        ))}
      </div>
    </section>
  );
}

export function SearchDetails({ call }: { call: ToolFixture }) {
  const t = useTranscriptCopy();
  const { matches, items, tools, target } = call;
  if (matches?.length) {
    return (
      <div className={cn(codePanel, "max-h-72 divide-y divide-line-soft overflow-y-auto")}>
        {matches.map(file => (
          <FileMatches
            key={file.path}
            file={file}
            queries={call.queries ?? (target ? [target] : [])}
          />
        ))}
      </div>
    );
  }
  if (items?.length) {
    return (
      <ul
        className={cn(
          codePanel,
          "grid max-h-60 grid-cols-[repeat(auto-fit,minmax(min(100%,14rem),1fr))] gap-x-3 gap-y-1 overflow-y-auto px-2.5 py-2"
        )}
      >
        {items.map(item => {
          const directory = item.endsWith("/");
          const Icon = directory ? FolderOpen : FileText;
          return (
            <li key={item} className="flex min-w-0 items-center gap-2">
              <Icon
                aria-hidden="true"
                className={cn("size-3.5 shrink-0", directory ? "text-brand-strong" : "text-subtle")}
              />
              <FileTarget path={item} />
            </li>
          );
        })}
      </ul>
    );
  }
  if (tools) {
    if (!tools.length)
      return (
        <p className="text-transcript-meta text-subtle tabular-nums">{countLabel(t, "found", 0)}</p>
      );
    return (
      <ul className={cn(codePanel, "max-h-64 divide-y divide-line-soft overflow-y-auto")}>
        {tools.map(tool => (
          <li
            key={`${tool.server}-${tool.name}`}
            className="flex min-w-0 items-center gap-2 px-2.5 py-2"
          >
            <ToolIcon family="mcp" server={tool.server} />
            <span className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-2">
              <span className="text-small-body font-medium wrap-anywhere text-fg">
                {descriptorLabel(t, tool.displayName)}
              </span>
              <code className="text-transcript-caption wrap-anywhere text-subtle">{tool.name}</code>
            </span>
            <Pill mono size="xs" className={cn(chipClass, "max-w-[42%] text-muted-foreground")}>
              <span className="truncate">{tool.server}</span>
            </Pill>
          </li>
        ))}
      </ul>
    );
  }
  return <StructuredDetails call={call} />;
}
