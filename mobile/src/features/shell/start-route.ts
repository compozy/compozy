import type { SessionState } from "@/features/auth/session-context";

/**
 * Features that later slices turn on. The app ships each one in the same
 * release as its slice; until then the shell keeps its placeholder.
 */
export interface ShellFeatures {
  /** S6: the "Needs you" tab exists. */
  needsYou: boolean;
}

export const SHELL_FEATURES: ShellFeatures = { needsYou: true };

export type StartRoute = "/sign-in" | "/paywall" | "/computers" | null;

/**
 * Where `index` sends the app at launch (M3, Q3=a: the app is Pro-only). `RootStack` opens the same
 * screens after a sign-in or a purchase. Null while the stored session loads.
 */
export function startRoute(state: SessionState): StartRoute {
  if (state.status === "loading") return null;
  if (state.status === "signed_out") return "/sign-in";
  if (state.session.plan !== "pro") return "/paywall";
  // US-001.AC-1: after sign-in, the app shows the computers.
  return "/computers";
}
