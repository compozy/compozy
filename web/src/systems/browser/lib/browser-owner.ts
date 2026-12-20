import type { Locale } from "@compozy/i18n";
import { shell_apps_user } from "@compozy/i18n/messages/shell_apps";

export function browserOwnerName(
  owner: string,
  projects: Record<string, string> | undefined,
  locale: Locale
) {
  if (owner === "@user") return shell_apps_user({}, { locale });
  return projects?.[owner] ?? owner;
}
