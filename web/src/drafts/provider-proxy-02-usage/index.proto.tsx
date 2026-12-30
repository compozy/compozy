import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  useUsageAccounts,
  type UsageScene,
} from "../provider-proxy-shared/hooks/use-usage-accounts";
import { UsageDesk } from "../provider-proxy-shared/usage-desk";

export const meta = definePrototype({
  title: "Usage from the menu bar",
  spec: "provider-proxy",
  surface: "S3",
  route: "/",
  states: [
    { id: "accounts", label: "All accounts" },
    { id: "account-open", label: "One account open" },
    { id: "mixed", label: "Proxy and direct sign-in" },
    { id: "one-account", label: "One account" },
    { id: "many", label: "50 accounts" },
    { id: "no-results", label: "Search without result" },
    { id: "failed", label: "One reading failed" },
    { id: "provider-empty", label: "Codex has no account available" },
    { id: "testing", label: "Testing a waiting account" },
    { id: "test-failed", label: "Test: still at the limit" },
    { id: "names-hidden", label: "Names hidden" },
    { id: "no-key", label: "No management key" },
    { id: "offline", label: "Proxy offline" },
    { id: "loading", label: "First reading" },
    { id: "direct", label: "Without a proxy" },
    { id: "direct-open", label: "Without a proxy: Claude open" },
    { id: "direct-balance", label: "Without a proxy: balance, no percent" },
    { id: "direct-blocked", label: "Without a proxy: providers that need you" },
    { id: "direct-stale", label: "Without a proxy: old reading" },
    { id: "direct-unavailable", label: "Without a proxy: CompozyOS unavailable" },
    { id: "direct-loading", label: "Without a proxy: first reading" },
  ],
});

const SCENES: Record<string, UsageScene> = {
  accounts: { set: "all" },
  "account-open": { set: "all", openId: "claude-alex", pinnedId: "claude-alex" },
  mixed: { set: "mixed" },
  "one-account": { set: "one", openId: "claude-alex" },
  many: { set: "many" },
  "no-results": { set: "all", query: "marketing" },
  failed: { set: "failed", tab: "agy", openId: "agy-team" },
  "provider-empty": { set: "codexEmpty", tab: "codex" },
  testing: {
    set: "all",
    tab: "codex",
    openId: "codex-build",
    test: { id: "codex-build", state: "running" },
  },
  "test-failed": {
    set: "all",
    tab: "codex",
    openId: "codex-build",
    test: { id: "codex-build", state: "failed" },
  },
  "names-hidden": { set: "all", namesHidden: true },
  "no-key": { set: "directOnly", proxy: "no-key" },
  offline: { set: "all", proxy: "offline" },
  loading: { set: "all", proxy: "loading" },
  direct: { set: "direct", direct: true },
  "direct-open": { set: "direct", direct: true, openId: "claude" },
  "direct-balance": { set: "direct", direct: true, openId: "openrouter" },
  "direct-blocked": { set: "directBlocked", direct: true },
  "direct-stale": { set: "directBlocked", direct: true, openId: "codex" },
  "direct-unavailable": { set: "direct", direct: true, proxy: "offline" },
  "direct-loading": { set: "direct", direct: true, proxy: "loading" },
};

function PopoverScene({ scene }: { scene: UsageScene }) {
  return <UsageDesk model={useUsageAccounts(scene)} surface="popover" />;
}

export default function UsageDraft({ state }: PrototypeProps) {
  return <PopoverScene key={state} scene={SCENES[state] ?? SCENES.accounts!} />;
}
