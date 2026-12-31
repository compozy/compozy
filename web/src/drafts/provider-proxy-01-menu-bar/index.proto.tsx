import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  useUsageAccounts,
  type UsageScene,
} from "../provider-proxy-shared/hooks/use-usage-accounts";
import { UsageDesk } from "../provider-proxy-shared/usage-desk";

export const meta = definePrototype({
  title: "Menu bar",
  spec: "provider-proxy",
  surface: "S5",
  route: "/",
  states: [
    { id: "count", label: "6 of 11 accounts available" },
    { id: "pinned", label: "One account pinned" },
    { id: "provider-empty", label: "Codex has no account available" },
    { id: "all-empty", label: "No account available" },
    { id: "offline", label: "Proxy offline" },
    { id: "no-key", label: "No management key" },
    { id: "loading", label: "First reading" },
    { id: "direct", label: "Without a proxy" },
    { id: "direct-low", label: "Without a proxy: 4% left" },
    { id: "direct-unavailable", label: "Without a proxy: CompozyOS unavailable" },
  ],
});

const SCENES: Record<string, UsageScene> = {
  count: { set: "all" },
  pinned: { set: "all", pinnedId: "claude-alex" },
  "provider-empty": { set: "codexEmpty" },
  "all-empty": { set: "allEmpty" },
  offline: { set: "all", proxy: "offline" },
  "no-key": { set: "directOnly", proxy: "no-key" },
  loading: { set: "all", proxy: "loading" },
  direct: { set: "direct", direct: true },
  "direct-low": { set: "directLow", direct: true },
  "direct-unavailable": { set: "direct", direct: true, proxy: "offline" },
};

function MenuBarScene({ scene }: { scene: UsageScene }) {
  return <UsageDesk model={useUsageAccounts(scene)} surface="menu-bar" />;
}

export default function MenuBarDraft({ state }: PrototypeProps) {
  return <MenuBarScene key={state} scene={SCENES[state] ?? SCENES.count!} />;
}
