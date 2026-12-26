// SPDX-License-Identifier: FSL-1.1-MIT

const replicas = ["cloud-0", "cloud-1"] as const;

function comparison(value: string | null, expected: string): string {
  if (!value) return "missing";
  return value === expected ? "match" : "mismatch";
}

// Only the deployment job uses this state. Never copy response data into diagnostics.
export class RolloutHealth {
  readonly #revision: string;
  readonly #generation: string;
  readonly #matches = new Map<string, number>();
  readonly #latest = new Map<string, string>();
  #unidentified = false;
  #requestFailed = false;

  constructor(revision: string, generation: string) {
    this.#revision = revision;
    this.#generation = generation;
  }

  async observe(response: Response | undefined): Promise<boolean> {
    if (!response) {
      this.#requestFailed = true;
      return false;
    }

    const instance = response.headers.get("X-Compozy-Cloud-Instance");
    const name = replicas.find(replica => replica === instance);
    const revision = comparison(response.headers.get("X-Compozy-Cloud-Revision"), this.#revision);
    const settings = comparison(response.headers.get("X-Compozy-Cloud-Settings"), this.#generation);
    let health = "http-error";
    if (response.ok) {
      try {
        const body = (await response.json()) as { status?: string };
        health = body.status === "ok" ? "ok" : "unhealthy";
      } catch {
        health = "invalid-body";
      }
    } else {
      await response.body?.cancel().catch(() => undefined);
    }

    if (name) {
      this.#latest.set(name, `health=${health} revision=${revision} settings=${settings}`);
    } else {
      this.#unidentified = true;
    }
    if (health === "invalid-body")
      throw new Error("Invalid cloud health response. " + this.failure());
    if (!name || health !== "ok" || revision !== "match" || settings !== "match") return false;
    this.#matches.set(name, Date.now());
    return this.#missing().length === 0;
  }

  #missing(): string[] {
    const now = Date.now();
    return replicas.filter(name => {
      const last = this.#matches.get(name);
      return last === undefined || now - last > 60_000;
    });
  }

  failure(): string {
    const missing = this.#missing();
    const details = replicas.map(name => {
      const match = !this.#matches.has(name)
        ? "never"
        : missing.includes(name)
          ? "expired"
          : "recent";
      return `${name} ${this.#latest.get(name) ?? "no-response"} last-match=${match}`;
    });
    return [
      `Missing deployed revision or settings from ${missing.join(", ")}`,
      ...details,
      `unidentified-reply=${this.#unidentified} request-failed=${this.#requestFailed}`,
    ].join(". ");
  }
}
