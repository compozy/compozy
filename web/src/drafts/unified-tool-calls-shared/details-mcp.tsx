import { Fragment } from "react";

import { CopyIconButton, Eyebrow, cn } from "@compozy/ui";

import { codeBody, codePanel, panelHeader } from "./transcript-layout";
import type { ToolFixture } from "./types";
import { useTranscriptCopy, type TranscriptCopy } from "./use-transcript-copy";

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function parseResult(output: string): unknown {
  const first = output.trimStart()[0];
  if (first !== "[" && first !== "{") return output;
  try {
    return JSON.parse(output);
  } catch {
    return output;
  }
}

function displayValue(value: unknown) {
  if (Array.isArray(value) && value.every(item => typeof item === "string")) {
    return value.length ? value.join(", ") : "[]";
  }
  return typeof value === "object" ? JSON.stringify(value, null, 2) : String(value);
}

function displayFields(fields: Record<string, unknown>, t: TranscriptCopy, localize: boolean) {
  return Object.entries(fields).flatMap(([key, value]) => {
    if (isObject(value) && Object.keys(value).length) {
      return Object.entries(value).map(([name, item]) => [`${key}.${name}`, displayValue(item)]);
    }
    const normalized = key.toLowerCase();
    const label =
      localize && Object.hasOwn(t.fields, normalized)
        ? t.fields[normalized as keyof typeof t.fields]
        : key;
    return [[label, displayValue(value)]];
  });
}

export function ParameterGrid({
  fields,
  localize = false,
}: {
  fields: Record<string, unknown>;
  localize?: boolean;
}) {
  const t = useTranscriptCopy();
  return (
    <dl className="grid min-w-0 grid-cols-[minmax(0,34%)_minmax(0,1fr)] items-baseline gap-x-3 gap-y-1.5 text-transcript-meta @sm:grid-cols-[minmax(0,132px)_1fr]">
      {displayFields(fields, t, localize).map(([name, value]) => (
        <Fragment key={name}>
          <dt className={cn("min-w-0 wrap-anywhere text-subtle", !localize && "font-mono")}>
            {name}
          </dt>
          <dd className={cn(codeBody, "tabular-nums")}>{value}</dd>
        </Fragment>
      ))}
    </dl>
  );
}

export function StructuredDetails({ call }: { call: ToolFixture }) {
  const t = useTranscriptCopy();
  const { input, output } = call;
  const args = input?.Arguments ?? input?.arguments;
  const parameters = isObject(args) ? args : input;
  const result = output && parseResult(output);
  const localize = call.category !== "mcp" && call.category !== "extension";
  return (
    <>
      {parameters && Object.keys(parameters).length ? (
        <section className="@container min-w-0">
          <Eyebrow className="mb-1.5 block text-muted-foreground">{t.args}</Eyebrow>
          <ParameterGrid fields={parameters} localize={localize} />
        </section>
      ) : null}
      {output ? (
        <section className={cn(codePanel, "@container")}>
          <div className={cn(panelHeader, "justify-between py-1")}>
            <Eyebrow className="text-muted-foreground">{t.result}</Eyebrow>
            <CopyIconButton value={output} className="text-subtle" />
          </div>
          <div className="max-h-56 min-w-0 overflow-auto px-2.5 py-2">
            {isObject(result) && Object.keys(result).length ? (
              <ParameterGrid fields={result} localize={localize} />
            ) : (
              <pre className={codeBody}>{displayValue(result)}</pre>
            )}
          </div>
        </section>
      ) : null}
    </>
  );
}
