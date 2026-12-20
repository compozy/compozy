import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/workspace";
import type { Focus } from "./destination";

/** Destination vocabulary: All projects (the globe), User, and projects. Never "Global". */
export function destinationCopy(locale: Locale) {
  return {
    get allProjects() {
      return m.workspace_all_projects({}, { locale });
    },
    get user() {
      return m.workspace_user({}, { locale });
    },
    /** An automation run whose source project could not be established. */
    get unknownProject() {
      return m.workspace_unknown_project({}, { locale });
    },
    get liveOn() {
      return m.workspace_all_projects_on({}, { locale });
    },
    get liveOff() {
      return m.workspace_all_projects_off({}, { locale });
    },
    get skipOnboarding() {
      return m.workspace_skip_use_my_home_folder({}, { locale });
    },
  } as const;
}

export const DESTINATION_COPY = {
  get allProjects() {
    return destinationCopy(getLocale()).allProjects;
  },
  get user() {
    return destinationCopy(getLocale()).user;
  },
  get liveOn() {
    return destinationCopy(getLocale()).liveOn;
  },
  get liveOff() {
    return destinationCopy(getLocale()).liveOff;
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
  workspaceName: string | undefined | null,
  locale: Locale = getLocale()
): string {
  if (kind === "user") return destinationCopy(locale).user;
  const name = workspaceName?.trim();
  return name && name.length > 0
    ? name
    : m.workspace_project({}, { locale }).toLocaleLowerCase(locale);
}

/** Display name of a focus: the project's name, or "User". */
export function focusLabel(
  focus: Focus,
  workspaceName: string | undefined | null,
  locale: Locale = getLocale()
): string {
  return destinationLabel(focus.kind, workspaceName, locale);
}
