import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
import type { ComputerId } from "@/lib/computer-scope";
import type { CreatedSessionPayload } from "../adapters/session-api";
import {
  destinationCopy,
  USER_SCOPE_SELECTOR,
  type FocusedDataScope,
  type WorkspacePayload,
} from "@/systems/workspace";

/** Last All-projects create target in this browser: a workspace id, or `@user` for User. */
export const LAST_SESSION_PROJECT_STORAGE_KEY = "compozy:new-session:last-project";

/** Runs once, for the session that this opening of the dialog creates; never for a later one. */
export type SessionCreatedListener = (
  session: CreatedSessionPayload,
  computerId: ComputerId
) => void;

/**
 * What a surface asks of session creation: a folder to file the session into
 * and, under All projects or All profiles, the project and profile that folder
 * (or list group) belongs to, so the inline pickers start there.
 */
export interface SessionCreateOpenOptions {
  folderId?: string;
  /** A workspace id, or `@user` for User. */
  workspaceId?: string;
  profile?: string;
  /** Target computer (`F10`); preselects Run on when set. */
  computerId?: ComputerId;
  /** When true, Run on starts fixed to `computerId` (not Auto) (`R14`, `R15`). */
  fixedComputer?: boolean;
  /** Hands the new session to the surface that asked for it, before its window opens. */
  onCreated?: SessionCreatedListener;
}

/** One row of a destination picker. */
export interface SessionTargetOption {
  value: string;
  label: string;
}

/**
 * Project picker rows in switcher order, ending with User — always present, so
 * zero projects still leave one target.
 */
export function sessionProjectOptions(
  workspaces: readonly Pick<WorkspacePayload, "id" | "name">[],
  locale: Locale
): SessionTargetOption[] {
  return [
    ...workspaces.map(workspace => ({
      value: workspace.id,
      label: workspace.name,
    })),
    { value: USER_SCOPE_SELECTOR, label: destinationCopy(locale).user },
  ];
}

/** Profile picker rows: every profile that can still own new work, in list order. */
export function sessionProfileOptions(
  profiles: readonly { name: string; archived_at?: string | null }[]
): SessionTargetOption[] {
  return profiles
    .filter(owner => owner.archived_at == null)
    .map(owner => ({
      value: owner.name,
      label: owner.name,
    }));
}

/**
 * Project prefill (ADR-003): the focused window's binding, then the last
 * project used from All projects, then the first project — User only when no
 * project exists. A candidate that is no longer an option is skipped, so an
 * unregistered id is never offered or submitted.
 */
export function prefillSessionProject(
  options: readonly SessionTargetOption[],
  candidates: { focusedBinding?: string | null; lastUsed?: string | null }
): string {
  const values = new Set(options.map(option => option.value));
  for (const candidate of [candidates.focusedBinding, candidates.lastUsed]) {
    if (candidate && values.has(candidate)) return candidate;
  }
  return options[0]?.value ?? USER_SCOPE_SELECTOR;
}

/** The scope a picker value names. */
export function sessionTargetScope(value: string): FocusedDataScope {
  return value === USER_SCOPE_SELECTOR ? { kind: "user" } : { kind: "project", workspaceId: value };
}

export function readLastSessionProject(): string | null {
  if (typeof window === "undefined") return null;
  try {
    return window.localStorage.getItem(LAST_SESSION_PROJECT_STORAGE_KEY);
  } catch {
    return null;
  }
}

export function writeLastSessionProject(value: string): void {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.setItem(LAST_SESSION_PROJECT_STORAGE_KEY, value);
  } catch {
    // Storage unavailable: the next create falls back to the first project.
  }
}

/** "Session started in {project} · {profile}" — names both axes the operator may have aggregated. */
export function sessionStartedToast(projectLabel: string, profile: string, locale: Locale): string {
  return m.session_status_session_started_in_project_label_profile(
    {
      project_label: projectLabel,
      profile,
    },
    { locale }
  );
}
