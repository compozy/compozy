import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { AlertTriangle, Braces, Check } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { cn, Pill } from "@compozy/ui";

import type { JsonRow, MatchState } from "../../../lib/trigger-preview";
import { PreviewCard } from "./preview-card";

function MatchBadge({ state, label }: { state: MatchState; label: string }) {
  const Icon = state === "nomatch" ? AlertTriangle : Check;
  return (
    <Pill size="sm" tone={state === "nomatch" ? "warning" : "success"}>
      <Icon aria-hidden="true" />
      {label}
    </Pill>
  );
}

function indentOf(indent: number): string {
  return "  ".repeat(indent);
}

function JsonRowLine({ row }: { row: JsonRow }) {
  if (row.kind === "open") {
    return (
      <div>
        {indentOf(row.indent)}
        {row.label ? (
          <>
            <span className="text-info">{JSON.stringify(row.label)}</span>
            <span className="text-muted-foreground">: </span>
          </>
        ) : null}
        {"{"}
      </div>
    );
  }

  if (row.kind === "close") {
    return (
      <div>
        {indentOf(row.indent)}
        {"}"}
        {row.comma ? "," : ""}
      </div>
    );
  }

  return (
    <div>
      {indentOf(row.indent)}
      <span
        className={cn(
          row.highlighted && "rounded-[3px] bg-brand-tint px-0.5 ring-1 ring-brand-dim ring-inset"
        )}
      >
        <span className="text-info">{JSON.stringify(row.keyName)}</span>
        <span className="text-muted-foreground">: </span>
        <span className={row.highlighted ? "text-brand-strong" : "text-success"}>
          {JSON.stringify(row.value)}
        </span>
      </span>
      {row.comma ? "," : ""}
    </div>
  );
}

interface SampleEventCardProps {
  json: JsonRow[];
  matchState: MatchState;
  matchLabel: string;
  /** Why the sample doesn't match, under the JSON. */
  children?: ReactNode;
}

/** Sample envelope JSON with matched filter keys highlighted, plus a match badge. */
export function SampleEventCard({ json, matchState, matchLabel, children }: SampleEventCardProps) {
  const locale = useLocale();

  return (
    <PreviewCard
      icon={Braces}
      label={m.automation_sample_event({}, { locale })}
      right={<MatchBadge label={matchLabel} state={matchState} />}
    >
      <pre className="overflow-x-auto rounded-md border border-line-soft bg-rail p-3 font-mono text-form-hint leading-relaxed whitespace-pre text-fg">
        {json.map(row => (
          <JsonRowLine key={row.id} row={row} />
        ))}
      </pre>
      {children}
    </PreviewCard>
  );
}
