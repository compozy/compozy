export const WINDOW_MANAGER_CLIENT_ID_STORAGE_KEY = "compozy.window-manager.client-id";
export const WINDOW_MANAGER_CLIENT_ID_MEMORY_KEY = "compozy.window-manager.client-id.memory";

const reloadClientKey = `${WINDOW_MANAGER_CLIENT_ID_STORAGE_KEY}.reload`;

let clientIdClaim: Promise<string> | undefined;
let claimedClientId: string | undefined;

export function claimedWindowManagerClientId(): string | undefined {
  return claimedClientId;
}

function randomClientId(): string {
  const cryptoApi = globalThis.crypto;
  if (typeof cryptoApi?.randomUUID === "function") {
    return `web-${cryptoApi.randomUUID()}`;
  }
  if (typeof cryptoApi?.getRandomValues === "function") {
    const bytes = cryptoApi.getRandomValues(new Uint8Array(16));
    return `web-${Array.from(bytes, value => value.toString(16).padStart(2, "0")).join("")}`;
  }
  return `web-${Date.now()}-${Math.random().toString(36).slice(2)}`;
}

function rememberedClientId(): string | null {
  const cached = Reflect.get(globalThis, WINDOW_MANAGER_CLIENT_ID_MEMORY_KEY);
  return typeof cached === "string" && cached.trim() !== "" ? cached : null;
}

function rememberClientId(clientId: string): string {
  Reflect.set(globalThis, WINDOW_MANAGER_CLIENT_ID_MEMORY_KEY, clientId);
  return clientId;
}

function persistClientId(clientId: string): string {
  try {
    window.sessionStorage.setItem(WINDOW_MANAGER_CLIENT_ID_STORAGE_KEY, clientId);
  } catch {
    // The in-memory identity still works for the lifetime of the page.
  }
  return rememberClientId(clientId);
}

function storedWindowManagerClientId(): string {
  if (typeof window === "undefined") return "web-server-render";
  const cached = rememberedClientId();
  if (cached) return cached;
  try {
    const existing = window.sessionStorage.getItem(WINDOW_MANAGER_CLIENT_ID_STORAGE_KEY)?.trim();
    if (existing) return rememberClientId(existing);
    return persistClientId(randomClientId());
  } catch {
    return rememberClientId(randomClientId());
  }
}

export function canClaimWindowManagerClientId(): boolean {
  return typeof navigator !== "undefined" && navigator.locks !== undefined;
}

/** An exiting document leaves a one-use handoff only in that tab's storage. */
export function windowManagerDocumentId(): string {
  if (typeof window === "undefined") return "web-server-render";
  const cached = rememberedClientId();
  if (cached) return cached;
  let next = randomClientId();
  try {
    const stored = window.sessionStorage.getItem(WINDOW_MANAGER_CLIENT_ID_STORAGE_KEY);
    const handoff = window.sessionStorage.getItem(reloadClientKey);
    window.sessionStorage.removeItem(reloadClientKey);
    const navigation = window.performance.getEntriesByType?.("navigation")[0] as
      | PerformanceNavigationTiming
      | undefined;
    if (stored && handoff === stored && navigation?.type === "reload") next = stored;
    const client = next;
    const handOff = (event: PageTransitionEvent) => {
      if (event.persisted) return;
      window.removeEventListener("pagehide", handOff);
      try {
        window.sessionStorage.setItem(reloadClientKey, client);
      } catch {
        // Storage may be unavailable during document teardown.
      }
    };
    window.addEventListener("pagehide", handOff);
  } catch {
    // This document can still use its own in-memory identity.
  }
  return persistClientId(next);
}

// Start the document lock during route loading so the first shell render
// can register the client. Browsers without Web Locks still use the mount-time handoff.
export function preloadWindowManagerClientId(): void {
  if (clientIdClaim === undefined && canClaimWindowManagerClientId()) {
    void claimWindowManagerClientId();
  }
}

/** A copied sessionStorage ID must not let two live pages rotate the same daemon token. */
export function claimWindowManagerClientId(): Promise<string> {
  if (!canClaimWindowManagerClientId()) return Promise.resolve(windowManagerDocumentId());
  const initial = storedWindowManagerClientId();
  return (clientIdClaim ??= new Promise(resolve => {
    const claim = (clientId: string): Promise<void> =>
      navigator.locks.request(
        `${WINDOW_MANAGER_CLIENT_ID_STORAGE_KEY}:${clientId}`,
        { ifAvailable: true },
        lock => {
          if (!lock) return claim(randomClientId());
          claimedClientId = persistClientId(clientId);
          resolve(claimedClientId);
          // The browser releases locks when a document is destroyed. Release on a real page
          // exit too so a reload can retain this tab's ID.
          return new Promise<void>(release => {
            const pageHidden = (event: PageTransitionEvent) => {
              if (event.persisted) return;
              window.removeEventListener("pagehide", pageHidden);
              release();
            };
            window.addEventListener("pagehide", pageHidden);
          });
        }
      );
    void claim(initial).catch(() => {
      claimedClientId = persistClientId(randomClientId());
      resolve(claimedClientId);
    });
  }));
}
