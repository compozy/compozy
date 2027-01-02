import { bytesToBase64Url } from "@/lib/base64url";

import type { CredentialDeviceSubject, CredentialRequestSubject } from "../lib/credential-subject";
import type {
  CredentialApprover,
  CredentialGrant,
  CredentialRequest,
  CredentialSigningContext,
  CredentialSigningKey,
  CredentialSourceState,
  CredentialUse,
} from "../types";

const HOUR_MS = 3_600_000;

function encodeSubject(value: unknown): string {
  return bytesToBase64Url(new TextEncoder().encode(JSON.stringify(value)));
}

const inHours = (hours: number) => new Date(Date.now() + hours * HOUR_MS).toISOString();

/** The one-time code of an AWS login, which a command reads from its input. */
export function requestSubjectFixture(
  overrides: Partial<CredentialRequestSubject> = {}
): CredentialRequestSubject {
  return {
    v: 1,
    type: "request",
    authority_id: "cau_studio",
    request_id: "crq_aws",
    computer: "Mac Studio",
    profile: { id: "default", name: "default" },
    workspace: { id: "ws-infra", name: "infra" },
    session: { id: "sess-infra", name: "Deploy infra" },
    agent: "Deployer",
    fields: [
      {
        vault_id: "vault-agents",
        item_id: "item-aws",
        section_id: "",
        field_id: "code",
        vault: "Agents",
        item: "AWS Production",
        label: "one-time password",
        kind: "one_time_code",
        bind: { stdin: true },
      },
    ],
    use: {
      kind: "command",
      command: "./scripts/aws-login.sh",
      args: [],
      cwd: "~/Dev/infra",
      env: {},
      visible: false,
    },
    purpose: "Log in to AWS for the deploy",
    asked_seconds: 0,
    created_at: Math.floor(Date.now() / 1000),
    expires_at: Math.floor(Date.now() / 1000) + 24 * 3600,
    ...overrides,
  };
}

/** An open request. Its subject is the encoded text of what the request asks for. */
export function credentialRequestFixture(
  overrides: Partial<CredentialRequest> = {},
  subject: Partial<CredentialRequestSubject> = {}
): CredentialRequest {
  const value = requestSubjectFixture({
    ...(overrides.request_id ? { request_id: overrides.request_id } : {}),
    ...subject,
  });
  return {
    request_id: value.request_id,
    session_id: value.session.id,
    parent_session_id: "",
    workspace_id: value.workspace.id,
    profile: value.profile.name,
    agent: value.agent,
    status: "pending",
    reason: "",
    created_at: new Date().toISOString(),
    expires_at: inHours(23.5),
    decided_at: "",
    decided_by: null,
    subject: encodeSubject(value),
    offered_seconds: [0, 3600, 14_400, 28_800],
    grant: null,
    ...overrides,
  };
}

/** Two fields of one item, asked for by a subagent of the same session. */
export function databaseRequestFixture(
  subject: Partial<CredentialRequestSubject> = {}
): CredentialRequest {
  const field = {
    vault_id: "vault-agents",
    item_id: "item-db",
    section_id: "",
    vault: "Agents",
    item: "Prod DB",
  };
  return credentialRequestFixture(
    { request_id: "crq_db", session_id: "sess-reviewer", parent_session_id: "sess-infra" },
    {
      agent: "Reviewer",
      session: { id: "sess-reviewer", name: "Review the schema" },
      fields: [
        { ...field, field_id: "user", label: "username", kind: "text", bind: { env: "PGUSER" } },
        {
          ...field,
          field_id: "password",
          label: "password",
          kind: "concealed",
          bind: { env: "PGPASSWORD" },
        },
      ],
      use: {
        kind: "command",
        command: "psql",
        args: ["-c", "select count(*) from orders"],
        cwd: "~/Dev/infra",
        env: { PGHOST: "db.example.com" },
        visible: false,
      },
      purpose: "Compare the schema with the migration",
      asked_seconds: 14_400,
      ...subject,
    }
  );
}

/** The same request after a decision, as the daemon reports it. */
export function closedCredentialRequest(
  request: CredentialRequest,
  overrides: Partial<CredentialRequest> = {}
): CredentialRequest {
  const { subject: _subject, offered_seconds: _offered, ...closed } = request;
  const now = new Date().toISOString();
  return {
    ...closed,
    status: "approved",
    decided_at: now,
    decided_by: {
      kind: "approver",
      key_id: "cak_phone",
      device_id: "phone",
      name: "Iris's iPhone",
    },
    grant: {
      grant_id: "cgr_1",
      request_id: request.request_id,
      session_id: request.session_id,
      profile: request.profile,
      scope: "once",
      state: "active",
      fields: [],
      uses: 0,
      created_at: now,
      expires_at: inHours(1),
    },
    ...overrides,
  };
}

