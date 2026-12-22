import type { components } from "@compozy/client";

type RuntimePayload = components["schemas"]["SessionRuntimePayload"];
type RuntimeSelection = components["schemas"]["RuntimeSelectionPayload"];

export type RuntimeIdentity = Pick<
  RuntimeSelection,
  "provider" | "model" | "reasoning_effort" | "speed"
>;

/** The runtime fields that name what a session runs. */
export type RuntimeState = Pick<
  RuntimePayload,
  | "status"
  | "effective"
  | "last_known"
  | "selected"
  | "failure"
  | "recovery"
  | "generation"
  | "acp_session_id"
>;

export interface SessionRuntimeProjection {
  /** What the session runs now, or last ran. Absent before the first run without a selection. */
  current: RuntimeIdentity | undefined;
  /** What the next message runs, only while it differs from `current`. */
  next: RuntimeIdentity | undefined;
}

/** A field that the selection leaves empty resolves to a default, so it never reads as pending. */
function selectionMatches(selected: RuntimeIdentity, runtime: RuntimeIdentity): boolean {
  return (
    runtime.provider === selected.provider &&
    (!selected.model || runtime.model === selected.model) &&
    (!selected.reasoning_effort || runtime.reasoning_effort === selected.reasoning_effort) &&
    (selected.speed ?? "normal") === (runtime.speed ?? "normal")
  );
}

/** A ready runtime refused a selection that clears its model or its effort. */
function resetRefused(runtime: RuntimeState, selected: RuntimeIdentity): boolean {
  return (
    runtime.status === "ready" &&
    !runtime.recovery &&
    runtime.effective?.provider === selected.provider &&
    (!selected.model || !selected.reasoning_effort) &&
    Boolean(runtime.failure?.trim())
  );
}

/** The runtime now, and the saved selection that the next message switches to (web parity). */
export function sessionRuntimeProjection(
  runtime: RuntimeState | null | undefined
): SessionRuntimeProjection {
  const wasBound = Boolean(runtime?.generation || runtime?.acp_session_id);
  const recorded = runtime?.effective ?? (wasBound ? runtime?.last_known : undefined);
  const selected = runtime?.selected ?? undefined;
  if (!runtime || !recorded) {
    return { current: selected ?? runtime?.last_known ?? undefined, next: undefined };
  }
  const pending =
    Boolean(selected?.provider) &&
    selected !== undefined &&
    (!selectionMatches(selected, recorded) || resetRefused(runtime, selected));
  return { current: recorded, next: pending ? selected : undefined };
}

const CLAUDE_FAMILY =
  /^(?:claude-)?(opus|sonnet|haiku|fable)(?:-(\d+)(?:[-.](\d{1,2}))?)?(?:-\d{8})?(?:\[1m\])?$/i;
const COMPOSER = /^composer-(\d[\w.]*)$/i;

/**
 * The name of a model for a person: `claude-opus-5-6` reads "Opus 5.6". The phone does not receive
 * the model catalog of the computer, so every other ID stays exact.
 */
export function modelName(model: string): string {
  const id = model.trim();
  const composer = COMPOSER.exec(id);
  if (composer) return `Composer ${composer[1]}`;
  const claude = CLAUDE_FAMILY.exec(id);
  if (!claude) return id;
  const [, family = "", major, minor] = claude;
  const name = family.charAt(0).toUpperCase() + family.slice(1).toLowerCase();
  const version = [major, minor].filter(Boolean).join(".");
  return version ? `${name} ${version}` : name;
}

/** The model with its effort, "Opus 5.6 high". Empty when the runtime names no model. */
export function runtimeModelLabel(runtime: RuntimeIdentity | null | undefined): string {
  const model = runtime?.model?.trim();
  if (!model) return "";
  return [modelName(model), runtime?.reasoning_effort?.trim()].filter(Boolean).join(" ");
}
