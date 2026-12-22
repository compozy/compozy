// Pure codecs between fetch-shaped values and the native bridge wire format.
//
// Computer requests use the mobilebridge JSON shape from sdk/mobilebridge:
//   request  = {"method","path","headers": {name: value},"body": base64 | null}
//   response = {"status","headers": {name: "v1, v2"},"body": base64}
// Cloud requests use UTF-8 text bodies (the cloud speaks JSON only).

export const BRIDGE_BASE_URL = "https://computer.compozy.invalid";

/** A stable error from native code or Go. `code` is a snake_case identifier. */
export class BridgeError extends Error {
  readonly code: string;

  constructor(code: string, message: string) {
    super(message);
    this.name = "BridgeError";
    this.code = code;
  }
}

/** Expo puts its own text before the native message: "Calling the 'x' function has failed\n→ Caused by: …". */
const CAUSE_MARKER = "Caused by: ";

const CODE_PATTERN = /^([a-z][a-z0-9_]*):\s?(.*)$/s;

/** Maps a native rejection (Expo CodedError or "<code>: <message>") to a BridgeError. */
export function toBridgeError(cause: unknown): BridgeError {
  if (cause instanceof BridgeError) return cause;
  const record = (cause ?? {}) as { code?: unknown; message?: unknown };
  const raw = typeof record.message === "string" ? record.message : String(cause);
  const marker = raw.lastIndexOf(CAUSE_MARKER);
  const message = marker < 0 ? raw : raw.slice(marker + CAUSE_MARKER.length);
  const [, code, text = ""] = CODE_PATTERN.exec(message) ?? [];
  if (typeof record.code === "string" && /^[a-z][a-z0-9_]*$/.test(record.code)) {
    return new BridgeError(record.code, code ? text : message);
  }
  if (code) return new BridgeError(code, text);
  return new BridgeError("bridge_failed", message);
}

const BASE64 = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
const BASE64_INDEX = new Map([...BASE64].map((char, index) => [char, index]));

export function encodeBase64(bytes: Uint8Array): string {
  let out = "";
  for (let i = 0; i < bytes.length; i += 3) {
    const [a = 0, b = 0, c = 0] = bytes.subarray(i, i + 3);
    const triple = (a << 16) | (b << 8) | c;
    out += BASE64.charAt((triple >> 18) & 63) + BASE64.charAt((triple >> 12) & 63);
    out += i + 1 < bytes.length ? BASE64.charAt((triple >> 6) & 63) : "=";
    out += i + 2 < bytes.length ? BASE64.charAt(triple & 63) : "=";
  }
  return out;
}

export function decodeBase64(text: string): Uint8Array<ArrayBuffer> {
  const clean = text.replace(/[\s=]/g, "");
  const out = new Uint8Array(Math.floor((clean.length * 3) / 4));
  let buffer = 0;
  let bits = 0;
  let index = 0;
  for (const char of clean) {
    const value = BASE64_INDEX.get(char);
    if (value === undefined)
      throw new BridgeError("invalid_response", "The response body is not base64.");
    buffer = (buffer << 6) | value;
    bits += 6;
    if (bits >= 8) {
      bits -= 8;
      out[index++] = (buffer >> bits) & 0xff;
    }
  }
  return out.subarray(0, index);
}

export function encodeUtf8(text: string): Uint8Array {
  return new TextEncoder().encode(text);
}

export function decodeUtf8(bytes: Uint8Array): string {
  return new TextDecoder().decode(bytes);
}

export interface WireHeaders {
  [name: string]: string;
}

export function headersToWire(headers: HeadersInit | undefined): WireHeaders {
  const out: WireHeaders = {};
  new Headers(headers).forEach((value, name) => {
    out[name.toLowerCase()] = value;
  });
  return out;
}

/** Reads a fetch body into bytes. FormData and streams are not supported: use `encodeMultipart`. */
export function bodyToBytes(body: BodyInit | null | undefined): Uint8Array | null {
  if (body === null || body === undefined) return null;
  if (typeof body === "string") return encodeUtf8(body);
  if (body instanceof Uint8Array) return body;
  if (body instanceof ArrayBuffer) return new Uint8Array(body);
  if (ArrayBuffer.isView(body))
    return new Uint8Array(body.buffer, body.byteOffset, body.byteLength);
  if (body instanceof URLSearchParams) return encodeUtf8(body.toString());
  throw new BridgeError(
    "invalid_request",
    "This body type cannot cross the bridge. Pass a string, bytes, or an encodeMultipart() result."
  );
}