/** The key of the page that the tests and the stories open. */
export function pageKeyFixture(
  overrides: Partial<CredentialSigningKey> = {}
): CredentialSigningKey {
  return {
    key_id: "cak_page",
    kind: "browser",
    origin: window.location.origin,
    rp_id: "localhost",
    state: "active",
    credential_id: "AQEBAQEBAQEBAQEBAQEBAQ",
    ...overrides,
  };
}

export function signingContextFixture(
  overrides: Partial<CredentialSigningContext> = {}
): CredentialSigningContext {
  return {
    authority_id: "cau_studio",
    device_id: "local",
    computer_name: "Mac Studio",
    admission: "done",
    active_approvers: 1,
    server_time: Math.floor(Date.now() / 1000),
    max_grant_seconds: 28_800,
    this_device: [pageKeyFixture()],
    ...overrides,
  };
}

/** A device that waits for the comparison of its code. */
export function pendingApproverFixture(
  overrides: Partial<CredentialApprover> = {},
  name = "MacBook Pro"
): CredentialApprover {
  const keyId = overrides.key_id ?? "cak_macbook";
  const subject: CredentialDeviceSubject = {
    v: 1,
    type: "device",
    authority_id: "cau_studio",
    key_id: keyId,
    device_id: "macbook",
    device_kind: "desktop",
    name,
    key_thumbprint: "thumbprint",
    created_at: Math.floor(Date.now() / 1000),
    expires_at: Math.floor(Date.now() / 1000) + 600,
  };
  return {
    key_id: keyId,
    device_id: subject.device_id,
    name,
    kind: subject.device_kind,
    state: "pending",
    this_device: false,
    code: "K7QM2XRT9BHD",
    subject: encodeSubject(subject),
    created_at: new Date().toISOString(),
    expires_at: inHours(1 / 6),
    confirmed_at: "",
    last_used_at: "",
    ...overrides,
  };
}

export function activeApproverFixture(
  overrides: Partial<CredentialApprover> = {}
): CredentialApprover {
  const now = new Date().toISOString();
  return {
    key_id: "cak_phone",
    device_id: "phone",
    name: "Iris's iPhone",
    kind: "mobile",
    state: "active",
    this_device: false,
    created_at: now,
    confirmed_at: now,
    last_used_at: "",
    confirmed_by: "cak_page",
    ...overrides,
  };
}

export function credentialSourceFixture(
  overrides: Partial<NonNullable<CredentialSourceState["source"]>> = {}
): CredentialSourceState {
  return {
    source: {
      revision: "1",
      kind: "1password",
      vaults: [{ id: "vault-agents", name: "Agents", items: 6 }],
      connected_at: inHours(-48),
      checked_at: inHours(-1.5),
      last_read_at: inHours(-1.5),
      last_error_code: "",
      ...overrides,
    },
    admission: "done",
    active_approvers: 1,
  };
}

/** What a session can still use: the login of the production database, for some hours. */
export function credentialGrantFixture(overrides: Partial<CredentialGrant> = {}): CredentialGrant {
  return {
    grant_id: "cgr_db",
    request_id: "crq_db",
    session_id: "sess-infra",
    profile: "default",
    scope: "session",
    state: "active",
    fields: [
      { item: "Prod DB", label: "username", kind: "text" },
      { item: "Prod DB", label: "password", kind: "concealed" },
    ],
    uses: 3,
    created_at: inHours(-1),
    expires_at: inHours(3.5),
    ...overrides,
  };
}

/** One use in the history. The destination has the text that the daemon records. */
export function credentialUseFixture(overrides: Partial<CredentialUse> = {}): CredentialUse {
  return {
    use_id: "cus_aws",
    grant_id: "cgr_aws",
    session_id: "sess-infra",
    fields: [{ item: "AWS Production", label: "one-time password", kind: "one_time_code" }],
    destination: JSON.stringify({
      kind: "command",
      command: "./scripts/aws-login.sh",
      args: ["--account", "prod east"],
      cwd: "~/Dev/infra",
      env: {},
      visible: false,
    }),
    approved_by: {
      kind: "approver",
      key_id: "cak_phone",
      device_id: "phone",
      name: "Iris's iPhone",
    },
    result: "delivered",
    error_code: "",
    used_at: inHours(-2),
    ...overrides,
  };
}
