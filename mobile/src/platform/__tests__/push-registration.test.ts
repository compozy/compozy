import { createMemoryStore } from "@/data/key-value-store";
import { DEFAULT_NOTIFICATION_PREFS, type NotificationPermission } from "@/data/notifications";

import {
  PushRegistration,
  RETRY_DELAYS_MS,
  type PushRegistrationDeps,
} from "../notifications/push-registration";

const PATH = "/v1/devices/self/push";
const REFUSED_ATTESTATION = { status: 400, code: "invalid_push_attestation" };
const UNAVAILABLE = { status: 503, code: "unavailable" };

interface Answer {
  status: number;
  code?: string;
}

/** The registration over a fake cloud and fake push keys. `answers` are the next cloud answers. */
function setup(store = createMemoryStore()) {
  const phone = { permission: "granted" as NotificationPermission, token: "token-1" };
  const answers: Answer[] = [];
  let keyNumber = 0;
  const requests: { method?: string; body: Record<string, unknown> | null }[] = [];
  const deps: PushRegistrationDeps = {
    platform: "apns",
    environment: async () => "sandbox",
    permission: async () => phone.permission,
    deviceToken: async () => phone.token,
    keys: {
      generatePushKey: async () => {
        keyNumber++;
        return { kty: "EC", crv: "P-256", x: "x", y: `${keyNumber}`, use: "enc" };
      },
      pushPublicKey: async () =>
        keyNumber ? { kty: "EC", crv: "P-256", x: "x", y: `${keyNumber}`, use: "enc" } : null,
      signPushAttestation: async () => `attestation of key ${keyNumber}`,
    },
    cloudFetch: async (path, init) => {
      expect(path).toBe(PATH);
      requests.push({
        method: init?.method,
        body: init?.body ? JSON.parse(String(init.body)) : null,
      });
      const { status, code } = answers.shift() ?? { status: 200 };
      return new Response(JSON.stringify({ code }), { status });
    },
    store,
  };
  const registration = new PushRegistration(deps);
  /** Returns the requests since the last call. */
  const sent = async () => {
    await jest.advanceTimersByTimeAsync(0);
    return requests.splice(0);
  };
  return { registration, phone, answers, sent };
}

beforeEach(() => {
  jest.useFakeTimers();
});

afterEach(() => {
  jest.useRealTimers();
});

describe("push registration (US-020)", () => {
  it("Should reject late pushes after sign-out and during a different sign-in", async () => {
    const { registration, sent } = setup();
    registration.start("dev_1");
    await sent();
    expect(registration.accepts("dev_1")).toBe(true);
    registration.stop();
    expect(registration.accepts("dev_1")).toBe(false);
    expect(registration.accepts(undefined)).toBe(false);
    registration.start("dev_2");
    await sent();
    expect(registration.accepts("dev_1")).toBe(false);
    expect(registration.accepts("dev_2")).toBe(true);
    expect(registration.accepts(undefined)).toBe(true);
  });

  it("Should register the token, the attested key, and the choices of this phone", async () => {
    const { registration, sent } = setup();
    registration.start("dev_1");
    expect(await sent()).toEqual([
      {
        method: "PUT",
        body: {
          platform: "apns",
          environment: "sandbox",
          token: "token-1",
          push_attestation: "attestation of key 1",
          prefs: { needs_you: true, finished: false, muted_computers: [] },
        },
      },
    ]);
  });

  it("Should register again after a new sign-in with the same token, with a new push key", async () => {
    const { registration, sent } = setup();
    const stop = registration.start("dev_1");
    await sent();
    stop();

    // The sign-out deleted the registration in the cloud. The platform token stays the same.
    registration.start("dev_2");
    expect(await sent()).toMatchObject([
      { method: "PUT", body: { token: "token-1", push_attestation: "attestation of key 2" } },
    ]);
  });

  it("Should keep the push key at the next launch of the same sign-in", async () => {
    const { registration, sent } = setup();
    const stop = registration.start("dev_1");
    await sent();
    stop();

    registration.start("dev_1");
    expect(await sent()).toMatchObject([{ body: { push_attestation: "attestation of key 1" } }]);
  });

  it("Should make a new push key when the cloud refuses the attestation", async () => {
    const { registration, answers, sent } = setup();
    answers.push(REFUSED_ATTESTATION);
    registration.start("dev_1");
    expect(await sent()).toMatchObject([
      { body: { push_attestation: "attestation of key 1" } },
      { body: { push_attestation: "attestation of key 2" } },
    ]);
  });

  it("Should register a changed token once, and ignore a repeated one", async () => {
    const { registration, phone, sent } = setup();
    registration.start("dev_1");
    await sent();

    registration.tokenChanged("token-1");
    expect(await sent()).toEqual([]);

    phone.token = "token-2";
    registration.tokenChanged("token-2");
    expect(await sent()).toMatchObject([{ method: "PUT", body: { token: "token-2" } }]);
  });

  it("Should delete the registration when the user turns the permission off", async () => {
    const { registration, phone, sent } = setup();
    registration.start("dev_1");
    await sent();

    phone.permission = "denied";
    await registration.foreground();
    expect(await sent()).toEqual([{ method: "DELETE", body: null }]);

    phone.permission = "granted";
    await registration.foreground();
    expect(await sent()).toMatchObject([{ method: "PUT" }]);
  });

  it("Should send nothing before the user allows notifications", async () => {
    const { registration, phone, sent } = setup();
    phone.permission = "undetermined";
    registration.start("dev_1");
    expect(await sent()).toEqual([]);
  });

  it("Should try again later after a failure, and stop at sign-out", async () => {
    const { registration, answers, sent } = setup();
    answers.push(UNAVAILABLE, UNAVAILABLE);
    const stop = registration.start("dev_1");
    expect(await sent()).toHaveLength(1);

    await jest.advanceTimersByTimeAsync(RETRY_DELAYS_MS[0]!);
    expect(await sent()).toHaveLength(1);

    stop();
    await jest.advanceTimersByTimeAsync(RETRY_DELAYS_MS.at(-1)! * 2);
    expect(await sent()).toEqual([]);
  });

  it("Should keep the old choices when the cloud does not take the new ones (US-021)", async () => {
    const { registration, answers, sent } = setup();
    registration.start("dev_1");
    await sent();
    const next = { needsYou: true, finished: true, mutedComputers: ["cmp_1"] };

    answers.push(UNAVAILABLE);
    await expect(registration.setPrefs(next)).rejects.toThrow();
    expect(registration.prefs()).toEqual(DEFAULT_NOTIFICATION_PREFS);

    await sent();
    await registration.setPrefs(next);
    expect(registration.prefs()).toEqual(next);
    expect(await sent()).toMatchObject([
      { body: { prefs: { needs_you: true, finished: true, muted_computers: ["cmp_1"] } } },
    ]);
  });
});
