import type { Locale } from "@compozy/i18n";
import * as React from "react";

import { formatAbsoluteTime } from "../../../lib/format-time";

const subscribe = () => () => {};

/**
 * An absolute date in the time zone of the computer. React reads the store again on each render, so
 * the text follows a new zone. The React Compiler keeps the output of a bare `formatAbsoluteTime`.
 */
export function useAbsoluteTime(iso: string, locale: Locale): string {
  const read = () => formatAbsoluteTime(iso, locale);
  return React.useSyncExternalStore(subscribe, read, read);
}
