import { protoHref } from "@protohq/cli";

export const screens = {
  desk: "01-desktop",
  start: "02-start",
  tab: "03-tab",
  devices: "04-devices",
  annotate: "05-annotate",
  journal: "06-journal",
  session: "07-session",
  login: "08-needs-you",
  settings: "09-settings",
  vault: "10-vault",
} as const;

export type Screen = keyof typeof screens;
export type Scene = { state: string; viewer: boolean };

export function visit(screen: Screen, state?: string, context: Record<string, string> = {}) {
  const url = new URL(
    protoHref("integrated-browser-" + screens[screen], state),
    window.location.href
  );
  for (const [key, value] of Object.entries(context)) url.searchParams.set(key, value);
  window.location.assign(url);
}
