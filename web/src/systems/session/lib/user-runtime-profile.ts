import { USER_SCOPE_SELECTOR } from "@/systems/workspace/lib/destination";

/** The profile that owns the providers of a User-scope session; absent for the default one. */
export function userRuntimeProfile(workspaceId: string, profileName?: string): string | undefined {
  const profile = profileName?.trim();
  if (workspaceId === USER_SCOPE_SELECTOR && profile && profile !== "default") return profile;
  return undefined;
}
