import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
/**
 * Detail-page rule descriptors for a persisted trigger (Starts / Only if
 * descriptors, webhook path). The sentence itself is
 * `describeAutomation()` in `automation-sentence.ts`. Pure derivation.
 */

import { ruleText } from "./automation-filter-rules";
import {
  readyTriggerInterval,
  readyTriggerOf,
  triggerEventDef,
} from "./automation-trigger-templates";
import type { EventIconKey } from "./trigger-catalog";
import { parseEventSelection } from "./trigger-event-id";
import { humanizeFilterKey, triggerFilterEntries } from "./trigger-filter";
import type { AutomationTrigger } from "../types";

export interface TriggerWhenDescriptor {
  icon: EventIconKey;
  headline: string;
  /** Raw runtime event id shown as the mono pill. */
  eventId: string;
  sub: string | null;
}

export interface TriggerIfClause {
  /** Lead-in prose ending in "is", e.g. `Stop reason is` / `and branch is`. */
  lead: string;
  /** Exact-match value rendered as a badge. */
  value: string;
}

/** Quiet path line under the If row: prose lead plus the raw filter paths. */
export interface TriggerIfPathNote {
  lead: string;
  paths: string[];
}

export interface TriggerIfDescriptor {
  /** Empty when the trigger has no filter ("Any event of this kind"). */
  clauses: TriggerIfClause[];
  /** Typed rules as phrases, such as `Labels contains bug`. All of them must match too. */
  rules: string[];
  note: TriggerIfPathNote | null;
}

/** Event display label for the subhead pill and the rail Event row. */
export function triggerEventLabel(trigger: AutomationTrigger, locale = getLocale()): string {
  return triggerEventDef(trigger, locale)?.label ?? (trigger.template_id || trigger.event);
}

export function describeTriggerWhen(
  trigger: AutomationTrigger,
  workspaceName: string | null,
  locale = getLocale()
): TriggerWhenDescriptor {
  const selection = parseEventSelection(trigger.event, locale);
  const icon = triggerEventDef(trigger, locale)?.icon ?? "extension";
  const ready = readyTriggerOf(trigger);
  if (ready) {
    return {
      icon,
      headline:
        ready === "file.changed"
          ? m.automation_when_a_file_changes({}, { locale })
          : m.automation_when_a_new_github_issue_opens({}, { locale }),
      eventId: trigger.event,
      sub: readyTriggerInterval(trigger, locale),
    };
  }
  const workspaceSub =
    trigger.scope === "workspace"
      ? m
          .automation_in_project_name(
            { name: workspaceName ?? trigger.workspace_id ?? "" },
            { locale }
          )
          .trimEnd()
      : m.automation_in_any_project_2({}, { locale });
  switch (selection.catalogId) {
    case "session.created":
      return {
        icon,
        headline: m.automation_a_session_starts_2({}, { locale }),
        eventId: trigger.event,
        sub: workspaceSub,
      };
    case "session.stopped":
      return {
        icon,
        headline: m.automation_a_session_stops_2({}, { locale }),
        eventId: trigger.event,
        sub: workspaceSub,
      };
    case "hook.completed":
      return {
        icon,
        headline: m.automation_hook_hookname_completed(
          { hookName: selection.hookName },
          { locale }
        ),
        eventId: trigger.event,
        sub: m.automation_runs_when_this_hook_finishes({}, { locale }),
      };
    case "webhook":
      return {
        icon,
        headline: m.automation_another_app_calls_this_link({}, { locale }),
        eventId: trigger.event,
        sub: m.automation_requests_must_be_signed_with_the_secret_unsigned({}, { locale }),
      };
    default:
      return {
        icon,
        headline: m.automation_extension_event({}, { locale }),
        eventId: trigger.template_id || trigger.event,
        sub: m.automation_anywhere_in_compozyos({}, { locale }),
      };
  }
}

export function describeTriggerIf(
  trigger: AutomationTrigger,
  locale = getLocale()
): TriggerIfDescriptor {
  const entries = triggerFilterEntries(trigger);
  const rules = (trigger.filter_rules ?? []).map(rule => ruleText(rule, locale));
  if (entries.length === 0) {
    return { clauses: [], rules, note: null };
  }
  const clauses = entries.map(([key, value], index) => {
    const prose = humanizeFilterKey(key, locale);
    const lead =
      index === 0
        ? m.automation_value_value2_is(
            { value: prose.charAt(0).toUpperCase(), value2: prose.slice(1) },
            { locale }
          )
        : m.automation_and_prose_is({ prose }, { locale });
    return { lead, value };
  });
  const paths = entries.map(([key]) => key);
  const note =
    entries.length === 1
      ? { lead: m.automation_exact_match_on({}, { locale }), paths }
      : { lead: m.automation_and_of({}, { locale }), paths };
  return { clauses, rules, note };
}

/**
 * Local delivery path for a webhook trigger, from its persisted fields only.
 * Mirrors the runtime route `/api/webhooks/{global|workspaces/{ws}}/{slug}--{id}`;
 * null when the trigger is not webhook-backed or the identity is incomplete.
 */
export function triggerWebhookPath(trigger: AutomationTrigger): string | null {
  if (trigger.event !== "webhook") return null;
  const slug = trigger.endpoint_slug?.trim();
  const webhookId = trigger.webhook_id?.trim();
  if (!slug || !webhookId) return null;
  const base =
    trigger.scope === "workspace" && trigger.workspace_id
      ? `workspaces/${trigger.workspace_id}`
      : "global";
  return `/api/webhooks/${base}/${slug}--${webhookId}`;
}

/**
 * Signed-delivery example for the local webhook path. Header names are the ones
 * the daemon actually verifies (`internal/api/core/automation.go`), not the
 * shortened prototype spelling.
 */
export function triggerWebhookCurl(path: string): string {
  return [
    `curl -sS -X POST "$COMPOZY_BASE${path}" \\`,
    `  -H "Content-Type: application/json" \\`,
    `  -H "X-Compozy-Webhook-Timestamp: <unix>" \\`,
    `  -H "X-Compozy-Webhook-Signature: sha256=<hmac>" \\`,
    `  -H "X-Compozy-Webhook-Delivery-ID: <unique>" \\`,
    `  -d '<json payload>'`,
  ].join("\n");
}
