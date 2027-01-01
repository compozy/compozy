import { useLocale } from "@compozy/i18n/react";

import type { DraftLocale } from "../locale";

export function useDraftCopy<T>(copy: Record<DraftLocale, T>): T {
  return copy[useLocale() === "pt-BR" ? "pt-BR" : "en"];
}
