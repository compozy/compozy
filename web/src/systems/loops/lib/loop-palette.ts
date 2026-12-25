import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { foldSearchText, searchTextIncludes } from "@compozy/ui";
import type { RawLoopNode } from "./codec";
import type { LoopNodeClass } from "./loop-graph";

export interface PaletteItem {
  label: string;
  /** The kind badge shown on the palette row (a ToolID for tool actions). */
  kindLabel: string;
  nodeClass: LoopNodeClass;
  /** Builds the seed raw node for a generated id. */
  buildRaw: (id: string) => RawLoopNode;
  /** Base for the generated snake_case node id. */
  idBase: string;
  hint?: string;

  keywords?: string[];
}

export interface PaletteGroup {
  label: string;
  items: PaletteItem[];
}

const createLoopPalette = (locale = getLocale()): PaletteGroup[] => [
  {
    label: m.loops_action({}, { locale }),
    items: [
      {
        label: m.loops_run_agent({}, { locale }),
        kindLabel: "run-agent",
        nodeClass: "action",
        idBase: "run_agent",
        buildRaw: id => ({
          id,
          class: "action",
          kind: "run-agent",
          params: { agent: "", prompt: "" },
          session: { isolated: true },
          timeout: "30m",
          // `retry.max` is retired (`retry_max_unsupported`); `max_attempts` is the key the
          // runtime resolves into the attempt budget (`lifecycle_config.go`).
          retry: { max_attempts: 2 },
        }),
      },
      {
        label: m.loops_goal({}, { locale }),
        kindLabel: "goal",
        nodeClass: "action",
        idBase: "goal",
        hint: m.loops_advances_one_continuous_agent_session_until_an_external({}, { locale }),
        buildRaw: id => ({
          id,
          class: "action",
          kind: "goal",
          params: {
            agent: "",
            objective: "",
            judge: [{ id: "criterion_1", type: "command", check: "" }],
            max_turns: 20,
            on_exhausted: "halt",
          },
          session: { mode: "continuous" },
          retry: { max_attempts: 2, on_failure: "fresh_session" },
        }),
      },
      {
        label: m.loops_run_loop({}, { locale }),
        kindLabel: "run-loop",
        nodeClass: "action",
        idBase: "run_loop",
        buildRaw: id => ({
          id,
          class: "action",
          kind: "run-loop",
          params: { loop: "", mode: "await" },
        }),
      },
      {
        label: m.loops_transform({}, { locale }),
        kindLabel: "transform",
        nodeClass: "action",
        idBase: "transform",
        buildRaw: id => ({ id, class: "action", kind: "transform", params: { map: {} } }),
      },
      {
        label: m.loops_call_tool({}, { locale }),
        // Intent-revealing (the seeded node has kind ""); not a literal kind like the others.
        kindLabel: "tool…",
        nodeClass: "action",
        idBase: "call_tool",
        hint: m.loops_adds_a_blank_toolid_action_set_the_tool({}, { locale }),
        buildRaw: id => ({ id, class: "action", kind: "", params: {} }),
      },
    ],
  },
  {
    label: m.loops_control({}, { locale }),
    items: [
      {
        label: m.loops_fan_out({}, { locale }),
        kindLabel: "fan-out",
        nodeClass: "control",
        idBase: "fan_out",
        buildRaw: id => ({
          id,
          class: "control",
          kind: "fan-out",
          collection: "",
          batch_size: 1,
          max_parallel: 1,
          max_fan_out: 8,
        }),
      },
      {
        label: m.loops_collect({}, { locale }),
        kindLabel: "collect",
        nodeClass: "control",
        idBase: "collect",
        buildRaw: id => ({ id, class: "control", kind: "collect" }),
      },
      {
        label: m.loops_branch({}, { locale }),
        kindLabel: "branch",
        nodeClass: "control",
        idBase: "branch",
        buildRaw: id => ({ id, class: "control", kind: "branch", condition: "" }),
      },
      {
        label: m.loops_gate({}, { locale }),
        kindLabel: "gate",
        nodeClass: "control",
        idBase: "gate",
        buildRaw: id => ({
          id,
          class: "control",
          kind: "gate",
          criteria: [],
          verdict_policy: "fixed_passes",
          on_result: {},
        }),
      },
      {
        label: m.loops_sub_loop({}, { locale }),
        kindLabel: "sub-loop",
        nodeClass: "control",
        idBase: "sub_loop",
        buildRaw: id => ({ id, class: "control", kind: "sub-loop" }),
      },
      {
        label: m.loops_wait({}, { locale }),
        kindLabel: "wait",
        nodeClass: "control",
        idBase: "wait",
        hint: m.loops_a_durable_timer_timestamp_or_event_pause_the({}, { locale }),
        // Seeded with exactly one discriminator — a wait declaring zero or several is
        // `wait_shape_invalid`, so a dropped node is valid-shaped from the first render.
        buildRaw: id => ({ id, class: "control", kind: "wait", params: { for: "1h" } }),
      },
      {
        label: m.loops_ask({}, { locale }),
        kindLabel: "ask",
        nodeClass: "control",
        idBase: "ask",
        keywords: ["human", "question", "answer", "request", "input"],
        hint: m.loops_parks_the_run_until_a_person_answers_the({}, { locale }),

        buildRaw: id => ({
          id,
          class: "control",
          kind: "ask",
          params: { prompt: "", expect: { type: "object" } },
        }),
      },
      {
        label: m.loops_route({}, { locale }),
        kindLabel: "route",
        nodeClass: "control",
        idBase: "route",
        keywords: ["branch", "condition", "switch", "when", "default"],
        hint: m.loops_sends_the_run_down_exactly_one_forward_branch({}, { locale }),

        buildRaw: id => ({ id, class: "control", kind: "route", routes: [], default: "" }),
      },
    ],
  },
  {
    label: m.loops_source({}, { locale }),
    items: [
      {
        label: m.loops_watch_source({}, { locale }),
        kindLabel: "watch-source",
        nodeClass: "source",
        idBase: "watch_source",
        buildRaw: id => ({ id, class: "source", kind: "watch-source", watch: {} }),
      },
      {
        label: m.loops_watch_events({}, { locale }),
        kindLabel: "watch-events",
        nodeClass: "source",
        idBase: "watch_events",
        hint: m.loops_parks_the_loop_until_a_subscribed_internal_compozyos({}, { locale }),
        buildRaw: id => ({ id, class: "source", kind: "watch-events", events: [] }),
      },
      {
        label: m.loops_file_import({}, { locale }),
        kindLabel: "file-import",
        nodeClass: "source",
        idBase: "file_import",
        buildRaw: id => ({
          id,
          class: "source",
          kind: "file-import",
          pattern: "",
          parse: "json",
        }),
      },
      {
        label: m.loops_input({}, { locale }),
        kindLabel: "input",
        nodeClass: "source",
        idBase: "input",
        buildRaw: id => ({ id, class: "source", kind: "input", input_ref: "" }),
      },
    ],
  },
];

