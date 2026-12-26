// Suite: credential approval contract (UT-015)
// Invariant: the page signs the exact statement of the shared vectors, over the bytes that it
// decoded. It derives the comparison code itself. The admission state and the number of active
// devices decide what a page without a key offers. A list is complete, also over many pages.
// Boundary IN: the daemon's encoded subjects and responses.
// Boundary OUT: rendering, and the check of a signature, which the daemon owns.
import { readFileSync } from "node:fs";
import { join } from "node:path";

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { fetchRequest } from "@/test/fetch-test-utils";
import { base64UrlToBytes } from "@/lib/base64url";

import {
  CredentialsApiError,
  fetchCredentialApprovers,
  fetchSessionCredentialRequests,
} from "../adapters/credentials-api";
import { comparisonCode } from "../lib/credential-crypto";
import { approvalPage, setupOffer, type SetupOffer } from "../lib/credential-device";
import { computerIsOffline, sentFailure } from "../lib/credential-failure";
import { credentialStatementBytes, type StatementTarget } from "../lib/credential-statement";
import { decodeDeviceSubject, decodeRequestSubject } from "../lib/credential-subject";
import { commandLine, visibleText } from "../lib/visible-text";
import { credentialRequestFixture, pendingApproverFixture } from "../mocks/fixtures";
import type { CredentialSigningContext } from "../types";

interface Vectors {
  subject: string;
  statement: Record<string, unknown> & { subject_id: string; key_id: string; iat: number };
  phone: { device_subject: string; code: string };
}

const VECTORS = JSON.parse(
  readFileSync(
    join(__dirname, "../../../../../internal/remoteproto/testdata/credential_approval.json"),
    "utf8"
  )
) as Vectors;

function json(body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { "Content-Type": "application/json" },
  });
}

describe("shared vectors", () => {
  const { statement } = VECTORS;
  const context = {
    authority_id: String(statement.authority_id),
    device_id: String(statement.device_id),
  };
  const subject = decodeRequestSubject(VECTORS.subject);

  async function statementOf(target: StatementTarget): Promise<Record<string, unknown>> {
    const bytes = await credentialStatementBytes({
      context,
      keyId: statement.key_id,
      target,
      subject: subject!.bytes,
      issuedAt: statement.iat,
    });
    return JSON.parse(new TextDecoder().decode(bytes));
  }

  it("Should build the statement of the vector, with its own random ID", async () => {
    const built = await statementOf({
      purpose: "request",
      subjectId: subject!.value.request_id,
      scope: "once",
      seconds: 0,
    });

    expect({ ...built, jti: "" }).toEqual({ ...statement, jti: "" });
    // Sixteen bytes, as the daemon requires.
    expect(built.jti).toMatch(/^[\w-]{22}$/);
  });

  it("Should carry the chosen time of a session approval, and none for a device", async () => {
    await expect(
      statementOf({ purpose: "request", subjectId: "crq_1", scope: "session", seconds: 14_400 })
    ).resolves.toMatchObject({ scope: "session", seconds: 14_400 });
    await expect(statementOf({ purpose: "device", subjectId: "cak_1" })).resolves.toMatchObject({
      purpose: "device",
      scope: "",
      seconds: 0,
    });
  });

  it("Should derive the comparison code of the device subject", async () => {
    const device = decodeDeviceSubject(VECTORS.phone.device_subject);
    expect(device).not.toBeNull();
    await expect(comparisonCode(device!.bytes)).resolves.toBe(VECTORS.phone.code);
  });
});

describe("subjects", () => {
  it("Should refuse a request that this version can't show completely", () => {
    const known = credentialRequestFixture();
    expect(decodeRequestSubject(known.subject)).not.toBeNull();
    const newer = credentialRequestFixture({}, { v: 2 as never });
    expect(decodeRequestSubject(newer.subject)).toBeNull();
    expect(decodeRequestSubject("bm90IGpzb24")).toBeNull();
    expect(decodeRequestSubject(undefined)).toBeNull();
  });

  it("Should show each character that can hide or reorder a command", () => {
    expect(visibleText("a\u202eb\u200bc\nd")).toBe("a<U+202E>b<U+200B>c\u240ad");
    expect(commandLine("psql", ["-c", "select 'a b'", "--host=db"])).toBe(
      "psql -c 'select '\\''a b'\\''' --host=db"
    );
  });
});