/** Resolves a fetch target into the computer path ("/api/…" plus query). */
export function targetPath(input: string | URL | Request): string {
  const raw = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
  const url = new URL(raw, BRIDGE_BASE_URL);
  return `${url.pathname}${url.search}`;
}

export interface BridgeRequestWire {
  method: string;
  path: string;
  headers: WireHeaders;
  body: string | null;
}

const TEXT_CONTENT = /^text\/|[/+](json|xml|javascript)\b|x-www-form-urlencoded/i;

/** Reads the body of a `Request` input. `init.body` replaces it, as in `fetch`. */
async function requestBytes(request: Request): Promise<Uint8Array | null> {
  if (request.method === "GET" || request.method === "HEAD") return null;
  const type = request.headers.get("content-type") ?? "";
  // React Native cannot read a text body with arrayBuffer().
  const bytes = TEXT_CONTENT.test(type)
    ? encodeUtf8(await request.clone().text())
    : new Uint8Array(await request.clone().arrayBuffer());
  return bytes.length === 0 ? null : bytes;
}

export async function encodeBridgeRequest(
  input: string | URL | Request,
  init: RequestInit | undefined
): Promise<BridgeRequestWire> {
  const request = typeof Request !== "undefined" && input instanceof Request ? input : null;
  const method = (init?.method ?? request?.method ?? "GET").toUpperCase();
  const headers = headersToWire(init?.headers ?? request?.headers);
  const bytes = bodyToBytes(init?.body) ?? (request ? await requestBytes(request) : null);
  return {
    method,
    path: targetPath(input),
    headers,
    body: bytes === null ? null : encodeBase64(bytes),
  };
}

export interface BridgeResponseWire {
  status: number;
  headers: WireHeaders;
  body: string;
}

export function decodeBridgeResponse(json: string): BridgeResponseWire {
  let parsed: unknown;
  try {
    parsed = JSON.parse(json);
  } catch {
    throw new BridgeError("invalid_response", "The computer response is not valid JSON.");
  }
  const value = parsed as Partial<BridgeResponseWire>;
  if (
    typeof value.status !== "number" ||
    typeof value.headers !== "object" ||
    value.headers === null
  ) {
    throw new BridgeError(
      "invalid_response",
      "The computer response is missing its status or headers."
    );
  }
  return {
    status: value.status,
    headers: value.headers,
    body: typeof value.body === "string" ? value.body : "",
  };
}

const NULL_BODY_STATUSES = new Set([101, 103, 204, 205, 304]);

/**
 * Builds the `fetch` response. React Native reads the text of a byte body as Latin-1, which breaks
 * every character outside ASCII. So a text body goes in as a string that is already decoded.
 */
export function toResponse(
  status: number,
  headers: WireHeaders,
  body: Uint8Array<ArrayBuffer> | string
): Response {
  const init: ResponseInit = { status, headers };
  if (NULL_BODY_STATUSES.has(status)) return new Response(null, init);
  if (typeof body === "string") return new Response(body, init);
  const type = new Headers(headers).get("content-type") ?? "";
  return new Response(TEXT_CONTENT.test(type) ? decodeUtf8(body) : body, init);
}

export interface MultipartPart {
  name: string;
  value: string | Uint8Array;
  filename?: string;
  contentType?: string;
}

/** Builds a multipart/form-data body as bytes, for attachment uploads through `bridgeFetch`. */
export function encodeMultipart(
  parts: MultipartPart[],
  boundary = `compozy-${Date.now().toString(36)}${Math.random().toString(36).slice(2)}`
): { body: Uint8Array; contentType: string } {
  const chunks: Uint8Array[] = [];
  for (const part of parts) {
    let head = `--${boundary}\r\nContent-Disposition: form-data; name="${escapeQuoted(part.name)}"`;
    if (part.filename !== undefined) head += `; filename="${escapeQuoted(part.filename)}"`;
    head += "\r\n";
    if (part.contentType) head += `Content-Type: ${part.contentType}\r\n`;
    chunks.push(encodeUtf8(`${head}\r\n`));
    chunks.push(typeof part.value === "string" ? encodeUtf8(part.value) : part.value);
    chunks.push(encodeUtf8("\r\n"));
  }
  chunks.push(encodeUtf8(`--${boundary}--\r\n`));
  const size = chunks.reduce((total, chunk) => total + chunk.length, 0);
  const body = new Uint8Array(size);
  let offset = 0;
  for (const chunk of chunks) {
    body.set(chunk, offset);
    offset += chunk.length;
  }
  return { body, contentType: `multipart/form-data; boundary=${boundary}` };
}

function escapeQuoted(value: string): string {
  return value.replace(/["\\\r\n]/g, char => `%${char.charCodeAt(0).toString(16).toUpperCase()}`);
}
