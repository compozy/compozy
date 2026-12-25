import { createContext, useContext } from "react";
import type { TerminalViewProps } from "@compozy/ui";

import type { TerminalWindowAppProps } from "../components/terminal-window-app";

export type TerminalWindowHost = Pick<
  TerminalWindowAppProps,
  "workspaceId" | "profile" | "computerId" | "readOnly" | "appearance"
> & {
  actions: Pick<
    TerminalWindowAppProps["actions"],
    "hasActiveSession" | "onSendSelection" | "onChooseSession" | "onStartSession"
  >;
};

/** Only the full window can route a preview to a session. Embedded views have no host. */
export const TerminalWindowHostContext = createContext<TerminalWindowHost | null>(null);

export function useTerminalAppearance(): Pick<
  TerminalViewProps,
  "cursorStyle" | "cursorBlink" | "minimumContrastRatio" | "scrollbackLines"
> {
  const appearance = useContext(TerminalWindowHostContext)?.appearance;
  if (!appearance) return {};
  const {
    cursor_style: style,
    minimum_contrast_ratio: ratio,
    scrollback_lines: lines,
  } = appearance;
  return {
    cursorStyle: style === "bar" || style === "underline" ? style : "block",
    cursorBlink: appearance.cursor_blink,
    minimumContrastRatio: ratio >= 1 && ratio <= 21 ? ratio : 0,
    scrollbackLines: Number.isInteger(lines) && lines >= 1000 && lines <= 50000 ? lines : undefined,
  };
}
