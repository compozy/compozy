import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { useActiveWorkspace } from "./use-active-workspace";
import { useUserHomeDir } from "./use-user-home-dir";
import type { DataScope } from "../lib/destination";
import { destinationCopy } from "../lib/workspace-scope-copy";

export interface CreateDestination {
  /** Where new work lands; `null` while resolution is unsettled. */
  dataScope: DataScope | null;
  /** True while scope resolution is unsettled — withhold submits that bind a destination. */
  pending: boolean;
  workspaceId: string | null;
  workspaceName: string | null;
  destinationLabel: string;
  runtimeWorkspaceId: string | null;
  /** Session root, or the operator home outside a project, for `kind="session"` statements. */
  sessionRoot: string;
}

function labelFor(dataScope: DataScope | null, workspaceName: string, locale: Locale): string {
  if (dataScope?.kind === "all") return destinationCopy(locale).allProjects;
  if (dataScope?.kind === "user") return destinationCopy(locale).user;
  return workspaceName;
}

/** Derived create/install landing from the menubar-owned destination. */
export function useCreateDestination(): CreateDestination {
  const locale = useLocale();
  const active = useActiveWorkspace();
  const project = active.dataScope?.kind === "project";
  const userHomeDir = useUserHomeDir({ enabled: !project });
  const workspaceName = active.activeWorkspace?.name ?? "";

  return {
    dataScope: active.dataScope,
    pending: active.pending,
    workspaceId: project ? active.activeWorkspaceId : null,
    workspaceName: project ? workspaceName || null : null,
    destinationLabel: labelFor(active.dataScope, workspaceName, locale),
    runtimeWorkspaceId: active.runtimeWorkspaceId,
    sessionRoot: project ? (active.activeWorkspace?.root_dir ?? "") : (userHomeDir ?? "~"),
  };
}
