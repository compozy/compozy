/**
 * The SDK reference data, written by `scripts/generate-sdk-reference.ts` (`bun run generate:sdk`).
 * Server-side: pages, `llms` output and the search index read it; client components receive
 * one resource at a time.
 */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/docs_reference";
import pt from "@/lib/sdk-reference-data.pt-BR.json";
import data from "@/lib/sdk-reference-data.json";
import { countOf, type SdkReference, type SdkResource } from "@/lib/sdk-reference-model";

export * from "@/lib/sdk-reference-model";

function index(reference: SdkReference) {
  return {
    reference,
    bySlug: new Map(reference.resources.map(resource => [resource.slug, resource])),
    byId: new Map(reference.resources.map(resource => [resource.id, resource])),
  };
}

const references = {
  en: index(data as unknown as SdkReference),
  "pt-BR": index(pt as unknown as SdkReference),
};

export function sdkReference(locale: Locale = "en"): SdkReference {
  return references[locale].reference;
}

export function sdkResourceById(id: string, locale: Locale = "en"): SdkResource | undefined {
  return references[locale].byId.get(id);
}

/** The resource a docs URL (`/docs/sdk/sessions`) shows, if any. */
export function sdkResourceForUrl(url: string, locale: Locale = "en"): SdkResource | undefined {
  const match = /^\/docs\/sdk\/([^/]+)\/?$/.exec(url);
  return match ? references[locale].bySlug.get(match[1] ?? "") : undefined;
}

export function isSdkUrl(url: string): boolean {
  return /^\/docs\/sdk(\/|$)/.test(url);
}

/** The masthead line of a resource page and of the overview. */
export function sdkFacts(url: string, locale: Locale = "en"): string | undefined {
  const resource = sdkResourceForUrl(url, locale);
  const available = (count: number) =>
    count === 1
      ? m.docs_reference_available_one({}, { locale })
      : m.docs_reference_available({ count }, { locale });
  if (resource) {
    const allowed = resource.ops.filter(method => method.app).length;
    return `${countOf(resource.ops.length, m.docs_reference_method({}, { locale }))} · ${available(allowed)}`;
  }
  if (/^\/docs\/sdk\/?$/.test(url)) {
    const { stats } = sdkReference(locale);
    return `${countOf(stats.operations, m.docs_reference_operation({}, { locale }), locale === "pt-BR" ? "operações" : "operations")} · ${countOf(stats.resources, m.docs_reference_resource({}, { locale }))} · ${available(stats.app)}`;
  }
  return undefined;
}
