import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  useUsageAccounts,
  type UsageScene,
} from "../provider-proxy-shared/hooks/use-usage-accounts";
import { UsageDesk } from "../provider-proxy-shared/usage-desk";

export const meta = definePrototype({
  title: "Reset windows",
  spec: "provider-proxy",
  surface: "S4",
  route: "/",
  states: [
    { id: "weekly", label: "Weekly" },
    { id: "weekly-next", label: "The week after" },
    { id: "five-hours", label: "5 hours" },
    { id: "no-reset-time", label: "No reset time" },
    { id: "no-window", label: "No 5-hour window" },
    { id: "offline", label: "Proxy offline" },
    { id: "direct", label: "Without a proxy" },
  ],
});

const SCENES: Record<string, UsageScene> = {
  weekly: { set: "all", view: "windows" },
  "weekly-next": { set: "all", view: "windows", page: 1 },
  "five-hours": { set: "all", view: "windows", period: "session" },
  "no-reset-time": { set: "noReset", view: "windows", tab: "codex" },
  "no-window": { set: "noReset", view: "windows", tab: "codex", period: "session" },
  offline: { set: "all", view: "windows", proxy: "offline" },
  direct: { set: "direct", direct: true, view: "windows" },
};

function ResetWindowsScene({ scene }: { scene: UsageScene }) {
  return <UsageDesk model={useUsageAccounts(scene)} surface="popover" />;
}

export default function ResetWindowsDraft({ state }: PrototypeProps) {
  return <ResetWindowsScene key={state} scene={SCENES[state] ?? SCENES.weekly!} />;
}
