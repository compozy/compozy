import * as m from "@compozy/i18n/messages/session_subagents";
import { useLocale } from "@compozy/i18n/react";
import { useTransition } from "react";

import { Button, Eyebrow, MonoId, StateGlyph, cn, toast } from "@compozy/ui";
import { TriangleAlert } from "@compozy/ui/icons";

import {
  skippedFilesText,
  type SubagentReturnGroupView,
  type SubagentReturnLine,
} from "../../lib/subagent-return";

/** The daemon sends up to 20 names. The group shows the first ones and counts the rest. */
const SHOWN_FILES = 6;

function ReturnLine({ line }: { line: SubagentReturnLine }) {
  return (
    <p
      className={cn(
        "flex min-w-0 items-start gap-1.5 text-small-body",
        line.tone === "plain" ? "text-fg-2" : "text-fg"
      )}
    >
      {line.tone === "warning" ? (
        <TriangleAlert aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-warning" />
      ) : null}
      {line.tone === "pending" ? (
        <span className="flex h-lh shrink-0 items-center">
          <StateGlyph size="sm" state="running" />
        </span>
      ) : null}
      <span className="min-w-0 wrap-anywhere">{line.text}</span>
    </p>
  );
}

function ReturnFiles({ names, total }: { names: readonly string[]; total: number }) {
  const locale = useLocale();
  const shown = names.slice(0, SHOWN_FILES);
  const rest = total - shown.length;
  return (
    <ul className="flex min-w-0 flex-col font-mono text-mono-id text-muted-foreground">
      {shown.map(name => (
        <li className="truncate" key={name} title={name}>
          {name}
        </li>
      ))}
      {rest > 0 ? (
        <li className="font-sans text-transcript-meta">
          {m.session_subagents_and_count_more({ count: rest }, { locale })}
        </li>
      ) : null}
    </ul>
  );
}

function SkippedFiles({ files }: { files: SubagentReturnGroupView["skipped"] }) {
  const locale = useLocale();
  return (
    <div className="flex min-w-0 flex-col">
      <p className="text-small-body text-fg-2">{skippedFilesText(files.length, locale)}</p>
      <ul className="flex min-w-0 flex-col text-transcript-meta text-muted-foreground">
        {files.map(({ path, reason }) => (
          <li className="flex min-w-0 gap-1.5" key={path}>
            <span className="min-w-0 truncate font-mono text-mono-id" title={path}>
              {path}
            </span>
            <span className="shrink-0">{reason}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

function RetryReturn({ until, onRetry }: { until: string; onRetry: () => Promise<unknown> }) {
  const locale = useLocale();
  const [busy, start] = useTransition();
  const retry = () =>
    start(async () => {
      try {
        await onRetry();
      } catch (error) {
        const failure = m.session_subagents_could_not_return({}, { locale });
        console.error(failure, error);
        toast.error(failure);
      }
    });
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button disabled={busy} onClick={retry} size="xs" type="button" variant="outline">
        {busy ? <StateGlyph size="sm" state="running" /> : null}
        {m.session_subagents_try_again({}, { locale })}
      </Button>
      <span className="text-transcript-meta text-muted-foreground">{until}</span>
    </div>
  );
}

/** One part of what came back: its state, its files, where it is, and another try. */
export function SubagentReturnGroup({
  title,
  slot,
  group,
  onRetry,
}: {
  title: string;
  slot: string;
  group: SubagentReturnGroupView;
  onRetry?: () => Promise<unknown>;
}) {
  const { files, lines, location, retryUntil, skipped } = group;
  return (
    <section aria-label={title} className="flex min-w-0 flex-col gap-1.5" data-slot={slot}>
      <Eyebrow className="text-subtle">{title}</Eyebrow>
      <div className="flex min-w-0 flex-col gap-0.5">
        {lines.map(line => (
          <ReturnLine key={line.text} line={line} />
        ))}
      </div>
      {files ? <ReturnFiles names={files.names} total={files.total} /> : null}
      {skipped.length > 0 ? <SkippedFiles files={skipped} /> : null}
      {location ? (
        <div className="flex min-w-0 items-center gap-2 text-transcript-meta">
          <span className="shrink-0 text-subtle">{location.label}</span>
          <MonoId
            className="text-fg-2"
            copy
            copyLabel={location.copyLabel}
            title={location.value}
            value={location.value}
          />
        </div>
      ) : null}
      {retryUntil && onRetry ? <RetryReturn onRetry={onRetry} until={retryUntil} /> : null}
    </section>
  );
}
