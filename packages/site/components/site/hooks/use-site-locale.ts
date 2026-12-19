"use client";

import type { Locale } from "@compozy/i18n";
import { createContext, useContext } from "react";

// The route identifies the language on both the server and the client.
export const LanguageContext = createContext<Locale>("en");

export function useSiteLocale() {
  return useContext(LanguageContext);
}
