import { Fragment } from "react";

import { isToolImagePayload } from "@compozy/client-core";
import { CopyIconButton, Eyebrow, cn } from "@compozy/ui";

import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/transcript_tools";
import { mcpServerName, toolIdentity } from "../../lib/tool-identity";
import { readTerminalEnvelope } from "../../lib/session-terminal-tools";
import type { UIMessage } from "../../types";
import { getToolLabel } from "../../lib/tool-labels";
import { toolVisualKind } from "../../lib/session-tool-visual-state";
import { payloadOverflows } from "../../lib/session-payload-truncation";
import { DisclosureOwner } from "../../contexts/transcript-disclosures-provider";
import { DetailPayload } from "./detail-payload";
import { TranscriptToolIcon } from "./tool-icon";

const codeBody =
  "min-w-0 font-mono text-transcript-meta leading-5 wrap-anywhere whitespace-pre-wrap text-fg";
const codePanel = "min-w-0 overflow-hidden rounded-lg border border-line-soft bg-code-bg";
const panelHeader = "flex min-w-0 items-center gap-2 border-b border-line-soft px-2.5 py-1.5";
const fieldLabels = new Map(
  Object.entries({
    branch: m.transcript_tools_field_branch,
    base_ref: m.transcript_tools_field_base_ref,
    path: m.transcript_tools_field_path,
    query: m.transcript_tools_field_query,
    options: m.transcript_tools_field_options,
    commandline: m.transcript_tools_field_commandline,
    file_path: m.transcript_tools_field_file_path,
    limit: m.transcript_tools_field_limit,
    session_id: m.transcript_tools_field_session_id,
    message: m.transcript_tools_field_message,
    name: m.transcript_tools_field_name,
    source: m.transcript_tools_field_source,
    destination: m.transcript_tools_field_destination,
    recursive: m.transcript_tools_field_recursive,
    kind: m.transcript_tools_field_kind,
    repository: m.transcript_tools_field_repository,
    pull_request: m.transcript_tools_field_pull_request,
    condition: m.transcript_tools_field_condition,
    format: m.transcript_tools_field_format,
    status: m.transcript_tools_field_status,
    monitor_id: m.transcript_tools_field_monitor_id,
    worktree_id: m.transcript_tools_field_worktree_id,
    scope: m.transcript_tools_field_scope,
    file: m.transcript_tools_field_file,
    title: m.transcript_tools_field_title,
    delivery: m.transcript_tools_field_delivery,
  })
);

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

interface DisplayField {
  key: string;
  label: string;
  value: string;
}

function displayFields(
  fields: Record<string, unknown>,
  locale: Locale,
  localize: boolean
): DisplayField[] {
  return Object.entries(fields).flatMap(([key, value]): DisplayField[] => {
    if (isObject(value) && Object.keys(value).length) {
      return Object.entries(value).map(([name, item]) => ({
        key: `${key}.${name}`,
        label: `${key}.${name}`,
        value: displayValue(item),
      }));
    }
    const normalized = key.toLowerCase();
    const label = localize ? (fieldLabels.get(normalized)?.({}, { locale }) ?? key) : key;
    return [{ key, label, value: displayValue(value) }];
  });
}

function ParameterGrid({
  fields,
  localize = false,
}: {
  fields: Record<string, unknown>;
  localize?: boolean;
}) {
  const locale = useLocale();
  return (
    <dl className="grid min-w-0 grid-cols-[minmax(0,34%)_minmax(0,1fr)] items-baseline gap-x-3 gap-y-1.5 text-transcript-meta @sm:grid-cols-[minmax(0,132px)_1fr]">
      {displayFields(fields, locale, localize).map(field => (
        <Fragment key={field.key}>
          <dt className={cn("min-w-0 wrap-anywhere text-subtle", !localize && "font-mono")}>
            {field.label}
          </dt>
          <dd className={cn(codeBody, "tabular-nums")}>
            {payloadOverflows(field.value) ? (
              <DetailPayload
                text={field.value}
                downloadName={`${field.key}.txt`}
                className={codeBody}
              />
            ) : (
              field.value
            )}
          </dd>
        </Fragment>
      ))}
    </dl>
  );
}

