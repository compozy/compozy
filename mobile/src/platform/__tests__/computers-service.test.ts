import type { ComputerSnapshot } from "@/data/types";
import { deriveComputerStatus } from "@/features/computers/computer-status";

import {
  ComputersService,
  toComputerSnapshot,
  type CloudComputer,
} from "../computers/computers-service";

const base: CloudComputer = {
  id: "cmp_01",
  name: "mac-studio",
  platform: "darwin_arm64",
  version: "0.9.0",
  online: true,
  remote_enabled: true,
  plan_limited: false,
  tls_root_sha256: "pin",
  hosted_hostname: "studio-1c9d.compozy.run",
  capabilities: ["mobile_gate.v1"],
};

const bridgeError = (code: string) => Object.assign(new Error("Refused."), { code });

describe("computer status from the cloud record and the last attempt", () => {
  const statusOf = (patch: Partial<CloudComputer>, code?: string | null) =>
    deriveComputerStatus(
      toComputerSnapshot(
        { ...base, ...patch },
        code === undefined ? undefined : { target: "", code }
      )
    );

  test.each<[string, Partial<CloudComputer>, string | null | undefined, string]>([
    ["a connected computer", {}, null, "online"],
    ["a first attempt that runs", {}, undefined, "connecting"],
    ["an offline record", { online: false }, undefined, "offline"],
    ["an offline answer of the bridge", {}, "computer_offline", "offline"],
    ["no hosted route", { hosted_hostname: "" }, undefined, "phone_access_off"],
    ["remote access off", { remote_enabled: false }, undefined, "phone_access_off"],
    ["rules that refuse phones", { phone_access_allowed: false }, undefined, "not_allowed"],
    ["a refused scope", {}, "remote_scope_denied", "not_allowed"],
    ["a Free-limited computer", { plan_limited: true }, undefined, "needs_pro"],
    ["a plan refusal", {}, "plan_required", "needs_pro"],
    ["a pending approval", {}, "device_pending_approval", "waiting_for_approval"],
    ["a denied approval", {}, "device_not_approved", "approval_denied"],
    ["a computer that reports no phone support", { capabilities: [] }, undefined, "needs_update"],
    ["an old computer refused by the cloud", {}, "computer_update_required", "needs_update"],
    ["a failed pin", {}, "tls_pin_mismatch", "cannot_verify"],
    ["an unconfirmed access", {}, "access_unconfirmed", "access_unconfirmed"],
    ["a cloud failure", {}, "cloud_unreachable", "cannot_connect"],
  ])("UT-049: %s", (_name, patch, code, status) => {
    expect(statusOf(patch, code)).toBe(status);
  });
});

