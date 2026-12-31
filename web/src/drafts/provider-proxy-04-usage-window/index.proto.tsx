import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  useUsageAccounts,
  type UsageScene,
} from "../provider-proxy-shared/hooks/use-usage-accounts";
import { UsageDesk } from "../provider-proxy-shared/usage-desk";

export const meta = definePrototype({
  title: "Usage window",
  spec: "provider-proxy",
  surface: "S3 S4",
  route: "/usage",
  states: [
    { id: "accounts", label: "Accounts and reset windows" },
    { id: "account-open", label: "One account open" },
    { id: "five-hours", label: "5 hours" },
    { id: "mixed", label: "Proxy and direct sign-in" },
    { id: "many", label: "50 accounts" },
    { id: "no-results", label: "Search without result" },
    { id: "no-key", label: "No management key" },
    { id: "offline", label: "Proxy offline" },
    { id: "loading", label: "First reading" },
    { id: "direct", label: "Without a proxy" },
    { id: "direct-blocked", label: "Without a proxy: providers that need you" },
    { id: "turned-off", label: "Usage turned off" },
    { id: "no-providers", label: "No providers" },
    { id: "load-failed", label: "Usage did not load" },
  ],
});

const SCENES: Record<string, UsageScene> = {
  accounts: { set: "all" },
  "account-open": { set: "all", openId: "claude-alex", pinnedId: "claude-alex" },
  "five-hours": { set: "all", period: "session" },
  mixed: { set: "mixed" },
  many: { set: "many" },
  "no-results": { set: "all", query: "marketing" },
  "no-key": { set: "directOnly", proxy: "no-key" },
  offline: { set: "all", proxy: "offline" },
  loading: { set: "all", proxy: "loading" },
  direct: { set: "direct", direct: true },
  "direct-blocked": { set: "directBlocked", direct: true },
  "turned-off": { set: "direct", direct: true, empty: "off" },
  "no-providers": { set: "direct", direct: true, empty: "no-providers" },
  "load-failed": { set: "direct", direct: true, empty: "failed" },
};

function UsageWindowScene({ scene }: { scene: UsageScene }) {
  return <UsageDesk model={useUsageAccounts(scene)} surface="window" />;
}

export default function UsageWindowDraft({ state }: PrototypeProps) {
  return <UsageWindowScene key={state} scene={SCENES[state] ?? SCENES.accounts!} />;
}
