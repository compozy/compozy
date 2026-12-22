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

/** `String.fromCharCode` takes its characters as arguments, and their number has a limit. */
const BINARY_BLOCK = 0x8000;

const BASE64_TEXT = /^[A-Za-z0-9+/]*$/;

// `atob` and `btoa` are native in Hermes. A loop over each character in JavaScript holds the
// thread of the app for a time that the user can see on a transcript page.

export function encodeBase64(bytes: Uint8Array): string {
  let binary = "";
  for (let start = 0; start < bytes.length; start += BINARY_BLOCK) {
    binary += String.fromCharCode(...bytes.subarray(start, start + BINARY_BLOCK));
  }
  return btoa(binary);
}

/** The bytes of base64 text as a string with one character for each byte. */
function decodeBinary(text: string): string {
  try {
    return atob(text);
  } catch {
    // `atob` also refuses misplaced padding and one spare character. They hold no data.
    const clean = text.replace(/[\s=]/g, "");
    if (!BASE64_TEXT.test(clean))
      throw new BridgeError("invalid_response", "The response body is not base64.");
    return atob(clean.length % 4 === 1 ? clean.slice(0, -1) : clean);
  }
}

function binaryToBytes(binary: string): Uint8Array<ArrayBuffer> {
  const bytes = new Uint8Array(binary.length);
  for (let index = 0; index < binary.length; index += 1) bytes[index] = binary.charCodeAt(index);
  return bytes;
}

export function decodeBase64(text: string): Uint8Array<ArrayBuffer> {
  return binaryToBytes(decodeBinary(text));
}

/**
 * Reads base64 of UTF-8 text. ASCII needs no work after `atob`. Each other character is a run of
 * bytes above 0x7F, and such a run holds whole characters, so only the runs go through the decoder.
 */
export function decodeBase64Text(text: string): string {
  const decoder = new TextDecoder("utf-8", { ignoreBOM: true });
  const decoded = decodeBinary(text).replace(/[\x80-\xff]+/g, run =>
    decoder.decode(binaryToBytes(run))
  );
  return decoded.startsWith("\uFEFF") ? decoded.slice(1) : decoded;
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

/** The `fetch` response for a body that is ready to read. */
export function toResponse(
  status: number,
  headers: WireHeaders,
  body: Uint8Array<ArrayBuffer> | string
): Response {
  return new Response(NULL_BODY_STATUSES.has(status) ? null : body, { status, headers });
}

/**
 * Builds the `fetch` response of a computer. React Native reads the text of a byte body as Latin-1,
 * which breaks every character outside ASCII. So a text body goes in as a string that is already
 * decoded.
 */
export function computerResponse({ status, headers, body }: BridgeResponseWire): Response {
  const type = new Headers(headers).get("content-type") ?? "";
  const decode = TEXT_CONTENT.test(type) ? decodeBase64Text : decodeBase64;
  return toResponse(status, headers, decode(body));
}

/**
 * As `computerResponse`, but the text of a good answer is its body as a `data:` URI. The body is
 * already base64, so an image needs no decoding. A refusal keeps its own text.
 */
export function dataUriResponse(wire: BridgeResponseWire): Response {
  const { status, headers, body } = wire;
  if (status < 200 || status > 299) return computerResponse(wire);
  const type = new Headers(headers).get("content-type")?.split(";", 1)[0] || "image/jpeg";
  return toResponse(status, {}, `data:${type};base64,${body}`);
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
