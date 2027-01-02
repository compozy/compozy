import { decodeUtf8 } from "compozy-bridge/src/wire";

/** Where the value of one field goes. */
export type FieldTarget = { kind: "env"; name: string } | { kind: "stdin" } | { kind: "prompt" };

export type FieldKind = "text" | "concealed" | "one_time_code";

export interface SubjectField {
  vaultId: string;
  itemId: string;
  sectionId: string;
  fieldId: string;
  vault: string;
  item: string;
  label: string;
  kind: FieldKind;
  target: FieldTarget;
}

export type SubjectUse =
  | {
      kind: "command";
      command: string;
      args: string[];
      cwd: string;
      env: { name: string; value: string }[];
    }
  | { kind: "prompt"; terminalId: string; program: string; excerpt: string };

/** Everything that a person approves. The computer runs only these values. */
export interface RequestSubject {
  requestId: string;
  computer: string;
  profile: string;
  project: string;
  session: { id: string; name: string };
  agent: string;
  /** The operator asked, and not the agent. An unknown marker counts as the agent. */
  askedByOperator: boolean;
  fields: SubjectField[];
  use: SubjectUse;
  purpose: string;
  /** Zero when the agent asked for one use. */
  askedSeconds: number;
}

export interface DeviceSubject {
  keyId: string;
  name: string;
  keyThumbprint: string;
  /** Time in ms. */
  expiresAt: number;
}

type Json = Record<string, unknown>;

/** Stops the read of a subject that this version of the app does not know in full. */
class UnknownSubject extends Error {}

function object(value: unknown): Json {
  if (typeof value !== "object" || value === null || Array.isArray(value))
    throw new UnknownSubject();
  return value as Json;
}

function text(value: unknown): string {
  if (typeof value !== "string") throw new UnknownSubject();
  return value;
}

function whole(value: unknown): number {
  if (typeof value !== "number" || !Number.isSafeInteger(value)) throw new UnknownSubject();
  return value;
}

function list(value: unknown): unknown[] {
  if (!Array.isArray(value)) throw new UnknownSubject();
  return value;
}

function read<T>(bytes: Uint8Array, type: string, parse: (subject: Json) => T): T | null {
  try {
    const subject = object(JSON.parse(decodeUtf8(bytes)));
    if (subject.v !== 1 || subject.type !== type) return null;
    return parse(subject);
  } catch {
    return null;
  }
}

function fieldKind(value: unknown): FieldKind {
  if (value === "text" || value === "concealed" || value === "one_time_code") return value;
  throw new UnknownSubject();
}

function fieldTarget(value: unknown): FieldTarget {
  const bind = object(value);
  if (Object.keys(bind).length !== 1) throw new UnknownSubject();
  if (bind.env !== undefined) return { kind: "env", name: text(bind.env) };
  if (bind.stdin === true) return { kind: "stdin" };
  if (bind.prompt === true) return { kind: "prompt" };
  throw new UnknownSubject();
}

function subjectField(value: unknown): SubjectField {
  const field = object(value);
  return {
    vaultId: text(field.vault_id),
    itemId: text(field.item_id),
    sectionId: text(field.section_id),
    fieldId: text(field.field_id),
    vault: text(field.vault),
    item: text(field.item),
    label: text(field.label),
    kind: fieldKind(field.kind),
    target: fieldTarget(field.bind),
  };
}

function subjectUse(value: unknown): SubjectUse {
  const use = object(value);
  if (use.kind === "command") {
    return {
      kind: "command",
      command: text(use.command),
      args: list(use.args).map(text),
      cwd: text(use.cwd),
      env: Object.entries(object(use.env)).map(([name, entry]) => ({ name, value: text(entry) })),
    };
  }
  if (use.kind === "prompt") {
    return {
      kind: "prompt",
      terminalId: text(use.terminal_id),
      program: text(use.program),
      excerpt: text(use.excerpt),
    };
  }
  throw new UnknownSubject();
}

/**
 * Reads the bytes of a request. Null when this version of the app cannot show every part: nobody may
 * approve a request that the card shows only in part.
 */
export function parseRequestSubject(bytes: Uint8Array): RequestSubject | null {
  return read(bytes, "request", subject => {
    const session = object(subject.session);
    const fields = list(subject.fields).map(subjectField);
    if (fields.length === 0) throw new UnknownSubject();
    return {
      requestId: text(subject.request_id),
      computer: text(subject.computer),
      profile: text(object(subject.profile).name),
      project: text(object(subject.workspace).name),
      session: { id: text(session.id), name: text(session.name) },
      agent: text(subject.agent),
      askedByOperator: subject.requested_by === "operator",
      fields,
      use: subjectUse(subject.use),
      purpose: text(subject.purpose),
      askedSeconds: whole(subject.asked_seconds),
    };
  });
}

/** Reads the bytes of a setup that waits for its confirmation. */
export function parseDeviceSubject(bytes: Uint8Array): DeviceSubject | null {
  return read(bytes, "device", subject => ({
    keyId: text(subject.key_id),
    name: text(subject.name),
    keyThumbprint: text(subject.key_thumbprint),
    expiresAt: whole(subject.expires_at) * 1000,
  }));
}
