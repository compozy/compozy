import type { DefaultOptions } from "@tanstack/react-query";

/**
 * The daemon is usually on this computer, so the internet state of the browser says nothing about
 * it. With the library default, "offline" parks each read and each action. A parked action then
 * runs by itself when the internet returns, also after the operator no longer wants it. "always"
 * sends the request now, and a daemon that does not answer gives a visible error.
 *
 * "always" also turns off the reread on reconnect. The policy keeps it, because a browser that uses
 * a remote daemon loses that daemon together with the internet.
 */
export const DAEMON_NETWORK_POLICY = {
  queries: { networkMode: "always", refetchOnReconnect: true },
  mutations: { networkMode: "always" },
} as const satisfies DefaultOptions;
