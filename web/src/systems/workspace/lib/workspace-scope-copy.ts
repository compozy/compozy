import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/workspace";
import type { Focus } from "./destination";

/** Destination vocabulary: All projects (the globe), User, and projects. Never "Global". */
export const DESTINATION_COPY = {
  get allProjects() {
    return m.workspace_all_projects();
  },
  get user() {
    return m.workspace_user();
  },
  /** An automation run whose source project could not be established. */
  get unknownProject() {
    return m.workspace_unknown_project();
  },
  get liveOn() {
    return m.workspace_all_projects_on();
  },
  get liveOff() {
    return m.workspace_all_projects_off();
  },
  get skipOnboarding() {
    return m.workspace_skip_use_my_home_folder();
  },
} as const;

/** Globe tooltip while All projects is on: where turning it off returns. */
export function allProjectsTooltipOn(focusName: string, locale: Locale = getLocale()): string {
  return m.workspace_back_to_focus_name({ focus_name: focusName }, { locale });
}

/** Where a new item lands: inside a project, or in User outside any project. */
export type DestinationKind = "project" | "user";

/** Display name of a destination: the project's name, or "User". */
export function destinationLabel(
  kind: DestinationKind,
  workspaceName: string | undefined | null
): string {
  if (kind === "user") return DESTINATION_COPY.user;
  const name = workspaceName?.trim();
  return name && name.length > 0 ? name : "project";
}

/** Display name of a focus: the project's name, or "User". */
export function focusLabel(focus: Focus, workspaceName: string | undefined | null): string {
  return destinationLabel(focus.kind, workspaceName);
}