export function ResultList({ items, steps }: { items: unknown[]; steps: boolean }) {
  const locale = useLocale();
  const count = items.length.toLocaleString(locale);
  const label = steps
    ? items.length === 1
      ? m.transcript_tools_step_count_one
      : m.transcript_tools_step_count_many
    : items.length === 1
      ? m.transcript_tools_tool_found_one
      : m.transcript_tools_tool_found_many;
  const seen = new Map<string, number>();
  return (
    <section>
      <Eyebrow>{label({ count }, { locale })}</Eyebrow>
      <ol className={steps ? "session-rail flex min-w-0 flex-col" : "divide-y divide-line-soft"}>
        {items.map(item => {
          const data = isObject(item) ? item : {};
          const name = String(
            data.toolName ??
              data.tool_name ??
              data.name ??
              data.tool_id ??
              data.id ??
              displayValue(item)
          );
          const occurrence = (seen.get(name) ?? 0) + 1;
          seen.set(name, occurrence);
          const category = typeof data.toolCategory === "string" ? data.toolCategory : undefined;
          const target = String(
            data.toolTarget ?? data.target ?? data.description ?? data.title ?? ""
          );
          return (
            <li
              key={name + ":" + occurrence}
              className={
                steps
                  ? "session-rail-step flex min-w-0 items-start gap-2 py-0.5 before:left-[13px]! after:left-[13px]!"
                  : "py-1"
              }
            >
              {steps ? (
                <TranscriptToolIcon
                  tool={{
                    toolName: name,
                    ...(category ? { toolCategory: category } : {}),
                  }}
                  kind={toolVisualKind(name)}
                />
              ) : null}
              <div className="min-w-0 flex-1">
                <span className="font-medium wrap-anywhere text-fg">
                  {steps && name.startsWith("compozy__")
                    ? getToolLabel(name, "past", locale)
                    : name}
                </span>
                {target ? (
                  <span className="ml-2 text-transcript-meta wrap-anywhere text-subtle">
                    {target}
                  </span>
                ) : null}
                {steps && data.status ? (
                  <span className="ml-2 text-transcript-caption">{String(data.status)}</span>
                ) : null}
                {data.error ? (
                  <pre className="wrap-anywhere whitespace-pre-wrap text-destructive">
                    {displayValue(data.error)}
                  </pre>
                ) : null}
              </div>
            </li>
          );
        })}
      </ol>
    </section>
  );
}

function extractStructuredPayload(message: UIMessage) {
  const server = mcpServerName(message);
  const identity = toolIdentity(message);
  const localize = !server && !identity.startsWith("ext__");
  const result = message.toolResult;
  const raw = readTerminalEnvelope(result?.rawOutput);
  const text = result?.stdout ?? result?.content;
  const output =
    raw.structuredContent ??
    (text ? parseResult(text) : Object.keys(raw).length > 0 ? raw : undefined);
  // Images show under the row. Their emptied blocks are no result to read.
  const value = result?.images && isToolImagePayload(output) ? undefined : output;
  const record = isObject(value) ? value : {};
  const tools = record.tools ?? record.results ?? value;
  const steps = record.steps ?? message.toolInput?.steps;
  const isSearch = identity === "ToolSearch" || identity === "compozy__tool_search";
  const hasInput = Boolean(message.toolInput && Object.keys(message.toolInput).length > 0);
  let outputValue: unknown = value;
  if (isObject(value) && Array.isArray(record.steps)) {
    const rest = Object.fromEntries(Object.entries(record).filter(([key]) => key !== "steps"));
    outputValue = Object.keys(rest).length > 0 ? rest : undefined;
  }
  return {
    server,
    localize,
    value: outputValue,
    hasSteps: Array.isArray(steps),
    steps: Array.isArray(steps) ? steps : null,
    searchTools: isSearch && Array.isArray(tools) ? tools : null,
    showOutput: outputValue !== undefined && !(isSearch && Array.isArray(tools)),
    hasInput,
  };
}

function StructuredOutputPanel({
  value,
  localize,
  downloadName,
}: {
  value: unknown;
  localize: boolean;
  downloadName: string;
}) {
  const locale = useLocale();
  return (
    <section className={cn(codePanel, "@container")} data-slot="tool-call-row-output">
      <div className={cn(panelHeader, "justify-between")}>
        <Eyebrow>{m.transcript_tools_result({}, { locale })}</Eyebrow>
        <CopyIconButton
          value={() => displayValue(value)}
          copyLabel={m.transcript_tools_copy_output({}, { locale })}
        />
      </div>
      <div className="max-h-56 min-w-0 overflow-auto px-2.5 py-2">
        {isObject(value) ? (
          <ParameterGrid fields={value} localize={localize} />
        ) : (
          <DetailPayload
            text={displayValue(value)}
            downloadName={downloadName}
            className={codeBody}
          />
        )}
      </div>
    </section>
  );
}

export function StructuredToolContent({ message }: { message: UIMessage }) {
  const locale = useLocale();
  const model = extractStructuredPayload(message);
  return (
    <>
      {model.server ? (
        <Eyebrow>{m.transcript_tools_mcp_server({ server: model.server }, { locale })}</Eyebrow>
      ) : null}
      {model.hasInput && message.toolInput ? (
        <section className="@container min-w-0" data-slot="tool-call-row-input">
          <Eyebrow className="mb-1.5 block text-muted-foreground">
            {m.transcript_tools_parameters({}, { locale })}
          </Eyebrow>
          <ParameterGrid fields={message.toolInput} localize={model.localize} />
        </section>
      ) : null}
      {model.steps ? <ResultList items={model.steps} steps /> : null}
      {model.searchTools ? <ResultList items={model.searchTools} steps={false} /> : null}
      {model.showOutput ? (
        // A result field can have the name of a parameter.
        <DisclosureOwner id="result">
          <StructuredOutputPanel
            value={model.value}
            localize={model.localize}
            downloadName={`${message.toolName ?? "tool"}-output.txt`}
          />
        </DisclosureOwner>
      ) : null}
    </>
  );
}
