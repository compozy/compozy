/** Extra review parameters of the render URL: `lang`, `width` in px and `text` in percent. */
import { useSearch } from "@protohq/cli";
import type { Locale } from "@compozy/i18n";

export interface ReviewOptions {
  locale: Locale;
  width: number | null;
  textScale: number;
}

export function useReviewOptions(state: string): ReviewOptions {
  const params = new URLSearchParams(useSearch());
  const width = Number(params.get("width"));
  const text = Number(params.get("text"));
  const portuguese = (params.get("lang") ?? (state.endsWith("-pt") ? "pt-BR" : "en")) === "pt-BR";
  return {
    locale: portuguese ? "pt-BR" : "en",
    width: width >= 200 ? width : null,
    textScale: text >= 100 ? text / 100 : 1,
  };
}
