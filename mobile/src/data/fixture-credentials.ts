import { encodeBase64Url } from "compozy-bridge/src/approval-key";
import { encodeUtf8 } from "compozy-bridge/src/wire";

import { ComputerApiError } from "./api-error";
import type {
  CredentialComputer,
  CredentialGrant,
  CredentialRequest,
  CredentialsApi,
  PendingDevice,
  PhoneApproval,
} from "./credentials";
import { fixtureComputersByStatus, fixtureSession } from "./fixtures";

const DAY_MS = 24 * 60 * 60_000;
const SETUP_MS = 10 * 60_000;

const { computer: studio } = fixtureComputersByStatus.online;

export const fixtureCredentialComputer: CredentialComputer = {
  id: studio.id,
  name: studio.name,
  online: true,
  supported: true,
};

export const fixtureApprovingPhone: PhoneApproval = {
  admission: "done",
  activeApprovers: 1,
  key: "active",
  waiting: null,
};

type Decider = NonNullable<CredentialRequest["decided_by"]>;

/** A denial on the computer. It has no approval key, so it has no name. */
export const fixtureOperator: Decider = {
  kind: "operator",
  key_id: "",
  device_id: "local",
  name: "",
};

/** A denial from this phone. A denial has no signature, so it names the device but no key. */
export const fixturePhoneDenial: Decider = {
  kind: "operator",
  key_id: "",
  device_id: fixtureSession.deviceId,
  name: "Maya's iPhone",
};

const awsField = {
  vault_id: "vlt_agents",
  item_id: "itm_aws",
  section_id: "",
  field_id: "otp",
  vault: "Agents",
  item: "AWS Production",
  label: "one-time password",
  kind: "one_time_code",
  bind: { stdin: true },
};

const command = {
  kind: "command",
  command: "./scripts/aws-login.sh",
  args: ["--profile", "production"],
  cwd: "/Users/maya/Dev/infra",
  env: { AWS_REGION: "us-east-1" },
  visible: false,
};

/** The members that a request can change. The names are the ones of the signed subject. */
export interface SubjectFixture {
  agent?: string;
  requested_by?: string;
  computer?: string;
  profile?: { id: string; name: string };
  workspace?: { id: string; name: string };
  session?: { id: string; name: string };
  fields?: object[];
  use?: object;
  purpose?: string;
  asked_seconds?: number;
  v?: number;
}

/** A pending request with a complete subject, as a computer sends it. */
export function credentialRequest(
  id: string,
  subject: SubjectFixture = {},
  { at = Date.now(), ...patch }: Partial<CredentialRequest> & { at?: number } = {}
): CredentialRequest {
  const requestId = `crq_${id}`;
  const signed = {
    v: 1,
    type: "request",
    authority_id: "cau_studio",
    request_id: requestId,
    computer: studio.name,
    profile: { id: "prf_default", name: "default" },
    workspace: { id: "ws_infra", name: "infra" },
    session: { id: "sess_deploy", name: "Deploy the API" },
    agent: "claude-code",
    fields: [awsField],
    use: command,
    purpose: "Log in to AWS for the deploy",
    asked_seconds: 0,
    created_at: Math.floor(at / 1000),
    expires_at: Math.floor((at + DAY_MS) / 1000),
    ...subject,
  };
  return {
    request_id: requestId,
    session_id: signed.session.id,
    parent_session_id: "",
    workspace_id: signed.workspace.id,
    profile: signed.profile.name,
    agent: signed.agent,
    status: "pending",
    reason: "",
    created_at: new Date(at).toISOString(),
    expires_at: new Date(at + DAY_MS).toISOString(),
    decided_at: null,
    decided_by: null,
    grant: null,
    offered_seconds: [3_600, 14_400, 28_800],
    subject: encodeBase64Url(encodeUtf8(JSON.stringify(signed))),
    ...patch,
  };
}

/** A hidden prompt that a subagent of the same session waits on. */
export function promptRequest(at = Date.now()): CredentialRequest {
  return credentialRequest(
    "sudo",
    {
      agent: "reviewer",
      session: { id: "sess_review", name: "Review the deploy" },
      fields: [
        {
          ...awsField,
          item_id: "itm_mac",
          item: "Studio login",
          field_id: "password",
          label: "password",
          kind: "concealed",
          bind: { prompt: true },
        },
      ],
      use: {
        kind: "prompt",
        terminal_id: "term-0123456789ab",
        program: "sudo",
        excerpt: "[sudo] password for maya:",
      },
      purpose: "Install the build tools",
      asked_seconds: 14_400,
    },
    { at, parent_session_id: "sess_deploy" }
  );
}

export function credentialGrant(
  request: CredentialRequest,
  scope: "once" | "session" = "once",
  { at = Date.now(), seconds = 0 }: { at?: number; seconds?: number } = {}
): CredentialGrant {
  const { request_id, session_id, profile } = request;
  return {
    grant_id: request_id.replace("crq_", "cgr_"),
    request_id,
    session_id,
    profile,
    scope,
    state: "active",
    fields: [{ item: "AWS Production", label: "one-time password", kind: "one_time_code" }],
    uses: 0,
    created_at: new Date(at).toISOString(),
    expires_at: new Date(at + (seconds > 0 ? seconds * 1000 : SETUP_MS)).toISOString(),
  };
}

