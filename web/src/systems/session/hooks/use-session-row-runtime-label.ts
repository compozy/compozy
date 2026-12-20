import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { use } from "react";

import { sessionComputerOf } from "../lib/session-row-ref";
import { SessionAgentDefaultsContext } from "./use-session-catalog-metadata";
import { sessionRuntimeProjection } from "../lib/session-runtime-projection";
import type { SessionPayload } from "../types";
import type { SessionRuntimeLabel } from "../types";
import { useSessionRuntimeLabel } from "./use-session-runtime-label";

/**
 * The row's runtime: what the session runs now (or last ran), falling back to the
 * agent's defaults before any selection, plus the runtime the next message switches
 * to while a saved selection has not reached it yet, so the row and the composer
 * agree on what runs next.
 */
export function useSessionRowRuntimeLabel(session: SessionPayload): SessionRuntimeLabel {
  const locale = useLocale();

  const computerId = sessionComputerOf(session);
  const { current, next } = sessionRuntimeProjection(session.runtime);
  const needsDefaults = !current && !!session.profile_name;
  const useAgentDefaults = use(SessionAgentDefaultsContext);
  const defaults = useAgentDefaults({
    workspaceId: session.workspace_id,
    profileName: session.profile_name,
    computerId,
    agentName: session.agent_name,
    enabled: needsDefaults,
  });
  const runtime = useSessionRuntimeLabel(current ?? defaults, computerId, next);
  if (!runtime)
    return { provider: "unknown", label: m.session_actions_runtime_not_selected({}, { locale }) };
  if (!runtime.next || !current || !next) return runtime;
  // Labels leave speed out; a pending speed change names it on both sides so they differ.
  if ((current.speed ?? "normal") === (next.speed ?? "normal")) return runtime;
  return {
    ...withSpeed(runtime, current.speed, locale),
    next: withSpeed(runtime.next, next.speed, locale),
  };
}

/** Appends `Fast` to a label's names; a provider-only label keeps an empty model so the row shows its provider. */
function withSpeed<T extends Omit<SessionRuntimeLabel, "next">>(
  label: T,
  speed: string | undefined,
  locale: Locale = getLocale()
): T {
  if (speed !== "fast") return label;
  return {
    ...label,
    label: m.session_actions_label_fast({ label: label.label }, { locale }),
    model: label.model ? m.session_actions_label_fast({ label: label.model }, { locale }) : "",
  };
}