describe("ComputersService", () => {
  /** Runs `list` like the poller does, and waits for the connections that it starts. */
  function setup(computers: CloudComputer[], connectImpl: (id: string) => Promise<void>) {
    const connectComputer = jest.fn(async (id: string) => {
      // The bridge is native, so its answer never arrives before `list` returns.
      await new Promise(resolve => setTimeout(resolve, 0));
      await connectImpl(id);
    });
    const cloud = { computers };
    const service = new ComputersService({
      cloudFetch: async () => new Response(JSON.stringify(cloud), { status: 200 }),
      connectComputer,
    });
    let latest: ComputerSnapshot[] = [];
    service.onChange(snapshots => {
      latest = snapshots;
    });
    const poll = async (options?: { reconnect: boolean }) => {
      latest = await service.list(options);
      await new Promise(resolve => setTimeout(resolve, 0));
    };
    const statuses = () => latest.map(deriveComputerStatus);
    return { service, connectComputer, cloud, poll, statuses };
  }

  test("shows an app update only for an explicit floor and clears it after rollback", async () => {
    let response = new Response("proxy error", { status: 426 });
    const service = new ComputersService({
      cloudFetch: async () => response,
      connectComputer: jest.fn(),
    });
    const changes = jest.fn();
    // React calls both useSyncExternalStore callbacks without a receiver.
    const { onChange, appUpdateRequired } = service;
    const unsubscribe = onChange(changes);
    await expect(service.list()).rejects.toThrow();
    expect(appUpdateRequired()).toBe(false);
    response = new Response(JSON.stringify({ code: "app_update_required" }), { status: 426 });
    await expect(service.list()).rejects.toThrow();
    expect(appUpdateRequired()).toBe(true);
    expect(changes).toHaveBeenCalledWith([]);
    unsubscribe();
    changes.mockClear();
    response = new Response(JSON.stringify({ computers: [] }), { status: 200 });
    await service.list();
    expect(appUpdateRequired()).toBe(false);
    expect(changes).not.toHaveBeenCalled();
  });

  test.each([true, false])(
    "an older response cannot reverse the latest update requirement (%s)",
    async required => {
      const floor = new Response(JSON.stringify({ code: "app_update_required" }), { status: 426 });
      const list = new Response(JSON.stringify({ computers: [base] }), { status: 200 });
      let finish: (response: Response) => void = () => undefined;
      const pending = new Promise<Response>(resolve => {
        finish = resolve;
      });
      let first = true;
      const connectComputer = jest.fn();
      const service = new ComputersService({
        cloudFetch: async () => {
          if (!first) return required ? floor : list;
          first = false;
          return pending;
        },
        connectComputer,
      });
      const older = service.list();
      if (required) await expect(service.list()).rejects.toThrow("426");
      else await expect(service.list()).resolves.toHaveLength(1);
      finish(required ? list : floor);
      await expect(older).resolves.toHaveLength(required ? 0 : 1);
      expect(service.appUpdateRequired()).toBe(required);
      expect(connectComputer).toHaveBeenCalledTimes(required ? 0 : 1);
    }
  );

  test("connects to the computers that accept phones, through the pinned route", async () => {
    const { connectComputer, poll, statuses } = setup(
      [base, { ...base, id: "cmp_02", online: false }],
      async () => undefined
    );
    await poll();
    expect(connectComputer.mock.calls).toEqual([
      ["cmp_01", "https://studio-1c9d.compozy.run", "pin"],
    ]);
    expect(statuses()).toEqual(["online", "offline"]);
  });

  test("a slow connection does not hold the list, and one attempt runs at a time", async () => {
    const { connectComputer, poll, statuses } = setup([base], () => new Promise(() => undefined));
    await poll();
    await poll();
    expect(statuses()).toEqual(["connecting"]);
    expect(connectComputer).toHaveBeenCalledTimes(1);
  });

  test("US-011.AC-2: a phone waiting for approval connects on a later poll without a tap", async () => {
    let approved = false;
    const { poll, statuses } = setup([base], async () => {
      if (!approved) throw bridgeError("device_pending_approval");
    });
    await poll();
    expect(statuses()).toEqual(["waiting_for_approval"]);
    approved = true;
    await poll();
    expect(statuses()).toEqual(["online"]);
  });

  test("a call that the app itself ended does not change the status, and the next poll connects", async () => {
    const outcomes = ["suspended", "forgotten", null];
    const { service, connectComputer, poll, statuses } = setup([base], async () => {
      const code = outcomes.shift();
      if (code) throw bridgeError(code);
    });
    await poll();
    expect(statuses()).toEqual(["connecting"]);
    await poll();
    await poll();
    expect(connectComputer).toHaveBeenCalledTimes(3);
    service.reportFailure("cmp_01", "suspended");
    service.reportFailure("cmp_01", "operation_not_allowed_for_device_kind");
    service.reportFailure("cmp_01", "session_not_found");
    expect(statuses()).toEqual(["online"]);
    service.reportFailure("cmp_01", "access_unconfirmed");
    expect(statuses()).toEqual(["access_unconfirmed"]);
  });

  test("records a refusal before the first connection result only for an eligible computer", async () => {
    const { service, poll, statuses } = setup(
      [base, { ...base, id: "cmp_02", online: false }],
      async () => undefined
    );
    const changed = jest.fn();
    service.onChange(changed);
    await service.list();
    service.reportFailure("cmp_unknown", "access_unconfirmed");
    service.reportFailure("cmp_02", "access_unconfirmed");
    expect(changed).not.toHaveBeenCalled();

    service.reportFailure("cmp_01", "access_unconfirmed");
    service.reportFailure("cmp_01", "plan_required");
    expect(changed).toHaveBeenCalledTimes(1);
    expect(statuses()).toEqual(["access_unconfirmed", "offline"]);

    await poll();
    expect(statuses()).toEqual(["online", "offline"]);
  });

  test("a computer that goes offline, or gets a new address or pin, connects again", async () => {
    const { connectComputer, cloud, poll } = setup([base], async () => undefined);
    await poll();
    cloud.computers = [{ ...base, online: false }];
    await poll();
    cloud.computers = [base];
    await poll();
    expect(connectComputer).toHaveBeenCalledTimes(2);
    cloud.computers = [{ ...base, tls_root_sha256: "pin-2" }];
    await poll();
    expect(connectComputer).toHaveBeenLastCalledWith(
      "cmp_01",
      "https://studio-1c9d.compozy.run",
      "pin-2"
    );
  });

  test("a computer refused by the plan connects after the account gets Pro", async () => {
    let pro = false;
    const { cloud, poll, statuses } = setup([base], async () => {
      if (!pro) throw bridgeError("plan_required");
    });
    await poll();
    cloud.computers = [{ ...base, plan_limited: true }];
    await poll();
    expect(statuses()).toEqual(["needs_pro"]);
    pro = true;
    cloud.computers = [base];
    await poll();
    expect(statuses()).toEqual(["online"]);
  });

  test("a result of the old account does not reach the list after sign-out", async () => {
    const onChange = jest.fn();
    const { service, poll } = setup([base], async () => {
      // The user signs out while the call runs.
      service.reset();
      throw bridgeError("computer_offline");
    });
    service.onChange(onChange);
    await poll();
    expect(onChange).not.toHaveBeenCalled();
  });

  test("the user can try a denied computer again; a poll does not", async () => {
    const { service, connectComputer, poll } = setup([base], async () => {
      throw bridgeError("device_not_approved");
    });
    await poll();
    await poll();
    expect(connectComputer).toHaveBeenCalledTimes(1);
    await poll({ reconnect: true });
    expect(connectComputer).toHaveBeenCalledTimes(2);
    await service.retry("cmp_01");
    expect(connectComputer).toHaveBeenCalledTimes(3);
  });

  test("a failed read rejects, so the screen marks its rows as old", async () => {
    const service = new ComputersService({
      cloudFetch: async () => new Response("{}", { status: 503 }),
      connectComputer: jest.fn(),
    });
    await expect(service.list()).rejects.toThrow("503");
  });
});
