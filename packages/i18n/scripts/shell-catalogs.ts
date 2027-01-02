import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import type { Plugin } from "vite";

const domains = new Set([
  "loops",
  "agent_editors",
  "automation",
  "browser",
  "marketplace",
  "web_routes",
  "dashboard",
  "shell_apps",
  "transcript_tools",
  "web_chat",
  "transcript_cards",
  "fleet",
  "desktop_apps",
  "agent",
  "agent_moves",
]);
const prefix = "virtual:compozy-shell-messages/";
const generated = /[/\\]packages[/\\]i18n[/\\]generated[/\\]([a-z0-9_]+)\.js$/;
const source = fileURLToPath(new URL("../../../web/src/", import.meta.url));

// These modules run before an operator chooses an app. Route components live in separate chunks.
function shellSource(file: string) {
  if (!/\.tsx?$/.test(file) || /(?:__tests__|drafts|mocks|stories|\.proto\.)/.test(file))
    return false;
  return (
    /^(?:routes\/[^/]+$|routes\/_app\/[^/]+$|systems\/os\/(?:lib|hooks|components)\/|systems\/agent\/(?:lib|hooks)\/)/.test(
      file
    ) ||
    file.includes("/adapters/") ||
    /(?:skeleton|fallback|loop-node-inventory|loop-graph|agent-daily-budget|agent-permissions|tool-part-error|browser-owner|browser-profile-name|session-terminal-tools|reach-place|fleet-notice|native-app-activity-strip|use-stop-native-apps|agent-command-list|agent-command-select|script-approvals-bell-section|home-page-meta|home-zone-[a-z]+|always-on-hover-card|agent-move-on-demand)\.tsx?$/.test(
      file
    )
  );
}

function shellKeys() {
  const keys = new Set<string>();
  for (const path of readdirSync(source, { encoding: "utf8", recursive: true })) {
    if (!shellSource(path.replaceAll("\\", "/"))) continue;
    const text = readFileSync(join(source, path), "utf8");
    if (!text.includes("@compozy/i18n/messages/")) continue;
    for (const [key] of text.matchAll(/\b[a-z][a-z0-9_]+_[a-z0-9_]+\b/g)) keys.add(key);
  }
  return keys;
}

/** Split the named functions emitted by compileDomain. Retain one definition per message. */
export function partitionMessages(domain: string, code: string, keys: ReadonlySet<string>) {
  const [header, ...functions] = code.split(/(?=^export function [a-z0-9_]+\()/m);
  const shared: string[] = [];
  const feature: string[] = [];
  const names: string[] = [];
  for (const fn of functions) {
    const name = /^export function ([a-z0-9_]+)\(/.exec(fn)?.[1];
    if (name && keys.has(name)) {
      names.push(name);
      shared.push(fn);
    } else feature.push(fn);
  }
  if (shared.length === 0 || feature.length === 0) return null;
  const id = prefix + domain + "_core";
  return {
    id,
    shared: [header, ...shared].join(""),
    feature: [header, ...feature, `export { ${names.join(",")} } from "${id}";\n`].join(""),
  };
}

// Keep the authored catalogs, declarations and development import paths identical.
export function splitShellCatalogs(): Plugin {
  const shared = new Map<string, string>();
  let keys: Set<string> | undefined;
  return {
    name: "compozy:shell-catalogs",
    apply: "build",
    enforce: "pre",
    transform(code, id) {
      const domain = generated.exec(id)?.[1];
      if (!domain || !domains.has(domain)) return;
      const split = partitionMessages(domain, code, (keys ??= shellKeys()));
      if (!split) return;
      shared.set(split.id, split.shared);
      return { code: split.feature, map: null };
    },
    resolveId(id) {
      if (shared.has(id)) return "\0" + id;
    },
    load(id) {
      if (id.startsWith("\0" + prefix)) return shared.get(id.slice(1));
    },
  };
}
