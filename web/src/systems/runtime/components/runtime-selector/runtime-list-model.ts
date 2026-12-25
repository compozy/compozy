import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
import { foldSearchText } from "@compozy/ui";
import { runtimeModelKey } from "./model-key";
import type { RuntimeModelOption, RuntimeProviderOption, RuntimeSelectorValue } from "./types";

export type RailFilter = "all" | "fav" | (string & {});

export interface GroupAvailability {
  tone: "success" | "warning" | "destructive";
  label: string;
}

export interface RuntimeGroupModel {
  model: RuntimeModelOption;
  /** Compound `(provider, model)` identity — the DOM/list/favorite/recent key. */
  key: string;
  /** Stable identity for this rendered pinned/group occurrence. */
  cursor: string;
  /** Position among all selectable (model) rows in render order — keyboard index. */
  rowIndex: number;
  selected: boolean;
  favorite: boolean;
}

export interface RuntimeListGroup {
  key: string;
  name: string;
  /** Icon key for the group glyph (provider `runtime_provider` or id). */
  iconKind: string;
  harnessBadge?: string;
  availability: GroupAvailability;
  models: RuntimeGroupModel[];
}

export interface RuntimeListModel {
  exactEntry: boolean;
  searching: boolean;
  pinned: RuntimeGroupModel[];
  pinnedHeading: string;
  groups: RuntimeListGroup[];
  customLabel: string;
  customCommit: string;
  /** Rendered model rows in keyboard order, including pinned/group occurrences. */
  flatRows: RuntimeGroupModel[];
}

interface BuildRuntimeListModelArgs {
  locale?: Locale;
  exactEntry: boolean;
  query: string;
  railFilter: RailFilter;
  models: RuntimeModelOption[];
  modelByKey: Map<string, RuntimeModelOption>;
  providerById: Map<string, RuntimeProviderOption>;
  value: RuntimeSelectorValue;
  activeCustomProvider: string;
  allowCustomProvider: boolean;
  recentKeys: readonly string[];
  isFavoriteModel: (model: RuntimeModelOption) => boolean;
}

const HARNESS_BADGES = (locale: Locale): Record<string, string> => ({
  acp: "cli",
  get pi_acp() {
    return m.web_core_api_key({}, { locale });
  },
});

function providerBadge(
  harness: string | undefined,
  locale: Locale = getLocale()
): string | undefined {
  const key = (harness ?? "").trim().toLowerCase();
  return HARNESS_BADGES(locale)[key];
}

function providerIconKind(provider: RuntimeProviderOption | undefined, providerId: string): string {
  return provider?.runtime_provider ?? provider?.id ?? providerId;
}

function groupAvailability(
  provider: RuntimeProviderOption | undefined,
  models: RuntimeModelOption[],
  locale: Locale = getLocale()
): GroupAvailability {
  if (provider?.needs_auth)
    return { tone: "destructive", label: m.web_core_sign_in({}, { locale }) };
  if (models.some(model => model.availability === "stale")) {
    return { tone: "warning", label: m.web_core_stale({}, { locale }) };
  }
  if (models.length > 0 && models.every(model => model.availability === "unavailable")) {
    return { tone: "destructive", label: m.web_core_unavailable({}, { locale }) };
  }
  return { tone: "success", label: m.web_core_live({}, { locale }) };
}

function matchesQuery(model: RuntimeModelOption, providerName: string, tokens: string[]): boolean {
  if (tokens.length === 0) return true;
  const haystack = foldSearchText(`${model.name} ${model.id} ${model.provider} ${providerName}`);
  return tokens.every(token => haystack.includes(token));
}

/** OpenCode IDs are provider/model; unqualified or missing identities have no provider label. */
export function openCodeModelProvider(model: {
  provider: string | null | undefined;
  id: string | null | undefined;
}): string {
  if (model.provider !== "opencode") return "";
  const [provider, id] = model.id?.split("/", 2) ?? [];
  return id?.trim() ? (provider?.trim() ?? "") : "";
}

/** OpenCode sorts by upstream provider/name; other CLIs retain favorite/featured/daemon ranking. */
function rankModels(
  models: RuntimeModelOption[],
  isFavorite: (model: RuntimeModelOption) => boolean
): RuntimeModelOption[] {
  return models
    .map((model, index) => ({ model, index }))
    .sort((a, b) => {
      if (a.model.provider === "opencode") {
        return (
          openCodeModelProvider(a.model).localeCompare(openCodeModelProvider(b.model)) ||
          a.model.name.localeCompare(b.model.name)
        );
      }
      const favDelta = Number(isFavorite(b.model)) - Number(isFavorite(a.model));
      if (favDelta !== 0) return favDelta;
      const featuredDelta = Number(Boolean(b.model.featured)) - Number(Boolean(a.model.featured));
      if (featuredDelta !== 0) return featuredDelta;
      return a.index - b.index;
    })
    .map(entry => entry.model);
}

