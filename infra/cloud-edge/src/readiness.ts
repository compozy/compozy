// SPDX-License-Identifier: FSL-1.1-MIT

import { SETTINGS_HEADER } from "./policy";

const HEALTH_URL = "http://container/healthz";
const READY_FOR_MS = 1_000;

interface Instance {
  fetch(request: Request): Promise<Response>;
}

/**
 * Remembers for one second that an instance was ready, so a burst of requests does not check it each time.
 * It keeps only times. A Worker must not wait for the I/O of another request, so concurrent checks stay separate.
 */
export class Readiness {
  readonly #readyUntil = new Map<string, number>();

  isRecent(name: string): boolean {
    return (this.#readyUntil.get(name) ?? 0) > Date.now();
  }

  forget(name: string): void {
    this.#readyUntil.delete(name);
  }

  async check(
    name: string,
    instance: Instance,
    timeoutMs: number,
    generation?: string
  ): Promise<boolean> {
    const ready = await probe(instance, timeoutMs, generation);
    if (ready) this.#readyUntil.set(name, Date.now() + READY_FOR_MS);
    else this.forget(name);
    return ready;
  }
}

async function probe(instance: Instance, timeoutMs: number, generation?: string): Promise<boolean> {
  try {
    const response = await instance.fetch(
      new Request(HEALTH_URL, {
        signal: AbortSignal.timeout(timeoutMs),
        headers: generation ? { [SETTINGS_HEADER]: generation } : undefined,
        redirect: "manual",
      })
    );
    await response.body?.cancel();
    return response.status === 200;
  } catch {
    return false;
  }
}
