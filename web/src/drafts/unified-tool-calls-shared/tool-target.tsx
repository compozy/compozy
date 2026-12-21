import { Pill, cn } from "@compozy/ui";
import { ArrowRight } from "@compozy/ui/icons";

import { commandFor, commandPreview, toolFamily } from "./details";
import { chipClass } from "./transcript-layout";
import type { ToolFixture } from "./types";
import type { TranscriptCopy } from "./use-transcript-copy";

export function FileTarget({ path }: { path: string }) {
  const boundary = path.replace(/\/$/, "").lastIndexOf("/") + 1;
  return (
    <span title={path} className="inline-flex min-w-0 max-w-full items-baseline font-mono">
      {boundary > 0 ? (
        <span className="min-w-0 truncate text-transcript-meta text-subtle">
          {path.slice(0, boundary)}
        </span>
      ) : null}
      <span className="max-w-full shrink-0 text-transcript-body font-medium wrap-anywhere text-fg">
        {path.slice(boundary)}
      </span>
    </span>
  );
}

export function WebTarget({ url }: { url: string }) {
  const address = url.replace(/^https?:\/\//i, "");
  const host = address.split(/[/?#]/)[0];
  return (
    <span className="inline-flex min-w-0 max-w-full items-baseline" title={url}>
      <span className="max-w-full shrink-0 font-medium wrap-anywhere text-fg">{host}</span>
      <span className="min-w-0 truncate text-transcript-meta text-subtle">
        {address.slice(host.length)}
      </span>
    </span>
  );
}

function SearchTarget({ call, t }: { call: ToolFixture; t: TranscriptCopy }) {
  const queries = call.queries ?? (call.target ? [call.target] : []);
  return (
    <span className="inline-flex min-w-0 max-w-full flex-wrap items-center gap-1">
      {queries.map(query => (
        <Pill key={query} mono size="xs" className={cn(chipClass, "text-fg")}>
          <span className="truncate" title={query}>
            {query}
          </span>
        </Pill>
      ))}
      {call.scope ? (
        <span className="min-w-0 truncate text-transcript-meta text-subtle">
          {t.inScope} <code>{call.scope}</code>
        </span>
      ) : null}
    </span>
  );
}

export function ToolTarget({ call, t }: { call: ToolFixture; t: TranscriptCopy }) {
  const { target, input } = call;
  const family = toolFamily(call);
  if (family === "execute" || family === "terminal") {
    const command = commandPreview(call);
    return command ? (
      <code className="min-w-0 truncate text-transcript-body text-fg" title={commandFor(call)}>
        <span aria-hidden="true" className="text-faint select-none">
          ${" "}
        </span>
        {command}
      </code>
    ) : null;
  }
  if (family === "search" || family === "toolSearch") return <SearchTarget call={call} t={t} />;
  if (!target) return null;

  switch (family) {
    case "move":
      if (typeof input?.source === "string" && typeof input.destination === "string") {
        return (
          <span className="inline-flex min-w-0 items-center gap-1.5">
            <FileTarget path={input.source} />
            <ArrowRight aria-hidden="true" className="size-3 shrink-0 text-faint" />
            <FileTarget path={input.destination} />
          </span>
        );
      }
      return <FileTarget path={target} />;
    case "read":
    case "write":
    case "edit":
    case "delete":
    case "list":
      return <FileTarget path={target} />;
    case "fetch":
    case "browser":
      return <WebTarget url={target} />;
    default:
      return (
        <span
          title={target}
          className={cn(
            "min-w-0 truncate font-medium text-fg",
            ["mcp", "extension", "other", "worktree", "skill"].includes(family) &&
              "font-mono text-transcript-body"
          )}
        >
          {target}
        </span>
      );
  }
}

export function DiffStat({
  diff,
  t,
}: {
  diff: NonNullable<ToolFixture["diff"]>;
  t: TranscriptCopy;
}) {
  return (
    <span className="inline-flex shrink-0 items-center gap-1.5 font-mono text-transcript-meta font-medium tabular-nums">
      <span className="sr-only">{t.diff(diff.added, diff.removed)}</span>
      <span aria-hidden="true" className="text-success">
        +{diff.added}
      </span>
      <span aria-hidden="true" className="text-destructive">
        −{diff.removed}
      </span>
    </span>
  );
}