describe("setup offers", () => {
  const localhost = approvalPage(new URL("http://localhost:2323/vault"), {
    desktop: false,
    hosted: false,
  });
  const address = approvalPage(new URL("http://127.0.0.1:2323/vault"), {
    desktop: false,
    hosted: false,
  });
  const key = (origin: string): CredentialSigningContext["this_device"][number] => ({
    key_id: "cak_old",
    kind: "browser",
    origin,
    rp_id: "localhost",
    state: "active",
    credential_id: "",
  });

  const context = (overrides: Partial<CredentialSigningContext>): CredentialSigningContext => ({
    authority_id: "cau_1",
    device_id: "local",
    computer_name: "Mac Studio",
    admission: "done",
    active_approvers: 1,
    server_time: 0,
    max_grant_seconds: 28_800,
    this_device: [],
    ...overrides,
  });

  it.each<[string, Partial<CredentialSigningContext>, SetupOffer]>([
    ["nothing is connected", { admission: "never" }, { kind: "connect-first", ownComputer: true }],
    [
      "the first device is the computer itself",
      { admission: "open", active_approvers: 0 },
      { kind: "set-up", confirm: "first" },
    ],
    [
      "the first device is another one",
      { admission: "open", active_approvers: 0, device_id: "macbook" },
      { kind: "set-up", confirm: "computer" },
    ],
    ["a device already approves", {}, { kind: "set-up", confirm: "device" }],
    [
      "every device was removed",
      { active_approvers: 0 },
      { kind: "start-again", ownComputer: true },
    ],
    [
      "every device was removed, seen from another device",
      { active_approvers: 0, device_id: "macbook" },
      { kind: "start-again", ownComputer: false },
    ],
    [
      "the only device is this page at its old address",
      { this_device: [key("http://localhost:2300")] },
      { kind: "start-again", ownComputer: true },
    ],
    [
      "another device approves too",
      { active_approvers: 2, this_device: [key("http://localhost:2300")] },
      { kind: "set-up", confirm: "device" },
    ],
  ])("Should offer the right action when %s", (_case, overrides, offer) => {
    expect(setupOffer(context(overrides), localhost, true)).toEqual(offer);
  });

  it("Should ask for localhost before a key, and name a browser that can't keep one", () => {
    expect(setupOffer(context({}), address, true)).toEqual({
      kind: "wrong-address",
      url: "http://localhost:2323/vault",
    });
    expect(setupOffer(context({}), localhost, false)).toEqual({
      kind: "no-device-key",
      app: false,
    });
    expect(setupOffer(context({}), { ...localhost, kind: "desktop" }, false)).toEqual({
      kind: "no-device-key",
      app: true,
    });
  });
});

describe("credentials API", () => {
  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn());
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("Should read every page of the open requests of a session, in all profiles", async () => {
    const first = credentialRequestFixture({ request_id: "crq_1" });
    const second = credentialRequestFixture({ request_id: "crq_2" });
    const closed = { ...credentialRequestFixture({ request_id: "crq_0" }), status: "denied" };
    vi.mocked(globalThis.fetch)
      .mockResolvedValueOnce(json({ requests: [first], recent: [closed], next_cursor: "next" }))
      .mockResolvedValueOnce(json({ requests: [second], recent: [], next_cursor: "" }));

    const result = await fetchSessionCredentialRequests("local", "sess-1");

    expect(result.requests.map(request => request.request_id)).toEqual(["crq_1", "crq_2"]);
    expect(result.recent.map(request => request.request_id)).toEqual(["crq_0"]);
    const query = new URL(fetchRequest(1).url).searchParams;
    expect(Object.fromEntries(query)).toMatchObject({
      all_profiles: "true",
      cursor: "next",
      session: "sess-1",
      status: "pending",
    });
  });

  it("Should ignore a code that does not belong to the subject", async () => {
    const pending = { ...pendingApproverFixture(), subject: VECTORS.phone.device_subject };
    vi.mocked(globalThis.fetch).mockResolvedValueOnce(
      json({ approvers: [{ ...pending, code: "000000000000" }] })
    );

    const [approver] = await fetchCredentialApprovers("local");

    expect(approver?.code).toBe(VECTORS.phone.code);
  });
});

describe("failures of a decision", () => {
  const failure = (status: number, code?: string) =>
    sentFailure(new CredentialsApiError("Refused", status, code)).kind;

  it("Should separate a refusal from an answer that was lost", () => {
    expect(failure(403, "credential_clock_skew")).toBe("clock");
    expect(failure(403, "credential_approval_invalid")).toBe("mismatch");
    expect(failure(409, "credential_already_resolved")).toBe("resolved");
    expect(failure(403, "credential_approver_missing")).toBe("device");
    expect(failure(429)).toBe("refused");
    expect(failure(502)).toBe("unknown");
    expect(sentFailure(new TypeError("Failed to fetch")).kind).toBe("unknown");
  });

  it("Should know a computer that did not answer", () => {
    expect(computerIsOffline(new TypeError("Failed to fetch"))).toBe(true);
    expect(computerIsOffline(new CredentialsApiError("Offline", 503, "computer_offline"))).toBe(
      true
    );
    expect(computerIsOffline(new CredentialsApiError("Refused", 403))).toBe(false);
  });
});
