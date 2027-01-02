import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
/**
 * Pure derivation of the trigger live-preview view-model from the form draft.
 *
 * Everything the event preview shows — the sample-event JSON with matched
 * filter keys, the selected target, displayed request, match badge, and
 * webhook endpoint/curl — is computed from `draft`.
 * No React, no side effects: the orchestrator wraps a single call in `useMemo`.
 */

import type {
  AutomationFilterRule,
  CreateAutomationTriggerRequest,
  UpdateAutomationTriggerRequest,
} from "../types";
import { exactMatches, ruleMatches, rulePath } from "./automation-filter-match";
import {
  buildAutomationTriggerRequest,
  projectAutomationTriggerRequest,
  type AutomationEditorMode,
  type AutomationRequestProjection,
} from "./automation-requests";
import { isCheckObject } from "./automation-precheck";
import { AGENT_INSTANCE_TARGET_KIND } from "./automation-drafts";
import { triggerEventDef } from "./automation-trigger-templates";
import { projectAutomationTarget, type AutomationTargetProjection } from "./automation-target";
import {
  ENVELOPE_KEYS,
  availableDataFields,
  type EnvelopeScope,
  type EventDef,
  type TriggerEnvelope,
} from "./trigger-catalog";
import {
  formatEventKind,
  parseEventSelection,
  sampleEventKind,
  type EventSelection,
} from "./trigger-event-id";
import {
  renderTemplate,
  tokenizeTemplate,
  type RenderToken,
  type TemplateToken,
} from "./trigger-template";

export interface WorkspaceOption {
  id: string;
  name: string;
}

export interface TriggerPreviewContext {
  mode?: AutomationEditorMode;
  targetIssue?: string | null;
}

export type MatchState = "all" | "match" | "nomatch";

export type JsonRow =
  | { id: string; kind: "open"; indent: number; label?: string }
  | { id: string; kind: "close"; indent: number; comma: boolean }
  | {
      id: string;
      kind: "pair";
      indent: number;
      keyName: string;
      value: string;
      comma: boolean;
      highlighted: boolean;
    };

export interface CurlSegment {
  text: string;
  tone?: "keyword" | "string";
}
export type CurlLine = CurlSegment[];

export interface WebhookPreview {
  url: string;
  curl: CurlLine[];
}

export interface TriggerPreviewModel {
  eventKind: string;
  json: JsonRow[];
  matchState: MatchState;
  matchLabel: string;
  /** The first condition the sample fails, for "Stop reason must be error." */
  failingCondition: { key: string; value: string } | null;
  /** The first typed rule that the sample fails, when each condition matches. */
  failingRule: AutomationFilterRule | null;
  rendered: RenderToken[];
  templateTokens: TemplateToken[];
  request: AutomationRequestProjection<
    CreateAutomationTriggerRequest | UpdateAutomationTriggerRequest
  >;
  target: AutomationTargetProjection;
  targetIssue: string | null;
  webhook: WebhookPreview | null;
}

type Draft = CreateAutomationTriggerRequest;
type Filter = Record<string, string>;

function getFilter(draft: Draft): Filter {
  return (draft.filter ?? {}) as Filter;
}

function activeFilterEntries(filter: Filter): Array<[string, string]> {
  return Object.entries(filter).filter(([key]) => key.trim() !== "");
}

// Draft scopes accept the "user"/"@user" input aliases; emitted envelopes keep the stored "global".
function envelopeScope(scope: Draft["scope"]): EnvelopeScope {
  return scope === "workspace" ? "workspace" : "global";
}

/** The daemon adds the fields of a JSON payload next to the fields of the link. */
function payloadFields(payload: string | undefined): Record<string, string> {
  const fields: unknown = JSON.parse(payload ?? "{}");
  return isCheckObject(fields)
    ? Object.fromEntries(Object.entries(fields).map(([key, value]) => [key, String(value)]))
    : {};
}

