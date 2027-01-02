import { createHash, randomBytes, randomUUID } from "node:crypto";
import { readFile } from "node:fs/promises";
import { request } from "node:http";
import { isAbsolute, join } from "node:path";
import { Duplex } from "node:stream";

import { resolveDesktopPaths } from "../home";
import { cookieEncryptionActive } from "./cookie-encryption";

/** Identifies this app process to the daemon relay. */
export const desktopClientID = randomUUID();
const route = "/api/browser/desktop-relay";
const limit = 64 * 1024 * 1024;
const handshakeTimeout = 5000;
const webSocketGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11";

/** The optional relay messages that this app implements. Each side uses those of both lists. */
const desktopCapabilities = [
  "input_activity",
  "dependent_window",
  "page_open",
  "gesture",
  "audio_state",
  "input_lease",
  "page_dialogs",
  "http_auth",
  "hook_workspaces",
  "page_position",
  "certificate_trust",
  "cookie_checkpoint",
  "chrome_files",
  "dia_files",
] as const;
export type DesktopCapability = (typeof desktopCapabilities)[number];
/** A fact about this build, not a message. The daemon stores imported logins here only with it. */
const cookieEncryption = "cookie-encryption";

interface RelayTicket {
  ticket: string;
  capabilities: DesktopCapability[];
  protected_origins?: string[];
}

function invalidTransport(): Error {
  // Socket errors can contain the request path, including its one-use ticket.
  return new Error("The local browser relay is unavailable.");
}

function parseTicket(raw: string): RelayTicket {
  const value: unknown = JSON.parse(raw);
  if (
    !value ||
    typeof value !== "object" ||
    !("ticket" in value) ||
    typeof value.ticket !== "string" ||
    !/^rtkt-[a-zA-Z0-9_-]{1,512}$/u.test(value.ticket)
  )
    throw invalidTransport();
  // A daemon without the list predates the optional messages.
  const declared: unknown[] =
    "capabilities" in value && Array.isArray(value.capabilities) ? value.capabilities : [];
  const capabilities = desktopCapabilities.filter(name => declared.includes(name));
  if (!("protected_origins" in value)) return { ticket: value.ticket, capabilities };
  const origins = value.protected_origins;
  if (
    !Array.isArray(origins) ||
    !origins.every(
      item => typeof item === "string" && ["http:", "https:"].includes(new URL(item).protocol)
    )
  )
    throw invalidTransport();
  return { ticket: value.ticket, capabilities, protected_origins: origins };
}

function mint(
  socketPath: string,
  product: number,
  capabilities: readonly string[],
  signal: AbortSignal,
  endpoint = route
): Promise<RelayTicket> {
  return new Promise((resolve, reject) => {
    const data = JSON.stringify({ desktop_client_id: desktopClientID, product_wc_id: product });
    const req = request({
      socketPath,
      method: "POST",
      path: endpoint + "/ticket",
      agent: false,
      signal,
      headers: {
        "Content-Type": "application/json",
        "Content-Length": Buffer.byteLength(data),
        "Compozy-Desktop-Capabilities": capabilities.join(","),
      },
    });
    const fail = () => {
      req.destroy();
      reject(invalidTransport());
    };
    req.once("error", fail);
    req.once("response", response => {
      response.once("error", fail);
      if (response.statusCode !== 200 && response.statusCode !== 201) return fail();
      let body = "";
      response.setEncoding("utf8");
      response.on("data", (chunk: string) => {
        body += chunk;
        if (body.length > 64 * 1024) fail();
      });
      response.once("end", () => {
        try {
          resolve(parseTicket(body));
        } catch {
          fail();
        }
      });
    });
    req.end(data);
  });
}

// RFC 6455 clients mask all frames, including pong and close.
function clientFrame(opcode: number, payload: Buffer): Buffer {
  const length = payload.length;
  const extended = length < 126 ? 0 : length <= 65535 ? 2 : 8;
  const frame = Buffer.allocUnsafe(length + 6 + extended);
  frame[0] = 0x80 | opcode;
  frame[1] = 0x80 | (extended === 0 ? length : extended === 2 ? 126 : 127);
  if (extended === 2) frame.writeUInt16BE(length, 2);
  if (extended === 8) frame.writeBigUInt64BE(BigInt(length), 2);
  const mask = randomBytes(4);
  mask.copy(frame, 2 + extended);
  for (let i = 0; i < length; i++) frame[6 + extended + i] = payload[i]! ^ mask[i & 3]!;
  return frame;
}

interface Header {
  final: boolean;
  opcode: number;
  size: number;
  extended: number;
}

