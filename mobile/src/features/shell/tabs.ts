import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_shell";
import Hand from "lucide-react-native/icons/hand";
import MessagesSquare from "lucide-react-native/icons/messages-square";
import Monitor from "lucide-react-native/icons/monitor";
import Settings from "lucide-react-native/icons/settings";

import type { IconComponent } from "@/components/ui";
import { needsYouLabel } from "@/features/sessions/session-status";

import type { ShellFeatures } from "./start-route";

export type TabName = "sessions" | "needs-you" | "computers" | "settings";

export interface TabSpec {
  name: TabName;
  label: string;
  /**
   * Icon for the gallery preview of the tab bar. The app tab bar draws the same glyphs as
   * images (`assets/tabs`), because the system tab bar takes no React component.
   */
  icon: IconComponent;
}

/** The tabs of M3, in order. */
export function visibleTabs(features: Pick<ShellFeatures, "needsYou">, locale: Locale): TabSpec[] {
  const tabs: TabSpec[] = [
    { name: "sessions", label: m.mobile_shell_sessions({}, { locale }), icon: MessagesSquare },
    { name: "needs-you", label: needsYouLabel(locale), icon: Hand },
    { name: "computers", label: m.mobile_shell_computers({}, { locale }), icon: Monitor },
    { name: "settings", label: m.mobile_shell_settings({}, { locale }), icon: Settings },
  ];
  return tabs.filter(tab => tab.name !== "needs-you" || features.needsYou);
}

/** Badge text of the "Needs you" tab (US-017.AC-2). Hidden at 0. */
export function needsYouBadge(count: number): string | undefined {
  if (count <= 0) return undefined;
  return count > 99 ? "99+" : String(count);
}