export interface FixtureCredentialsOptions {
  computers?: readonly CredentialComputer[];
  /** Requests of the first computer. */
  requests?: readonly CredentialRequest[];
  phone?: PhoneApproval;
  devices?: readonly PendingDevice[];
  /** Who sends each denial. This phone by default. */
  deniedBy?: Decider;
  latencyMs?: number;
}

const delay = (ms: number) => new Promise<void>(resolve => setTimeout(resolve, ms));

/** In-memory approvals. A decision ends its request and tells the watchers, as a computer does. */
export function createFixtureCredentials({
  computers = [fixtureCredentialComputer],
  requests: first = [],
  phone: firstPhone = fixtureApprovingPhone,
  devices: firstDevices = [],
  deniedBy = fixturePhoneDenial,
  latencyMs = 600,
}: FixtureCredentialsOptions = {}): CredentialsApi {
  const watchers = new Set<(computerId: string) => void>();
  const requests = new Map(first.map(request => [request.request_id, request]));
  const signed = new Map<string, { scope: string; seconds: number }>();
  let phone = firstPhone;
  let devices = [...firstDevices];

  const changed = (computerId: string) => {
    for (const watcher of watchers) watcher(computerId);
  };
  function find(requestId: string): CredentialRequest {
    const request = requests.get(requestId);
    if (!request) {
      throw new ComputerApiError({ status: 404, code: "credential_not_found" });
    }
    return request;
  }
  async function decide(
    computerId: string,
    requestId: string,
    patch: (request: CredentialRequest) => Partial<CredentialRequest>
  ): Promise<CredentialRequest> {
    await delay(latencyMs);
    const request = find(requestId);
    const next: CredentialRequest = {
      ...request,
      decided_at: new Date().toISOString(),
      decided_by: {
        kind: "approver",
        key_id: "cak_phone",
        device_id: fixtureSession.deviceId,
        name: "Maya's iPhone",
      },
      ...patch(request),
    };
    requests.set(requestId, next);
    changed(computerId);
    return next;
  }
  const inFirst = (computerId: string) => computerId === computers[0]?.id;

  return {
    computers: () => [...computers],
    watch(onChange) {
      watchers.add(onChange);
      return () => void watchers.delete(onChange);
    },
    async requests(computerId) {
      await delay(latencyMs);
      const all = inFirst(computerId) ? [...requests.values()] : [];
      return {
        requests: all.filter(({ status }) => status === "pending"),
        recent: all.filter(({ status }) => status !== "pending"),
      };
    },
    async request(_computerId, requestId) {
      await delay(latencyMs);
      return find(requestId);
    },
    async sign(_computerId, { subjectId, scope, seconds }) {
      await delay(latencyMs);
      signed.set(subjectId, { scope, seconds });
      return "fixture-proof";
    },
    approve: (computerId, requestId) =>
      decide(computerId, requestId, request => {
        const { scope, seconds } = signed.get(requestId) ?? { scope: "once", seconds: 0 };
        const kind = scope === "session" ? "session" : "once";
        return { status: "approved", grant: credentialGrant(request, kind, { seconds }) };
      }),
    deny: (computerId, requestId) =>
      decide(computerId, requestId, () => ({ status: "denied", decided_by: deniedBy })),
    async grants(computerId) {
      await delay(latencyMs);
      if (!inFirst(computerId)) return [];
      return [...requests.values()].flatMap(({ grant }) =>
        grant?.state === "active" ? [grant] : []
      );
    },
    async revoke(computerId, grantId) {
      await delay(latencyMs);
      for (const request of requests.values()) {
        const { grant } = request;
        if (grant?.grant_id !== grantId) continue;
        requests.set(request.request_id, { ...request, grant: { ...grant, state: "revoked" } });
      }
      changed(computerId);
    },
    async pendingDevices(computerId) {
      await delay(latencyMs);
      return inFirst(computerId) ? devices : [];
    },
    async confirmDevice(_computerId, { keyId }) {
      await delay(latencyMs);
      devices = devices.filter(device => device.keyId !== keyId);
    },
    async refuseDevice(_computerId, keyId) {
      await delay(latencyMs);
      devices = devices.filter(device => device.keyId !== keyId);
    },
    async phone() {
      await delay(latencyMs);
      return phone;
    },
    async setUp() {
      await delay(latencyMs);
      const waiting = { code: "K7QM2XRT9BHD", expiresAt: Date.now() + SETUP_MS };
      phone = { ...phone, key: "waiting", waiting };
    },
    async turnOff() {
      await delay(latencyMs);
      phone = { ...phone, key: "missing", waiting: null, activeApprovers: 0 };
    },
  };
}