export function paletteKindKey(kindLabel: string): string {
  return kindLabel === "tool…" ? "" : kindLabel;
}

export function loopPaletteItems(locale = getLocale()): PaletteItem[] {
  return LOOP_PALETTE(locale).flatMap(group => group.items);
}

export function filterPaletteItems(items: readonly PaletteItem[], query: string): PaletteItem[] {
  const needle = foldSearchText(query.trim());
  if (needle === "") return [...items];
  return items.filter(item =>
    searchTextIncludes(
      [item.label, item.kindLabel, item.hint ?? "", ...(item.keywords ?? [])].join(" "),
      needle
    )
  );
}

/** Generates a snake_case node id from a base, suffixing `_N` until it is unique. */
export function uniqueNodeId(base: string, existing: ReadonlySet<string>): string {
  const normalized =
    base
      .toLowerCase()
      .replace(/[^a-z0-9_]/g, "_")
      .replace(/^([0-9])/, "n$1") || "node";
  if (!existing.has(normalized)) return normalized;
  let index = 2;
  while (existing.has(`${normalized}_${index}`)) index += 1;
  return `${normalized}_${index}`;
}

const loopPaletteByLocale = new Map<string, ReturnType<typeof createLoopPalette>>();
export function LOOP_PALETTE(locale = getLocale()) {
  let value = loopPaletteByLocale.get(locale);
  if (!value) {
    value = createLoopPalette(locale);
    loopPaletteByLocale.set(locale, value);
  }
  return value;
}
