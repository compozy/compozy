import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { basename, dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { parse as parseToml } from "smol-toml";
import { z } from "zod";
import extensionsFeed from "../../../catalog/v3/extensions.json";
import { extensionEntrySchema, extensionFeedSchema } from "./marketplace-catalog-schema";

export type ExtensionEntry = z.infer<typeof extensionEntrySchema>;

export interface ExtensionMcpServer {
  name: string;
  transport: string;
  authMethod: string | null;
  defaultScope: string | null;
}

export interface ExtensionManifestMeta {
  minCompozyVersion: string | null;
  provides: string[];
  permissions: string[];
  mcpServers: ExtensionMcpServer[];
  hookEvents: string[];
  agents: string[];
  skills: string[];
}

export const MARKETPLACE_SEARCH_COMMAND = "compozy marketplace search";
export const ADD_SOURCE_COMMAND =
  "compozy marketplace sources add example/team-plugins --name team";
export const extensionEntries: ExtensionEntry[] = extensionFeedSchema.parse(extensionsFeed).entries;

const packagesRoot = resolve(
  dirname(fileURLToPath(import.meta.url)),
  "..",
  "..",
  "..",
  "catalog",
  "packages"
);

const resourcePathSchema = z.object({ path: z.string().min(1) });
const mcpServerSchema = z.object({
  transport: z.string().min(1),
  default_scope: z.string().min(1).optional(),
  auth: z.object({ method: z.string().min(1).optional() }).optional(),
});
const hookSchema = z.object({ event: z.string().min(1) });

const packageManifestSchema = z.object({
  min_compozy_version: z.string().min(1).optional(),
  extension: z.object({ min_compozy_version: z.string().min(1).optional() }).optional(),
  capabilities: z.object({ provides: z.array(z.string().min(1)).default([]) }).optional(),
  permissions: z.object({ requires: z.array(z.string().min(1)).default([]) }).optional(),
  resources: z
    .object({
      mcp_servers: z.record(z.string(), mcpServerSchema).default({}),
      hooks: z.array(hookSchema).default([]),
      agents: z.array(resourcePathSchema).default([]),
      skills: z.array(resourcePathSchema).default([]),
    })
    .optional(),
});

const manifestCache = new Map<string, ExtensionManifestMeta | null>();

function listDirectoryNames(root: string, entries: readonly { path: string }[]): string[] {
  const names = new Set<string>();
  for (const item of entries) {
    const target = resolve(root, item.path);
    if (!existsSync(target)) continue;
    try {
      if (statSync(target).isFile()) {
        names.add(basename(dirname(target)));
        continue;
      }
      for (const child of readdirSync(/* turbopackIgnore: true */ target, {
        withFileTypes: true,
      })) {
        if (child.isDirectory()) names.add(child.name);
      }
    } catch {
      continue;
    }
  }
  return Array.from(names).sort();
}

const SAFE_ENTRY_ID = /^[A-Za-z0-9._~-]+$/;

/** Reads verified manifest details from `catalog/packages/<entryId>/extension.toml`, or null when unavailable. */
export function extensionManifest(entryId: string): ExtensionManifestMeta | null {
  if (!SAFE_ENTRY_ID.test(entryId) || entryId === "." || entryId === "..") return null;
  if (manifestCache.has(entryId)) return manifestCache.get(entryId) ?? null;
  const packageRoot = resolve(packagesRoot, entryId);
  const manifestPath = resolve(packageRoot, "extension.toml");
  if (!existsSync(manifestPath)) {
    manifestCache.set(entryId, null);
    return null;
  }
  try {
    const parsed = packageManifestSchema.safeParse(parseToml(readFileSync(manifestPath, "utf8")));
    if (!parsed.success) {
      manifestCache.set(entryId, null);
      return null;
    }
    const data = parsed.data;
    const resources = data.resources;
    const mcpServers: ExtensionMcpServer[] = Object.entries(resources?.mcp_servers ?? {})
      .map(([name, server]) => ({
        name,
        transport: server.transport,
        authMethod: server.auth?.method ?? null,
        defaultScope: server.default_scope ?? null,
      }))
      .sort((left, right) => left.name.localeCompare(right.name));
    const hookEvents = Array.from(new Set((resources?.hooks ?? []).map(hook => hook.event)));
    const meta: ExtensionManifestMeta = {
      minCompozyVersion: data.extension?.min_compozy_version ?? data.min_compozy_version ?? null,
      provides: data.capabilities?.provides ?? [],
      permissions: data.permissions?.requires ?? [],
      mcpServers,
      hookEvents,
      agents: listDirectoryNames(packageRoot, resources?.agents ?? []),
      skills: listDirectoryNames(packageRoot, resources?.skills ?? []),
    };
    manifestCache.set(entryId, meta);
    return meta;
  } catch {
    manifestCache.set(entryId, null);
    return null;
  }
}

export function findEntry(entryId: string): ExtensionEntry | undefined {
  return extensionEntries.find(entry => entry.entry_id === entryId);
}

export function marketplaceEntryPath(entry: Pick<ExtensionEntry, "entry_id">): string {
  return `/marketplace/${encodeURIComponent(entry.entry_id)}`;
}

export function marketplaceSearchCommand(entry: ExtensionEntry): string {
  return `${MARKETPLACE_SEARCH_COMMAND} ${entry.entry_id}`;
}

export function installCommand(entry: ExtensionEntry): string {
  return `compozy extension install ${entry.install_slug}`;
}