// The desktop has no third-party WebSocket runtime. A local Upgrade preserves
// the Unix socket boundary and passes complete text messages to the NDJSON reader.
export function relayStream(socket: Duplex, head: Buffer): Duplex {
  let header: Header | undefined;
  let fragmented = false;
  let size = 0;
  let paused = false;
  const fragments: Buffer[] = [];
  const stream = new Duplex({
    read() {
      paused = false;
      consume();
    },
    write(data: Buffer, _encoding, callback) {
      if (data.length > limit) return callback(invalidTransport());
      socket.write(clientFrame(1, data), callback);
    },
    destroy(error, callback) {
      socket.destroy();
      callback(error);
    },
  });

  function accept(frame: Header, payload: Buffer): boolean {
    if (frame.opcode === 8) {
      if (payload.length === 1) throw invalidTransport();
      paused = true;
      socket.end(clientFrame(8, payload));
      stream.push(null);
      return false;
    }
    if (frame.opcode === 9) {
      if (socket.writableLength > limit) throw invalidTransport();
      socket.write(clientFrame(10, payload));
      return true;
    }
    if (frame.opcode === 10) return true;
    if (frame.opcode !== (fragmented ? 0 : 1)) throw invalidTransport();
    fragmented = !frame.final;
    fragments.push(payload);
    size += payload.length;
    if (fragments.length > 65536) throw invalidTransport();
    if (fragmented) return true;
    const message = Buffer.concat(fragments, size);
    fragments.length = 0;
    size = 0;
    if (!message.length) throw invalidTransport();
    paused = !stream.push(
      message.at(-1) === 10 ? message : Buffer.concat([message, Buffer.from("\n")])
    );
    return !paused;
  }

  function consume(): void {
    try {
      while (!stream.destroyed && !paused) {
        if (!header) {
          const prefix: Buffer | null = socket.read(2);
          if (!prefix) return;
          const flags = prefix[0]!;
          const length = prefix[1]!;
          if (flags & 0x70 || length & 0x80) throw invalidTransport();
          header = {
            final: !!(flags & 0x80),
            opcode: flags & 15,
            size: length,
            extended: length === 126 ? 2 : length === 127 ? 8 : 0,
          };
        }
        if (header.extended) {
          const extra: Buffer | null = socket.read(header.extended);
          if (!extra) return;
          const length =
            header.extended === 2 ? extra.readUInt16BE() : Number(extra.readBigUInt64BE());
          if (length < (header.extended === 2 ? 126 : 65536)) throw invalidTransport();
          header.size = length;
          header.extended = 0;
        }
        if (header.opcode >= 8 ? !header.final || header.size > 125 : header.size + size > limit) {
          throw invalidTransport();
        }
        const payload: Buffer | null = header.size ? socket.read(header.size) : Buffer.alloc(0);
        if (!payload) return;
        const frame = header;
        header = undefined;
        if (!accept(frame, payload)) return;
      }
    } catch {
      stream.destroy(invalidTransport());
    }
  }

  // An upgrade may include a malformed first frame before the relay subscribes.
  stream.once("error", () => socket.destroy());
  if (head.length) socket.unshift(head);
  socket.on("readable", consume);
  socket.once("error", () => stream.destroy(invalidTransport()));
  socket.once("close", () => stream.destroy());
  socket.once("end", () => stream.push(null));
  return stream;
}

function upgrade(
  socketPath: string,
  ticket: string,
  signal: AbortSignal,
  endpoint = route
): Promise<Duplex> {
  return new Promise((resolve, reject) => {
    const key = randomBytes(16).toString("base64");
    const accept = createHash("sha1")
      .update(key + webSocketGUID)
      .digest("base64");
    const req = request({
      socketPath,
      method: "GET",
      agent: false,
      path: endpoint + "?ticket=" + encodeURIComponent(ticket),
      headers: {
        Connection: "Upgrade",
        Upgrade: "websocket",
        "Sec-WebSocket-Version": "13",
        "Sec-WebSocket-Key": key,
      },
    });
    function fail() {
      signal.removeEventListener("abort", fail);
      req.destroy();
      reject(invalidTransport());
    }
    req.once("error", fail);
    req.once("response", response => {
      response.destroy();
      fail();
    });
    req.once("upgrade", (response, socket, head) => {
      signal.removeEventListener("abort", fail);
      if (
        signal.aborted ||
        response.statusCode !== 101 ||
        response.headers.upgrade?.toLowerCase() !== "websocket" ||
        response.headers["sec-websocket-accept"] !== accept ||
        response.headers["sec-websocket-extensions"] ||
        response.headers["sec-websocket-protocol"]
      ) {
        socket.destroy();
        return fail();
      }
      resolve(relayStream(socket, head));
    });
    if (signal.aborted) return fail();
    signal.addEventListener("abort", fail, { once: true });
    req.end();
  });
}

// Read the discovery record again after a restart. Older daemons omit the socket.
async function daemonSocket(home: string, signal: AbortSignal): Promise<string> {
  const fallback = join(home, "daemon.sock");
  try {
    const raw = await readFile(join(home, "daemon.json"), { encoding: "utf8", signal });
    const info: unknown = JSON.parse(raw);
    if (!info || typeof info !== "object") throw invalidTransport();
    if (!("socket" in info)) return fallback;
    if (typeof info.socket !== "string" || !isAbsolute(info.socket) || info.socket.includes("\0"))
      throw invalidTransport();
    return info.socket;
  } catch (error) {
    if (error instanceof Error && "code" in error && error.code === "ENOENT") return fallback;
    throw invalidTransport();
  }
}

export async function openBrowserTransport(product: number, closed: AbortSignal) {
  // An unreadable binary proves nothing, so the app reports no encryption. Startup logs the error.
  const encrypted = await cookieEncryptionActive().catch(() => false);
  const capabilities = encrypted ? [...desktopCapabilities, cookieEncryption] : desktopCapabilities;
  const signal = AbortSignal.any([closed, AbortSignal.timeout(handshakeTimeout)]);
  const socketPath = await daemonSocket(resolveDesktopPaths().home, signal);
  const result = await mint(socketPath, product, capabilities, signal);
  const stream = await upgrade(socketPath, result.ticket, signal);
  return {
    stream,
    origins: result.protected_origins ?? [],
    capabilities: result.capabilities,
  };
}

export async function openNativeAppTransport(product: number, closed: AbortSignal) {
  const endpoint = "/api/native-apps/desktop-relay";
  const signal = AbortSignal.any([closed, AbortSignal.timeout(handshakeTimeout)]);
  const socketPath = await daemonSocket(resolveDesktopPaths().home, signal);
  const result = await mint(socketPath, product, [], signal, endpoint);
  return upgrade(socketPath, result.ticket, signal, endpoint);
}
