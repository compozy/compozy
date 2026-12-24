import { useSelector } from "@xstate/store-react";
import { useContext } from "react";

import { ProfilePinContext } from "../lib/profile-pin-context";
import { profileViewStore } from "../stores/profile-view-store";
import type { ProfileView } from "../types";

/** The profile the enclosing window is pinned to, or `null` when it follows the shell. */
export function usePinnedProfile(): string | null {
  return useContext(ProfilePinContext);
}

/** The enclosing window is pinned to a profile that a window following the shell does not show.
 * A shell view that is not known yet counts as one, so a link never opens another profile. */
export function usePinIsForeign(): boolean {
  const pinned = usePinnedProfile();
  const shell = useSelector(profileViewStore, state => state.context.view);
  if (pinned === null) return false;
  return shell === null || (shell.kind === "profile" && shell.profile !== pinned);
}

/** The shell's view, unless the enclosing window is pinned to one profile. */
export function usePinnedProfileView(view: ProfileView): ProfileView {
  const pinned = usePinnedProfile();
  return pinned ? { kind: "profile", profile: pinned } : view;
}
