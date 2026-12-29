"use client";

import { useLocale } from "@compozy/i18n/react";
import * as React from "react";

import { applyPierreLocale } from "../pierre-messages";

/** Keeps Pierre's text in the viewer's locale. A locale change updates open viewers in place. */
export function usePierreLocale(): void {
  const locale = useLocale();
  React.useLayoutEffect(() => {
    applyPierreLocale(locale);
  }, [locale]);
}
