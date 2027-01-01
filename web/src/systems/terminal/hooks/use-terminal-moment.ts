import { useLocale } from "@compozy/i18n/react";
import { useSyncExternalStore } from "react";

import type { TerminalMomentFormat } from "../lib/terminal-moment";

const subscribe = () => () => {};

/**
 * One instant on the clock of this computer. React reads the clock again on each
 * render. The React Compiler would keep the text of the first one.
 */
export function useTerminalMoment(iso: string, format: TerminalMomentFormat): string {
  const locale = useLocale();
  const read = () => format(iso, new Date(), locale);
  return useSyncExternalStore(subscribe, read, read);
}
