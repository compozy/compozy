import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_composer";

import { modelName, type RuntimeIdentity } from "@/data/session-runtime";
import type {
  RuntimeModelOption,
  RuntimeOptions,
  RuntimeProviderOption,
} from "@/data/session-actions";

/** What the user selects for the next messages. Null leaves the choice to the provider. */
export interface RuntimeDraft {
  provider: string;
  model: string | null;
  effort: string | null;
  fast: boolean;
}

/** From the least to the most effort. */
const EFFORTS = [
  ["none", m.mobile_composer_effort_none],
  ["minimal", m.mobile_composer_effort_minimal],
  ["low", m.mobile_composer_effort_low],
  ["medium", m.mobile_composer_effort_medium],
  ["high", m.mobile_composer_effort_high],
  ["xhigh", m.mobile_composer_effort_xhigh],
  ["max", m.mobile_composer_effort_max],
  ["ultra", m.mobile_composer_effort_ultra],
] as const;

const effortRankOf = (effort: string) => EFFORTS.findIndex(([id]) => id === effort);

/** The desktop word for an effort. An effort that the app does not know keeps its ID. */
export function effortLabel(effort: string, locale: Locale): string {
  return EFFORTS[effortRankOf(effort)]?.[1]({}, { locale }) ?? effort;
}

export function runtimeDraft(runtime: RuntimeIdentity | null | undefined): RuntimeDraft | null {
  const provider = runtime?.provider?.trim();
  if (!runtime || !provider) return null;
  return {
    provider,
    model: runtime.model?.trim() || null,
    effort: runtime.reasoning_effort?.trim() || null,
    fast: runtime.speed === "fast",
  };
}

/** The speed is always in the request, because the computer reads an absent one as normal. */
export function runtimeSelection({ provider, model, effort, fast }: RuntimeDraft): RuntimeIdentity {
  return {
    provider,
    ...(model ? { model } : {}),
    ...(effort ? { reasoning_effort: effort } : {}),
    speed: fast ? "fast" : "normal",
  };
}

export function sameRuntime(a: RuntimeDraft | null, b: RuntimeDraft | null): boolean {
  return (
    a?.provider === b?.provider &&
    a?.model === b?.model &&
    a?.effort === b?.effort &&
    a?.fast === b?.fast
  );
}

/**
 * The providers to choose from. What the session runs now stays in the list, also when the
 * computer does not offer it at this time.
 */
export function runtimeProviders(
  options: RuntimeOptions,
  current: RuntimeDraft | null
): RuntimeProviderOption[] {
  if (!current) return options.providers;
  const { model } = current;
  const keepModel = (provider: RuntimeProviderOption): RuntimeProviderOption =>
    provider.id !== current.provider || !model || provider.models.some(({ id }) => id === model)
      ? provider
      : { ...provider, models: [unlistedModel(model), ...provider.models] };
  const known = options.providers.some(({ id }) => id === current.provider);
  const providers = known
    ? options.providers
    : [{ id: current.provider, name: current.provider, models: [] }, ...options.providers];
  return providers.map(keepModel);
}

function unlistedModel(id: string): RuntimeModelOption {
  return { id, name: modelName(id), efforts: [], defaultEffort: null, speeds: ["normal"] };
}

/** Another provider starts with its own defaults. The first one gets its selection back. */
export function chooseProvider(current: RuntimeDraft | null, provider: string): RuntimeDraft {
  if (current?.provider === provider) return current;
  return { provider, model: null, effort: null, fast: false };
}

/** Keeps the effort and the speed only when the new model takes them. */
export function chooseModel(draft: RuntimeDraft, model: RuntimeModelOption | null): RuntimeDraft {
  const { effort, fast } = draft;
  return {
    provider: draft.provider,
    model: model?.id ?? null,
    effort: effort && model?.efforts.includes(effort) ? effort : null,
    fast: fast && Boolean(model?.speeds.includes("fast")),
  };
}

/** An effort that the app does not know comes after the ones that it knows. */
function effortRank(effort: string): number {
  const rank = effortRankOf(effort);
  return rank === -1 ? EFFORTS.length : rank;
}

/**
 * The efforts to choose from, from the least to the most. "none" turns reasoning off, and the
 * desktop does not offer it.
 */
export function effortChoices(model: RuntimeModelOption | undefined, effort: string | null) {
  const listed = (model?.efforts ?? []).filter(id => id !== "none");
  const choices = effort && !listed.includes(effort) ? [...listed, effort] : listed;
  return [...choices].sort((a, b) => effortRank(a) - effortRank(b));
}

/** The models that match a search, by name or by ID. Each word must match. */
export function searchModels(
  models: readonly RuntimeModelOption[],
  search: string
): RuntimeModelOption[] {
  const words = search.toLowerCase().split(/\s+/).filter(Boolean);
  return models.filter(({ id, name }) => {
    const text = `${name} ${id}`.toLowerCase();
    return words.every(word => text.includes(word));
  });
}
