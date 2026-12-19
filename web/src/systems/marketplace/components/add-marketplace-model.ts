import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/marketplace";
import { MarketplaceSourceApiError } from "../adapters/marketplace-sources-api";
import type { MarketplaceSourcePreview } from "../types";

/** Where the daemon looks when no `checked[]` came back with the refusal. */
const DEFAULT_CHECKED_PATHS = ["marketplace.json", ".claude-plugin/marketplace.json"] as const;

export interface AddMarketplaceDraft {
  ref: string;
  name: string;
}

export interface AddMarketplaceFailure {
  tone: "destructive" | "warning";
  code: string | null;
  title: string;
  description?: string;
  /** Which field carries `aria-invalid`. */
  field: "ref" | "name" | null;
  /** A name the daemon proposed instead (`marketplace_source_exists`). */
  suggestedName?: string;
  /** Extensions still carrying the retained name. */
  retainedBy: string[];
  /** Document paths the daemon checked before refusing the reference. */
  checked: string[];
}

export function normalizeMarketplaceDraft(draft: AddMarketplaceDraft): AddMarketplaceDraft {
  return { ref: draft.ref.trim(), name: draft.name.trim() };
}

export function sameMarketplaceDraft(left: AddMarketplaceDraft, right: AddMarketplaceDraft) {
  const a = normalizeMarketplaceDraft(left);
  const b = normalizeMarketplaceDraft(right);
  return a.ref === b.ref && a.name === b.name;
}

export function pluralPlugins(count: number, locale = getLocale()): string {
  return count === 1 ? "1 plugin" : m.marketplace_count_plugins({ count }, { locale });
}

/** "claude-plugins-official · owner Anthropic · 6 plugins listed, 6 can be installed." */
export function previewSummary(preview: MarketplaceSourcePreview, locale = getLocale()): string {
  const parts = [preview.name];
  if (preview.owner?.trim())
    parts.push(m.marketplace_owner_value({ value: preview.owner.trim() }, { locale }));
  parts.push(
    m.marketplace_value_listed_installable_can_be_installed_2(
      { value: pluralPlugins(preview.plugins, locale), installable: preview.installable },
      { locale }
    )
  );
  return `${parts.join(" · ")}.`;
}

function joinPaths(paths: readonly string[], locale = getLocale()): string {
  if (paths.length === 0) return "";
  if (paths.length === 1) return paths[0]!;
  return m.marketplace_value_and_value2(
    { value: paths.slice(0, -1).join(", "), value2: paths.at(-1)! },
    { locale }
  );
}

function joinNames(names: readonly string[], locale = getLocale()): string {
  return joinPaths(names, locale);
}

/**
 * Maps a dry-run or registration refusal onto one actionable notice. Every sentence restates a
 * field the daemon sent; nothing is inferred from the reference the person typed.
 */
export function describeMarketplaceFailure(
  error: unknown,
  draft: AddMarketplaceDraft,
  fallback: string,
  locale = getLocale()
): AddMarketplaceFailure {
  const base: AddMarketplaceFailure = {
    tone: "destructive",
    code: null,
    title: fallback,
    field: null,
    retainedBy: [],
    checked: [],
  };
  if (!(error instanceof MarketplaceSourceApiError)) {
    return error instanceof Error && error.message.trim() !== ""
      ? { ...base, title: error.message }
      : base;
  }
  const code = error.diagnosticCode ?? null;
  const name = normalizeMarketplaceDraft(draft).name;
  switch (code) {
    case "marketplace_not_a_marketplace": {
      const checked = error.checked.length > 0 ? error.checked : [...DEFAULT_CHECKED_PATHS];
      return {
        ...base,
        code,
        field: "ref",
        checked,
        title: m.marketplace_this_repository_has_no_plugin_list({}, { locale }),
        description: m.marketplace_compozyos_looked_for_value_if_it_is_a(
          { value: joinPaths(checked, locale) },
          { locale }
        ),
      };
    }
    case "marketplace_document_too_large":
      return {
        ...base,
        code,
        field: "ref",
        title: m.marketplace_this_plugin_list_is_too_large_to_read({}, { locale }),
        description: error.message,
      };
    case "marketplace_source_invalid_ref":
      return {
        ...base,
        code,
        field: "ref",
        title: m.marketplace_compozyos_cannot_read_this_reference({}, { locale }),
        description: error.message,
      };
    case "marketplace_source_exists":
      return {
        ...base,
        tone: "warning",
        code,
        field: "name",
        suggestedName: error.suggestedName,
        title: name
          ? m.marketplace_a_marketplace_named_name_is_already_registered({ name }, { locale })
          : m.marketplace_a_marketplace_with_this_name_is_already_registered({}, { locale }),
        description: error.suggestedName
          ? m.marketplace_register_it_as_suggestedname_instead_or_pick_another(
              { suggestedName: error.suggestedName },
              { locale }
            )
          : m.marketplace_pick_another_name_to_register_it_again({}, { locale }),
      };
    case "marketplace_source_name_retained":
      return {
        ...base,
        code,
        field: "name",
        retainedBy: error.retainedBy,
        title: m.marketplace_the_name_value_is_still_used_by_installed(
          { value: name || m.marketplace_you_chose({}, { locale }) },
          { locale }
        ),
        description:
          error.retainedBy.length > 0
            ? m.marketplace_value_came_from_a_different_marketplace_under_this(
                { value: joinNames(error.retainedBy, locale) },
                { locale }
              )
            : m.marketplace_remove_those_extensions_or_pick_another_name({}, { locale }),
      };
    case "marketplace_source_name_reserved":
      return {
        ...base,
        code,
        field: "name",
        title: m.marketplace_value_is_reserved_for_the_compozyos_catalog(
          { value: name || m.marketplace_this_name({}, { locale }) },
          { locale }
        ),
        description: m.marketplace_pick_another_name({}, { locale }),
      };
    case "marketplace_source_preset_readonly":
      return { ...base, code, field: null, title: error.message };
    default:
      return { ...base, code, title: error.message || fallback };
  }
}