function buildEnvelope(
  draft: Draft,
  def: EventDef | undefined,
  selection: EventSelection
): TriggerEnvelope {
  if (!def) {
    return {
      kind: draft.event?.trim() || "event",
      scope: envelopeScope(draft.scope),
      workspace_id: draft.scope === "workspace" ? (draft.workspace_id ?? "") : "",
      source: "observer",
      data: {},
    };
  }

  const isWebhook = def.family === "webhook";
  const link = isWebhook ? linkWorkspace(draft) : "";
  const workspaceId = isWebhook
    ? link
    : draft.scope === "workspace"
      ? (draft.workspace_id ?? "")
      : "";
  const data = { ...(isWebhook ? payloadFields(def.sample.data.payload) : {}), ...def.sample.data };
  if (def.family === "fixed") data.workspace_id = workspaceId;
  if (def.family === "hook" && selection.hookName) data.hook_name = selection.hookName;
  return {
    kind: sampleEventKind(selection, def.sample.kind),
    scope: isWebhook ? (link ? "workspace" : "global") : envelopeScope(draft.scope),
    workspace_id: workspaceId,
    source: def.sample.source,
    data,
  };
}

/** The example event of a trigger, with the project and the names that the draft has. */
export function buildSampleEvent(draft: Draft, locale = getLocale()): TriggerEnvelope {
  const normalized = buildAutomationTriggerRequest(draft);
  const selection = parseEventSelection(normalized.event ?? "", locale);
  return buildEnvelope(normalized, triggerEventDef(normalized, locale), selection);
}

/** The first active condition the sample envelope fails, or `null` when all match. */
function firstFailingCondition(
  env: TriggerEnvelope,
  filter: Filter
): { key: string; value: string } | null {
  for (const [key, value] of activeFilterEntries(filter)) {
    if (!exactMatches(key, value, env)) return { key, value };
  }
  return null;
}

function appendObject(
  obj: Record<string, unknown>,
  indent: number,
  prefix: string,
  filteredKeys: ReadonlySet<string>,
  rows: JsonRow[]
): void {
  const entries = Object.entries(obj);
  entries.forEach(([key, value], index) => {
    const comma = index < entries.length - 1;
    const fullKey = prefix ? `${prefix}.${key}` : key;
    if (value !== null && typeof value === "object") {
      rows.push({ id: `open:${fullKey}`, kind: "open", indent, label: key });
      appendObject(value as Record<string, unknown>, indent + 1, fullKey, filteredKeys, rows);
      rows.push({ id: `close:${fullKey}`, kind: "close", indent, comma });
    } else {
      rows.push({
        id: `pair:${fullKey}`,
        kind: "pair",
        indent,
        keyName: key,
        value: String(value),
        comma,
        highlighted: filteredKeys.has(fullKey),
      });
    }
  });
}

function buildJsonRows(env: TriggerEnvelope, filteredKeys: ReadonlySet<string>): JsonRow[] {
  const rows: JsonRow[] = [{ id: "open:$", kind: "open", indent: 0 }];
  appendObject(
    {
      kind: env.kind,
      scope: env.scope,
      workspace_id: env.workspace_id,
      source: env.source,
      data: env.data,
    },
    1,
    "",
    filteredKeys,
    rows
  );
  rows.push({ id: "close:$", kind: "close", indent: 0, comma: false });
  return rows;
}

/**
 * The project a link lives in: only a link that tells an always-on agent keeps one (the daemon then
 * serves it under `/api/webhooks/workspaces/{workspace_id}/…`); every other link is global.
 */
function linkWorkspace(draft: Draft): string {
  return draft.target_kind === AGENT_INSTANCE_TARGET_KIND && draft.scope === "workspace"
    ? (draft.workspace_id?.trim() ?? "")
    : "";
}

