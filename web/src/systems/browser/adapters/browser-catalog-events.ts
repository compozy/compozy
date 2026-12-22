import { z } from "zod";

import { computerApiPath } from "@/lib/api-client";
import type { BrowserScope } from "../types";
import { browserPath } from "./browser-http";

const position = z.object({ epoch: z.string().min(1), seq: z.number().int().nonnegative() });
const ready = z.object({ catalog: position });
const changed = z.object({
  catalog: position,
  kind: z.enum(["upserted", "removed"]),
  workspace_id: z.string().min(1),
  profile_id: z.string(),
  tab_id: z.string().min(1),
  home_session_id: z.string(),
  previous_home_session_id: z.string().optional(),
  reason: z.string().optional(),
});
const reveal = z.object({
  workspace_id: z.string().min(1),
  profile_id: z.string(),
  tab_id: z.string().min(1),
  home_session_id: z.string(),
  turn_age_ms: z.number().nonnegative(),
  expires_in_ms: z.number().positive(),
});

export type BrowserCatalogChange = z.infer<typeof changed>;
export type BrowserRevealEvent = z.infer<typeof reveal>;
export type BrowserCatalogEvent =
  | ({ type: "ready" } & z.infer<typeof ready>)
  | ({ type: "changed" } & BrowserCatalogChange)
  | ({ type: "reveal" } & BrowserRevealEvent)
  | { type: "reset" };

export const BROWSER_CATALOG_EVENTS = [
  "ready",
  "reset",
  "browser_catalog_changed",
  "browser_reveal",
] as const;

/** Reads one frame. Null means a frame this client cannot trust, so the lists must be reread. */
export function parseBrowserCatalogEvent(
  name: (typeof BROWSER_CATALOG_EVENTS)[number],
  data: unknown
): BrowserCatalogEvent | null {
  if (name === "reset") return { type: "reset" };
  let value: unknown;
  try {
    value = typeof data === "string" ? JSON.parse(data) : undefined;
  } catch {
    return null;
  }
  if (name === "ready") {
    const result = ready.safeParse(value);
    return result.success ? { type: "ready", ...result.data } : null;
  }
  if (name === "browser_reveal") {
    const result = reveal.safeParse(value);
    return result.success ? { type: "reveal", ...result.data } : null;
  }
  const result = changed.safeParse(value);
  return result.success ? { type: "changed", ...result.data } : null;
}

/** One stream per workspace; the All projects aggregate has its own. */
export function browserCatalogStreamPath(scope: BrowserScope) {
  return computerApiPath(
    scope.computerId,
    browserPath(
      scope,
      "/api/browsers/catalog-stream",
      scope.workspaceId === "global"
        ? { all_workspaces: true }
        : { workspace_id: scope.workspaceId }
    )
  );
}
