import { computerQueryKey, LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

/**
 * The desktop apps of this computer. The profile is a segment of each key, so a change of profile
 * starts an empty read. One list holds each project of the profile, and each row names its project.
 */
export const nativeAppKeys = {
  all: computerQueryKey(LOCAL_COMPUTER_ID, "native-apps"),
  statuses: () => [...nativeAppKeys.all, "status"] as const,
  status: (profile: string) => [...nativeAppKeys.statuses(), profile] as const,
  grants: (profile: string) => [...nativeAppKeys.all, "grants", profile] as const,
};
