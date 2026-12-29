import { prototypeState } from "@protohq/cli/expo";

import { createFixtureDataSource } from "@/data/fixture-data-source";

export function createAppDataSource() {
  const signedIn = prototypeState() !== "sign-in";
  const source = createFixtureDataSource({ signedIn, latencyMs: 0 });
  // A returning user already saw the notification offer after the first sign-in.
  if (signedIn) source.notifications.markPromptSeen();
  return source;
}
