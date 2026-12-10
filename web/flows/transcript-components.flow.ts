import { defineFlow } from "@protohq/cli/flow";

/**
 * End-to-end operator journeys across all six transcript-components session screens (01–06).
 *
 * Covers every state of screens 01–06 (49 states total):
 * - Tool-bound cards (01): pending → issue-card → several-calls / standalone / remote-computer /
 *   long-content, plus render-failed and tool-error branches.
 * - Agent `openui` fences (02): streaming → extension-pending → summary-settled /
 *   extension-unavailable, plus unknown-node / parse-failed / limit-fallback / inert-runtime.
 * - Live cards & actions (03): live-ci-run (mid-flight) → live-updated → live-paused →
 *   live-closed → extension-inactive / extension-removed; action-pending → action-done /
 *   action-failed → Retry; table-overflow (Sentry 100 rows).
 * - Send to session (04): dialog (+ long-text, stale, busy-dialog) → sending → sent / busy-session.
 * - Data answers (05): developer (github-open-tasks, prs-last-month), finance/cloud
 *   (finance-sheet, budget-vs-actual), and growth/sales (mrr, campaign-performance, sales-pipeline).
 * - Everyday & content (06): personal briefing (weather, calendar-today, package-tracking,
 *   restaurant-picks) and content/research/decisions (content-calendar, launch-post,
 *   social-performance, research-sources, choose-plan).
 *
 * `transcript-components-00-vocabulary` (3 states) is intentionally excluded because it is the
 * standalone role-grouped component catalog sheet, not an operator session journey.
 */
