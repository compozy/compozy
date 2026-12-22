// Push help for E2E builds only (EXPO_PUBLIC_E2E=1). A simulator gets its notification from
// `simctl push`, so the test host must encrypt one for this install. The link
// `<scheme>://e2e/push-target` makes the app send its public push key and the IDs of one waiting
// permission request to the host helper (.maestro/scripts/sim-helper.mjs).
// Production builds never read the link. A public key and IDs are not secret.
// The router reads `isE2EPushLink` in Expo Go too, so this file imports only types of the bridge.
import { PERMISSION_INTERACTION_KIND } from "@compozy/client-core";
import type { PushPublicKey } from "compozy-bridge";

import type { NeedsYouApi } from "@/data/needs-you";

import { E2E_ENABLED } from "./e2e-clock";

const PUSH_TARGET_LINK = /^[a-z][a-z0-9+.-]*:\/\/\/?e2e\/push-target\/?$/i;
// iOS allows clear HTTP to this name.
const HELPER_URL = "http://localhost:47850/push/target";
/** The registration makes the push key after the sign-in, and the tunnel needs a moment too. */
const ATTEMPTS = 25;
const ATTEMPT_INTERVAL_MS = 1_000;

export interface E2EPushDeps {
  needsYou: Pick<NeedsYouApi, "list">;
  pushPublicKey(): Promise<PushPublicKey | null>;
  generatePushKey(): Promise<PushPublicKey>;
}

export function isE2EPushLink(url: string): boolean {
  return PUSH_TARGET_LINK.test(url);
}

export function createE2EPush(deps: E2EPushDeps, enabled: boolean = E2E_ENABLED) {
  async function waitingPermission() {
    for (const { computer, interactions, sessions } of await deps.needsYou.list()) {
      for (const { kind, interaction_id, session_id } of interactions) {
        // react-doctor-disable-next-line react-doctor/rn-no-dimensions-get -- `sessions` is a Map of sessions, not Dimensions.
        const workspaceId = sessions?.get(session_id)?.workspace_id;
        if (kind !== PERMISSION_INTERACTION_KIND || !workspaceId) continue;
        return {
          computer_id: computer.id,
          workspace_id: workspaceId,
          session_id,
          request_id: interaction_id,
        };
      }
    }
    return null;
  }

  async function sendTarget(): Promise<void> {
    let key: PushPublicKey | null = null;
    let target: Awaited<ReturnType<typeof waitingPermission>> = null;
    for (let attempt = 0; attempt < ATTEMPTS && !(key && target); attempt++) {
      if (attempt > 0) await new Promise(resolve => setTimeout(resolve, ATTEMPT_INTERVAL_MS));
      key ??= await deps.pushPublicKey();
      target ??= await waitingPermission().catch(() => null);
    }
    if (!target) return;
    // A simulator without a push service has no token, so it registered nothing and has no key.
    key ??= await deps.generatePushKey();
    await fetch(HELPER_URL, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ key, target }),
    });
  }

  return {
    /** Returns true when the URL was the E2E push link. */
    handleLink(url: string): boolean {
      if (!enabled || !isE2EPushLink(url)) return false;
      // Without a target the helper reports the failure to the flow.
      void sendTarget().catch(() => undefined);
      return true;
    },
  };
}
