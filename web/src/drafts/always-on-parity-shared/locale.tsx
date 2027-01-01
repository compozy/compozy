/** The language of a draft: `&lang=pt-BR` shows any state in Portuguese. */
import { LocaleProvider, useLocale } from "@compozy/i18n/react";
import { useSearch } from "@protohq/cli";
import type { ReactNode } from "react";

export type DraftLocale = "en" | "pt-BR";

export function DraftLanguage({
  initial = "en",
  children,
}: {
  initial?: DraftLocale;
  children: ReactNode;
}) {
  const asked = new URLSearchParams(useSearch()).get("lang");
  const locale: DraftLocale = asked === "pt-BR" || asked === "en" ? asked : initial;
  return (
    <LocaleProvider locale={locale}>
      <div className="contents" lang={locale}>
        {children}
      </div>
    </LocaleProvider>
  );
}

export function useDraftCopy<T>(copy: Record<DraftLocale, T>): T {
  return copy[useLocale() === "pt-BR" ? "pt-BR" : "en"];
}
