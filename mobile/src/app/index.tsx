import { Redirect, type Href } from "expo-router";

import { useSession } from "@/features/auth/session-context";
import { startRoute } from "@/features/shell/start-route";

/** Sends the user to the first screen of their state. Every sign-in and sign-out lands here. */
export default function Index() {
  const { state } = useSession();
  const route = startRoute(state);
  // The splash screen stays up while the stored session loads.
  return route ? <Redirect href={route as Href} /> : null;
}
