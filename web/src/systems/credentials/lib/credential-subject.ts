import { z } from "zod";

import { base64UrlToBytes } from "@/lib/base64url";

const bindSchema = z.union([
  z.object({ env: z.string().min(1) }),
  z.object({ stdin: z.literal(true) }),
  z.object({ prompt: z.literal(true) }),
]);

const fieldSchema = z.object({
  vault_id: z.string(),
  item_id: z.string(),
  section_id: z.string(),
  field_id: z.string(),
  vault: z.string(),
  item: z.string(),
  label: z.string(),
  kind: z.enum(["text", "concealed", "one_time_code"]),
  bind: bindSchema,
});

const credentialUseSchema = z.discriminatedUnion("kind", [
  z.object({
    kind: z.literal("command"),
    command: z.string(),
    args: z.array(z.string()),
    cwd: z.string(),
    env: z.record(z.string(), z.string()),
    visible: z.boolean(),
  }),
  z.object({
    kind: z.literal("prompt"),
    terminal_id: z.string(),
    input_request_id: z.string(),
    program: z.string(),
    excerpt: z.string(),
  }),
]);

const named = z.object({ id: z.string(), name: z.string() });

const requestSubjectSchema = z.object({
  v: z.literal(1),
  type: z.literal("request"),
  authority_id: z.string(),
  request_id: z.string(),
  computer: z.string(),
  profile: named,
  workspace: named,
  session: named,
  agent: z.string(),
  /** Present when the operator asked. An agent request has no marker, and an unknown one is ignored. */
  requested_by: z.literal("operator").optional().catch(undefined),
  fields: z.array(fieldSchema).min(1),
  use: credentialUseSchema,
  purpose: z.string(),
  asked_seconds: z.number(),
  created_at: z.number(),
  expires_at: z.number(),
});

const deviceSubjectSchema = z.object({
  v: z.literal(1),
  type: z.literal("device"),
  authority_id: z.string(),
  key_id: z.string(),
  device_id: z.string(),
  device_kind: z.enum(["mobile", "desktop", "browser"]),
  name: z.string(),
  key_thumbprint: z.string(),
  created_at: z.number(),
  expires_at: z.number(),
});

export type CredentialRequestSubject = z.infer<typeof requestSubjectSchema>;
export type CredentialSubjectField = CredentialRequestSubject["fields"][number];
export type CredentialDeviceSubject = z.infer<typeof deviceSubjectSchema>;

/** A subject together with the exact bytes that it was read from. A signature covers these bytes. */
export interface DecodedSubject<Value> {
  bytes: Uint8Array<ArrayBuffer>;
  value: Value;
}

function decodeSubject<Value>(
  encoded: string | undefined,
  schema: z.ZodType<Value>
): DecodedSubject<Value> | null {
  if (!encoded) return null;
  try {
    const bytes = base64UrlToBytes(encoded);
    const text = new TextDecoder("utf-8", { fatal: true }).decode(bytes);
    const parsed = schema.safeParse(JSON.parse(text));
    return parsed.success ? { bytes, value: parsed.data } : null;
  } catch {
    return null;
  }
}

/** Null when this version cannot show the whole request. The page then offers no approval. */
export function decodeRequestSubject(encoded: string | undefined) {
  return decodeSubject(encoded, requestSubjectSchema);
}

export function decodeDeviceSubject(encoded: string | undefined) {
  return decodeSubject(encoded, deviceSubjectSchema);
}
