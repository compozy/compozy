/** The answer first: where the case came from, how it stands, and what went wrong on the way. */
import { ArrowUpRight, Radar } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Button, buttonVariants, cn, PillGroup, StateGlyph } from "@compozy/ui";

import { CASE_STATE, duration, PATH_TITLE, plural } from "./labels";
import { OutcomeMark } from "./marks";
import type { AttemptStatus, Case } from "./model";
import { allRows } from "./selectors";

export type CaseView = "path" | "all";

const COUNT_LINES: readonly {
  key: keyof Case["counts"];
  status: AttemptStatus;
  one: string;
  many: string;
}[] = [
  { key: "failures", status: "failed", one: "failure", many: "failures" },
  { key: "stalls", status: "stalled", one: "stuck session", many: "stuck sessions" },
  { key: "retries", status: "completed", one: "retry", many: "retries" },
  { key: "gaps", status: "unknown", one: "missing record", many: "missing records" },
];

/** What the clean path would otherwise hide. It is always on screen and opens every group. */
function OnTheWay({ data, onShow }: { data: Case; onShow: () => void }) {
  const lines = COUNT_LINES.filter(line => data.counts[line.key] > 0);
  if (lines.length === 0) return null;
  return (
    <Button
      className="h-auto min-h-6.5 max-w-full flex-wrap justify-start gap-x-3 gap-y-1 px-3 py-1 whitespace-normal"
      onClick={onShow}
      size="sm"
      type="button"
      variant="secondary"
    >
      <span className="text-muted-foreground">On the way</span>
      {lines.map(line => (
        <span className="inline-flex items-center gap-1.5" key={line.key}>
          {line.key === "retries" ? null : <OutcomeMark className="size-3" status={line.status} />}
          {plural(data.counts[line.key], line.one, line.many)}
        </span>
      ))}
    </Button>
  );
}

function Fact({ children }: { children: ReactNode }) {
  return <span className="inline-flex items-center gap-1.5">{children}</span>;
}

export function CaseHeader({
  data,
  view,
  onViewChange,
  onShowGroups,
  onOpenWaiting,
}: {
  data: Case;
  view: CaseView;
  onViewChange: (view: CaseView) => void;
  onShowGroups: () => void;
  onOpenWaiting: (attemptId: string) => void;
}) {
  const state = CASE_STATE[data.state];
  const [signal] = data.origin.signals;
  const waiting = allRows(data).find(row => row.attempt.waiting_on === "operator");
  const elapsed = Date.parse(data.updated_at) - Date.parse(data.opened_at);
  return (
    <header className="flex flex-col gap-3.5">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-small-body text-muted-foreground">
        <Fact>
          <Radar aria-hidden="true" className="size-3.5" />
          {data.origin.label}
        </Fact>
        {data.origin.signals.length === 1 && signal?.url ? (
          <a
            className={cn(buttonVariants({ size: "xs", variant: "quiet" }), "-ml-1")}
            href={signal.url}
            rel="noreferrer"
            target="_blank"
          >
            {signal.key}
            <ArrowUpRight aria-hidden="true" />
          </a>
        ) : (
          <Fact>{plural(data.origin.signals.length, "signal", "signals")}</Fact>
        )}
      </div>
      <div className="flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
        <h1 className="m-0 min-w-0 flex-[1_1_24rem] wrap-anywhere text-detail-h1 font-semibold text-fg-strong">
          {data.title}
        </h1>
        <PillGroup
          aria-label="Level of detail"
          items={[
            { value: "path", label: PATH_TITLE[data.path_kind] },
            { value: "all", label: "Everything" },
          ]}
          onChange={onViewChange}
          size="sm"
          value={view}
        />
      </div>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-small-body text-fg-2">
        <span className="inline-flex items-center gap-1.5 font-medium text-fg-strong">
          {state.mark ? <OutcomeMark status={state.mark} /> : null}
          {state.glyph ? <StateGlyph state={state.glyph} /> : null}
          {state.label}
        </span>
        {data.outcome ? <Fact>{data.outcome.label}</Fact> : null}
        <Fact>{duration(elapsed)} in total</Fact>
        <Fact>{plural(data.counts.sessions, "session", "sessions")}</Fact>
        <OnTheWay data={data} onShow={onShowGroups} />
      </div>
      {waiting ? (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg bg-attn-tint px-4 py-3">
          <div className="flex min-w-0 flex-[1_1_20rem] flex-col gap-0.5 text-small-body">
            <span className="font-medium text-attn">{waiting.attempt.title} needs you</span>
            <span className="wrap-anywhere text-fg">{waiting.attempt.returned}</span>
          </div>
          <Button
            onClick={() => onOpenWaiting(waiting.attempt.id)}
            size="sm"
            type="button"
            variant="secondary"
          >
            Show where
          </Button>
        </div>
      ) : null}
    </header>
  );
}