export const flow = defineFlow({
  title: "Transcript components",
  spec: "transcript-components",
  start: [
    "tool-pending",
    "fence-streaming",
    "live-ci-run",
    "data-github-tasks",
    "everyday-weather",
  ],
  nodes: {
    // 01 · Tool-bound cards
    "tool-pending": { proto: "transcript-components-01-tool-cards", state: "pending" },
    "tool-issue": { proto: "transcript-components-01-tool-cards", state: "issue-card" },
    "tool-several": { proto: "transcript-components-01-tool-cards", state: "several-calls" },
    "tool-standalone": {
      proto: "transcript-components-01-tool-cards",
      state: "standalone",
      end: true,
    },
    "tool-render-failed": {
      proto: "transcript-components-01-tool-cards",
      state: "render-failed",
      end: true,
    },
    "tool-error": {
      proto: "transcript-components-01-tool-cards",
      state: "tool-error",
      end: true,
    },
    "tool-remote": {
      proto: "transcript-components-01-tool-cards",
      state: "remote-computer",
      end: true,
    },
    "tool-long": {
      proto: "transcript-components-01-tool-cards",
      state: "long-content",
      end: true,
    },

    // 02 · Agent openui fences
    "fence-streaming": { proto: "transcript-components-02-agent-fences", state: "streaming" },
    "fence-ext-pending": {
      proto: "transcript-components-02-agent-fences",
      state: "extension-pending",
    },
    "fence-settled": {
      proto: "transcript-components-02-agent-fences",
      state: "summary-settled",
      end: true,
    },
    "fence-ext-unavailable": {
      proto: "transcript-components-02-agent-fences",
      state: "extension-unavailable",
      end: true,
    },
    "fence-unknown": {
      proto: "transcript-components-02-agent-fences",
      state: "unknown-node",
      end: true,
    },
    "fence-parse-failed": {
      proto: "transcript-components-02-agent-fences",
      state: "parse-failed",
      end: true,
    },
    "fence-limit": {
      proto: "transcript-components-02-agent-fences",
      state: "limit-fallback",
      end: true,
    },
    "fence-inert": {
      proto: "transcript-components-02-agent-fences",
      state: "inert-runtime",
      end: true,
    },

    // 03 · Live cards & actions
    "live-ci-run": { proto: "transcript-components-03-live-and-actions", state: "live-ci-run" },
    "live-updated": { proto: "transcript-components-03-live-and-actions", state: "live-updated" },
    "live-paused": { proto: "transcript-components-03-live-and-actions", state: "live-paused" },
    "live-closed": { proto: "transcript-components-03-live-and-actions", state: "live-closed" },
    "action-pending": {
      proto: "transcript-components-03-live-and-actions",
      state: "action-pending",
    },
    "action-done": {
      proto: "transcript-components-03-live-and-actions",
      state: "action-done",
      end: true,
    },
    "action-failed": {
      proto: "transcript-components-03-live-and-actions",
      state: "action-failed",
    },
    "ext-inactive": {
      proto: "transcript-components-03-live-and-actions",
      state: "extension-inactive",
      end: true,
    },
    "ext-removed": {
      proto: "transcript-components-03-live-and-actions",
      state: "extension-removed",
      end: true,
    },
    "table-overflow": {
      proto: "transcript-components-03-live-and-actions",
      state: "table-overflow",
    },

    // 04 · Send to session
    "send-dialog": { proto: "transcript-components-04-send-to-session", state: "dialog" },
    "send-long": { proto: "transcript-components-04-send-to-session", state: "long-text" },
    "send-stale": { proto: "transcript-components-04-send-to-session", state: "stale" },
    "send-sending": { proto: "transcript-components-04-send-to-session", state: "sending" },
    "send-busy-dialog": { proto: "transcript-components-04-send-to-session", state: "busy-dialog" },
    "send-busy": {
      proto: "transcript-components-04-send-to-session",
      state: "busy-session",
      end: true,
    },
    "send-sent": { proto: "transcript-components-04-send-to-session", state: "sent", end: true },

    // 05 · Data answers
    "data-github-tasks": {
      proto: "transcript-components-05-data-answers",
      state: "github-open-tasks",
    },
    "data-prs-month": {
      proto: "transcript-components-05-data-answers",
      state: "prs-last-month",
      end: true,
    },
    "data-finance-sheet": {
      proto: "transcript-components-05-data-answers",
      state: "finance-sheet",
    },
    "data-budget-actual": {
      proto: "transcript-components-05-data-answers",
      state: "budget-vs-actual",
      end: true,
    },
    "data-mrr": { proto: "transcript-components-05-data-answers", state: "mrr" },
    "data-campaign": {
      proto: "transcript-components-05-data-answers",
      state: "campaign-performance",
    },
    "data-pipeline": {
      proto: "transcript-components-05-data-answers",
      state: "sales-pipeline",
      end: true,
    },

    // 06 · Everyday & content
    "everyday-weather": { proto: "transcript-components-06-everyday", state: "weather" },
    "everyday-calendar": { proto: "transcript-components-06-everyday", state: "calendar-today" },
    "everyday-package": {
      proto: "transcript-components-06-everyday",
      state: "package-tracking",
      end: true,
    },
    "everyday-restaurants": {
      proto: "transcript-components-06-everyday",
      state: "restaurant-picks",
      end: true,
    },
    "content-calendar": {
      proto: "transcript-components-06-everyday",
      state: "content-calendar",
    },
    "content-launch-post": {
      proto: "transcript-components-06-everyday",
      state: "launch-post",
    },
    "content-social": {
      proto: "transcript-components-06-everyday",
      state: "social-performance",
      end: true,
    },
    "research-sources": {
      proto: "transcript-components-06-everyday",
      state: "research-sources",
      end: true,
    },
    "decision-choose-plan": {
      proto: "transcript-components-06-everyday",
      state: "choose-plan",
    },
  },
  edges: [
    // 01
    ["tool-pending", "tool-issue", { on: "Card finishes rendering" }],
    ["tool-pending", "tool-render-failed", { on: "Extension render fails" }],
    ["tool-pending", "tool-error", { on: "Tool call returns error" }],
    ["tool-issue", "tool-several", { on: "Turn folds after 4 calls" }],
    ["tool-issue", "tool-standalone", { on: "Provider omits tool call ID" }],
    ["tool-issue", "tool-remote", { on: "Session runs on linked computer" }],
    ["tool-issue", "tool-long", { on: "Issue has long content" }],
    ["tool-several", "send-dialog", { on: "Send failure summary", kind: "overlay" }],

    // 02
    ["fence-streaming", "fence-ext-pending", { on: "Extension nodes stream in" }],
    ["fence-ext-pending", "fence-settled", { on: "Extension nodes resolve" }],
    ["fence-ext-pending", "fence-ext-unavailable", { on: "Extension is disabled" }],
    ["fence-streaming", "fence-unknown", { on: "Unknown component dropped" }],
    ["fence-streaming", "fence-parse-failed", { on: "Fence fails to parse" }],
    ["fence-streaming", "fence-limit", { on: "Node limit exceeded" }],
    ["fence-streaming", "fence-inert", { on: "Runtime features stripped" }],

    // 03
    ["live-ci-run", "live-updated", { on: "e2e-chromium fails, e2e-webkit starts" }],
    ["live-updated", "live-paused", { on: "Extension misses 3 acks" }],
    ["live-paused", "live-closed", { on: "Card leaves viewport for 10s" }],
    ["live-closed", "ext-inactive", { on: "Extension disabled" }],
    ["live-closed", "ext-removed", { on: "Extension removed" }],
    ["live-updated", "action-pending", { on: "Run settles · Re-run failed jobs" }],
    ["action-pending", "action-done", { on: "Re-run queued" }],
    ["action-pending", "action-failed", { on: "Rate limit hit" }],
    ["action-failed", "action-pending", { on: "Retry" }],
    ["live-ci-run", "table-overflow", { on: "Sentry issue fetched" }],
    ["table-overflow", "send-dialog", { on: "Send stack trace to session", kind: "overlay" }],

    // 04
    ["live-updated", "send-dialog", { on: "Send failure summary", kind: "overlay" }],
    ["send-dialog", "live-updated", { on: "Cancel" }],
    ["send-dialog", "send-long", { on: "Message exceeds 240 px", kind: "overlay" }],
    ["send-dialog", "send-stale", { on: "Newer live frame updates message", kind: "overlay" }],
    ["send-dialog", "send-sending", { on: "Send", kind: "overlay" }],
    ["send-long", "send-sending", { on: "Send", kind: "overlay" }],
    ["send-stale", "send-sending", { on: "Send", kind: "overlay" }],
    ["send-sending", "send-sent", { on: "Session is idle" }],
    ["live-updated", "send-busy-dialog", { on: "Send while turn runs", kind: "overlay" }],
    ["send-busy-dialog", "send-busy", { on: "Send" }],
    ["send-sending", "send-busy", { on: "Session is busy" }],
    ["send-busy", "send-sent", { on: "Steer" }],

    // 05 · Data answers
    ["data-github-tasks", "data-prs-month", { on: "Ask for last month's PR volume" }],
    ["data-github-tasks", "data-finance-sheet", { on: "Switch to Q3 finance sheet" }],
    ["data-finance-sheet", "data-budget-actual", { on: "Check December cloud budget" }],
    ["data-finance-sheet", "data-mrr", { on: "Ask for current MRR" }],
    ["data-mrr", "data-campaign", { on: "Check spring campaign vs last week" }],
    ["data-campaign", "data-pipeline", { on: "Inspect Q4 sales pipeline" }],

    // 06 · Everyday & content
    ["everyday-weather", "everyday-calendar", { on: "Check today's meetings" }],
    ["everyday-calendar", "everyday-package", { on: "Track incoming delivery" }],
    ["everyday-calendar", "everyday-restaurants", { on: "Find dinner near Chiado" }],
    ["everyday-calendar", "content-calendar", { on: "Plan next week's posts" }],
    ["content-calendar", "content-launch-post", { on: "Draft Monday launch post" }],
    ["content-launch-post", "content-social", { on: "Review last week's post reach" }],
    [
      "content-launch-post",
      "send-dialog",
      { on: "Send active variant to session", kind: "overlay" },
    ],
    ["everyday-calendar", "research-sources", { on: "Check EU AI Act updates" }],
    ["everyday-calendar", "decision-choose-plan", { on: "Compare hosting tiers" }],
    ["decision-choose-plan", "send-dialog", { on: "Pick plan option", kind: "overlay" }],
  ],
});
