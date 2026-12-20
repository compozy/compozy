import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { LOOP_WATCH_EVENT_KINDS } from "@/generated/loop-enums";

import type { RawLoopNode } from "./codec";
import { getAtPath, type NodeFieldEdit } from "./loop-editor-draft";
import { effectsField } from "./loop-node-lifecycle-fields";
import { idField } from "./loop-node-fields";
import { WAIT_MODES, type FieldSpec, type LoopWaitMode } from "./loop-node-schema-types";

/**
 * Wait and gate-expiry fields. A wait mode switch writes its chosen discriminator and clears the
 * other two in one transition because the DSL requires exactly one of for, until, or event.
 */

const DEFAULT_WAIT_FOR = "1h";
const DEFAULT_EVENT_KIND = LOOP_WATCH_EVENT_KINDS[0];

/** Presence selects the mode; the daemon judges whether its value is complete. */
function declared(raw: RawLoopNode, mode: LoopWaitMode): boolean {
  const value = getAtPath(raw, ["params", mode]);
  return value !== undefined && value !== null;
}

/** The discriminator this node declares, or `null` when it declares none (or several). */
export function waitMode(raw: RawLoopNode): LoopWaitMode | null {
  const present = WAIT_MODES.filter(mode => declared(raw, mode));
  return present.length === 1 ? present[0] : null;
}

/** Keeps the selected wait value (or seeds it) and clears both competing discriminators. */
export function waitModeEdits(raw: RawLoopNode, mode: LoopWaitMode): NodeFieldEdit[] {
  return WAIT_MODES.map(candidate => {
    if (candidate !== mode) return { path: ["params", candidate], value: undefined };
    const carried = getAtPath(raw, ["params", candidate]);
    if (carried !== undefined && carried !== null) {
      return { path: ["params", candidate], value: carried };
    }
    if (candidate === "for") return { path: ["params", "for"], value: DEFAULT_WAIT_FOR };
    if (candidate === "until") return { path: ["params", "until"], value: "" };
    return { path: ["params", "event"], value: { kind: DEFAULT_EVENT_KIND } };
  });
}

function expiryFields(basePath: string[], owner: string, locale = getLocale()): FieldSpec[] {
  return [
    {
      type: "text",
      key: `${owner}_expires_after`,
      label: "expires.after",
      path: [...basePath, "after"],
      mono: true,
      placeholder: "24h",
      hint: m.loops_required_once_an_expiry_is_declared_positive_duration({}, { locale }),
    },
    effectsField(`${owner}_expires_escalate`, "expires.escalate", [...basePath, "escalate"]),
    {
      type: "text",
      key: `${owner}_expires_route`,
      label: "expires.route",
      path: [...basePath, "route"],
      mono: true,
      optionalLabel: m.loops_optional({}, { locale }),
      placeholder: m.loops_node_id({}, { locale }),
      hint: m.loops_with_neither_escalate_nor_route_expiry_only_flags({}, { locale }),
    },
  ];
}

/** The `expires` fold on a human gate (`dsl.Node.Expires`, node root — not params). */

export function gateExpiryFold(
  _raw: RawLoopNode,
  basePath: string[] = ["expires"],
  owner = "gate",
  locale = getLocale()
): FieldSpec {
  return {
    type: "fold",
    key: `${owner}_expiry`,
    label: m.loops_expiry_escalation({}, { locale }),
    subLabel: "expires.after · escalate · route",
    fields: expiryFields(basePath, owner, locale),
  };
}

function waitModeInputs(mode: LoopWaitMode | null, locale = getLocale()): FieldSpec[] {
  if (mode === "for") {
    return [
      {
        type: "text",
        key: "wait_for",
        label: "for",
        path: ["params", "for"],
        mono: true,
        required: true,
        placeholder: "24h",
        hint: m.loops_a_relative_timer_the_run_parks_here_with({}, { locale }),
      },
    ];
  }
  if (mode === "until") {
    return [
      {
        type: "text",
        key: "wait_until",
        label: "until",
        path: ["params", "until"],
        mono: true,
        required: true,
        reference: true,
        placeholder: "2026-09-01T00:00:00Z",
        hint: m.loops_an_absolute_timestamp_interpolable_over_the_loop_namespace({}, { locale }),
      },
    ];
  }
  if (mode === "event") {
    return [
      {
        type: "select",
        key: "wait_event_kind",
        label: "event.kind",
        path: ["params", "event", "kind"],
        options: [...LOOP_WATCH_EVENT_KINDS],
        hint: m.loops_one_supported_internal_event_kind_the_same_catalog({}, { locale }),
      },
      {
        type: "text",
        key: "wait_event_filter",
        label: "event.filter",
        path: ["params", "event", "filter"],
        mono: true,
        cel: true,
        reference: true,
        optionalLabel: m.loops_optional_cel({}, { locale }),
        placeholder: "event.payload.deploy_id != ''",
      },
    ];
  }
  return [
    {
      type: "hint",
      key: "wait_mode_missing",
      hint: m.loops_pick_a_wait_mode_a_wait_node_must({}, { locale }),
    },
  ];
}

/** The full `wait` inspector: mode XOR, its input, expect, ahead_arrival, and expiry. */
export function waitFields(raw: RawLoopNode, locale = getLocale()): FieldSpec[] {
  const mode = waitMode(raw);
  return [
    idField(locale),
    {
      type: "wait-mode",
      key: "wait_mode",
      label: m.loops_wait_on({}, { locale }),
      basePath: ["params"],
      mode,
      hint: m.loops_exactly_one_of_for_until_event_switching_clears({}, { locale }),
    },
    ...waitModeInputs(mode, locale),
    {
      type: "textarea",
      key: "wait_expect",
      label: "expect",
      path: ["params", "expect"],
      mono: true,
      json: true,
      optionalLabel: m.loops_optional_json_schema({}, { locale }),
      hint: m.loops_resume_payloads_event_or_manual_resume_validate_against({}, { locale }),
    },
    {
      type: "select",
      key: "wait_ahead_arrival",
      label: "ahead_arrival",
      path: ["params", "ahead_arrival"],
      options: ["consume_on_entry", "reject"],
      clearOption: { value: "", label: m.loops_engine_default({}, { locale }) },
      hint: m.loops_what_happens_when_the_event_already_arrived_before({}, { locale }),
    },
    {
      type: "fold",
      key: "wait_expiry",
      label: m.loops_expiry({}, { locale }),
      subLabel: "expires.after · escalate · route",
      defaultOpen: true,
      fields: expiryFields(["params", "expires"], "wait", locale),
    },
    {
      type: "hint",
      key: "wait_hint",
      hint: m.loops_a_durable_pause_the_run_parks_here_with({}, { locale }),
    },
  ];
}