/** Real webhook endpoint path: global, or under its project when the link kept one. */
export function webhookUrl(draft: Draft): string {
  const slug = draft.endpoint_slug?.trim() || "slug";
  const id = draft.webhook_id?.trim() || "wbh_id";
  const workspace = linkWorkspace(draft);
  return workspace
    ? `/api/webhooks/workspaces/${workspace}/${slug}--${id}`
    : `/api/webhooks/global/${slug}--${id}`;
}

function buildWebhookCurl(url: string): CurlLine[] {
  return [
    [{ text: "curl", tone: "keyword" }, { text: " -X POST \\" }],
    [{ text: `  https://your-host${url} \\` }],
    [
      { text: "  -H " },
      { text: '"X-Compozy-Webhook-Signature: sha256=…"', tone: "string" },
      { text: " \\" },
    ],
    [
      { text: "  -H " },
      { text: '"X-Compozy-Webhook-Timestamp: …"', tone: "string" },
      { text: " \\" },
    ],
    [{ text: "  -d " }, { text: `'{"action":"deploy_started"}'`, tone: "string" }],
  ];
}

/**
 * Drops filter conditions whose key is not valid for the freshly-selected
 * event. Open-payload events keep any `data.<path>`; fixed events keep only
 * envelope keys and their declared data fields.
 */
export function retainValidFilters(filter: Filter, def: EventDef | undefined): Filter {
  if (!def) return filter;
  const valid = new Set<string>([...ENVELOPE_KEYS, ...availableDataFields(def)]);
  const next: Filter = {};
  for (const [key, value] of Object.entries(filter)) {
    if (valid.has(key) || (def.openPayload && key.startsWith("data."))) {
      next[key] = value;
    }
  }
  return next;
}

export function buildTriggerPreview(
  draft: Draft,
  context: TriggerPreviewContext = {},
  locale = getLocale()
): TriggerPreviewModel {
  const request = projectAutomationTriggerRequest(draft, context.mode ?? "create");
  const normalizedDraft = buildAutomationTriggerRequest(draft);
  const target = projectAutomationTarget(normalizedDraft);
  const selection = parseEventSelection(normalizedDraft.event ?? "", locale);
  const def = triggerEventDef(normalizedDraft, locale);
  const env = buildEnvelope(normalizedDraft, def, selection);
  const filter = getFilter(normalizedDraft);
  const filteredKeys = new Set(Object.keys(filter).filter(key => key.trim() !== ""));
  const active = activeFilterEntries(filter);
  const rules = normalizedDraft.filter_rules ?? [];
  for (const rule of rules) filteredKeys.add(rulePath(rule.field));

  const failingCondition = active.length === 0 ? null : firstFailingCondition(env, filter);
  const failingRule =
    failingCondition === null ? (rules.find(rule => !ruleMatches(rule, env)) ?? null) : null;
  let matchState: MatchState;
  let matchLabel: string;
  if (active.length === 0 && rules.length === 0) {
    matchState = "all";
    matchLabel = m.automation_starts_on_every_event({}, { locale });
  } else if (failingCondition === null && failingRule === null) {
    matchState = "match";
    matchLabel = m.automation_matches_this_sample({}, { locale });
  } else {
    matchState = "nomatch";
    matchLabel = m.automation_wont_start_on_this_sample({}, { locale });
  }

  const url = def?.family === "webhook" ? webhookUrl(normalizedDraft) : null;

  return {
    eventKind: normalizedDraft.template_id ? env.kind : formatEventKind(selection, locale),
    json: buildJsonRows(env, filteredKeys),
    matchState,
    matchLabel,
    failingCondition,
    failingRule,
    rendered: renderTemplate(normalizedDraft.prompt ?? "", env),
    templateTokens: tokenizeTemplate(normalizedDraft.prompt ?? ""),
    request,
    target,
    targetIssue: context.targetIssue ?? null,
    webhook: url ? { url, curl: buildWebhookCurl(url) } : null,
  };
}