export function buildRuntimeListModel({
  locale,
  exactEntry,
  query,
  railFilter,
  models,
  modelByKey,
  providerById,
  value,
  activeCustomProvider,
  allowCustomProvider,
  recentKeys,
  isFavoriteModel,
}: BuildRuntimeListModelArgs): RuntimeListModel {
  const trimmedQuery = foldSearchText(query.trim());
  const tokens = trimmedQuery.length > 0 ? trimmedQuery.split(/\s+/) : [];
  const hasQuery = tokens.length > 0;
  const searching = !exactEntry && hasQuery;
  // The rail is a local list filter only; a non-empty search always spans
  // every provider (design HTML: search ignores the rail selection).
  const effectiveRail: RailFilter = searching ? "all" : railFilter;
  const providerDisplayName = (id: string): string => providerById.get(id)?.name ?? id;
  const flatRows: RuntimeGroupModel[] = [];

  const toRow = (model: RuntimeModelOption, occurrence: "pinned" | "group") => {
    const key = runtimeModelKey(model.provider, model.id);
    const row: RuntimeGroupModel = {
      model,
      key,
      cursor: `${occurrence}:${key}`,
      rowIndex: flatRows.length,
      selected: model.provider === value.provider && model.id === value.model,
      favorite: isFavoriteModel(model),
    };
    flatRows.push(row);
    return row;
  };

  // Pinned recents + favorites (browse only, "all"/"fav" rail). Both span
  // providers: favorites and recents are keyed by the compound identity.
  let pinned: RuntimeGroupModel[] = [];
  let pinnedHeading = "";
  if (!exactEntry && !searching && (railFilter === "all" || railFilter === "fav")) {
    const favoriteModels = models.filter(isFavoriteModel);
    if (railFilter === "fav") {
      pinned = favoriteModels.map(model => toRow(model, "pinned"));
      pinnedHeading = m.web_core_favorites({}, { locale });
    } else {
      const recentModels = recentKeys
        .map(key => modelByKey.get(key))
        .filter((model): model is RuntimeModelOption => model !== undefined);
      const seen = new Set<string>();
      const merged: RuntimeModelOption[] = [];
      for (const model of [...recentModels, ...favoriteModels]) {
        const key = runtimeModelKey(model.provider, model.id);
        if (seen.has(key)) continue;
        seen.add(key);
        merged.push(model);
      }
      pinned = merged.map(model => toRow(model, "pinned"));
      pinnedHeading = m.web_core_recent_favorites({}, { locale });
    }
  }

  // All browses the curated subset; search and a provider rail expose the full
  // catalog. Curation is metadata, not an allowlist; "fav" hides the groups.
  const groups: RuntimeListGroup[] = [];
  if (!exactEntry && effectiveRail !== "fav") {
    const providerFilter = effectiveRail === "all" ? null : effectiveRail;
    const grouped = new Map<string, RuntimeModelOption[]>();
    for (const model of models) {
      if (providerFilter && model.provider !== providerFilter) continue;
      if (!searching && !providerFilter && !model.curated) continue;
      if (searching && !matchesQuery(model, providerDisplayName(model.provider), tokens)) continue;
      const bucket = grouped.get(model.provider) ?? [];
      bucket.push(model);
      grouped.set(model.provider, bucket);
    }
    for (const [providerId, bucket] of grouped) {
      const provider = providerById.get(providerId);
      groups.push({
        key: providerId,
        name: provider?.name ?? providerId,
        iconKind: providerIconKind(provider, providerId),
        harnessBadge: providerBadge(provider?.harness, locale),
        availability: groupAvailability(provider, bucket, locale),
        models: rankModels(bucket, isFavoriteModel).map(model => toRow(model, "group")),
      });
    }
  }

  // A custom ID requires an explicit provider target. Known-match is scoped to
  // the exact (activeProvider, id) tuple, and model ids remain case-sensitive.
  const customId = query.trim();
  const knownForActiveProvider =
    activeCustomProvider.length > 0 &&
    modelByKey.has(runtimeModelKey(activeCustomProvider, customId));
  const canCommitCustom =
    hasQuery &&
    (activeCustomProvider.length > 0 || allowCustomProvider) &&
    (exactEntry || !knownForActiveProvider);
  const customCommit = canCommitCustom ? customId : "";
  const customLabel = customCommit
    ? m.web_core_use_custom_commit({ custom_commit: customCommit }, { locale })
    : exactEntry
      ? m.web_core_use_model_id({}, { locale })
      : m.web_core_use_an_exact_custom_model_id({}, { locale });
  const showCustom =
    effectiveRail !== "fav" && (activeCustomProvider.length > 0 || allowCustomProvider);

  return {
    exactEntry,
    searching,
    pinned,
    pinnedHeading,
    groups,
    customLabel: showCustom ? customLabel : "",
    customCommit,
    flatRows,
  };
}

/**
 * The keyboard row's position, from its occurrence: a pinned row and its group row stay apart. A
 * row that left the list (an unpinned occurrence) falls back to the same model elsewhere.
 */
export function activeRowIndex(
  flatRows: readonly RuntimeGroupModel[],
  active: Pick<RuntimeGroupModel, "cursor" | "key"> | null | undefined
): number {
  if (!active) return -1;
  const exact = flatRows.findIndex(row => row.cursor === active.cursor);
  return exact >= 0 ? exact : flatRows.findIndex(row => row.key === active.key);
}
