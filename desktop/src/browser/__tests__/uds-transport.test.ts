import { createHash } from "node:crypto";
import { once } from "node:events";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { Duplex } from "node:stream";
import { describe, expect, it, vi } from "vitest";

import { cookieEncryptionActive, readCookieEncryptionFuse } from "../cookie-encryption";
import { openBrowserTransport, relayStream } from "../uds-transport";

vi.mock("../cookie-encryption", async importOriginal => ({
  ...(await importOriginal<typeof import("../cookie-encryption")>()),
  cookieEncryptionActive: vi.fn(),
}));

function fixture(head = Buffer.alloc(0)) {
  const sent: Buffer[] = [];
  const socket = new Duplex({
    read() {},
    write(data: Buffer, _encoding, done) {
      sent.push(data);
      done();
    },
  });
  return { socket, sent, stream: relayStream(socket, head) };
}

function decodeClientFrame(frame: Buffer): string {
  expect(frame[1]! & 128).toBe(128);
  const marker = frame[1]! & 127;
  const maskStart = marker === 126 ? 4 : marker === 127 ? 10 : 2;
  const mask = frame.subarray(maskStart, maskStart + 4);
  const payload = Buffer.from(frame.subarray(maskStart + 4));
  for (let i = 0; i < payload.length; i++) payload[i] = payload[i]! ^ mask[i & 3]!;
  return payload.toString();
}

describe("local browser relay", () => {
  it("preserves upgrade head bytes and fragmented JSON across a ping", async () => {
    const { socket, stream, sent } = fixture(Buffer.from([0x01]));
    try {
      const data = once(stream, "data");
      socket.push(Buffer.from([1, 123, 0x89, 1, 42, 0x80, 1, 125]));
      const [line] = await data;
      expect(line.toString()).toBe("{}\n");
      expect(sent[0]?.[0]).toBe(0x8a);
      expect(decodeClientFrame(sent[0]!)).toBe("*");
    } finally {
      stream.destroy();
    }
  });

  it.each([5, 126, 65536])("masks a client message of %i bytes", length => {
    const { stream, sent } = fixture();
    try {
      const message = "x".repeat(length);
      stream.write(message);
      expect(sent[0]?.[0]).toBe(0x81);
      expect(decodeClientFrame(sent[0]!)).toBe(message);
    } finally {
      stream.destroy();
    }
  });

  it.each([
    [0x81, 128],
    [0x80, 0],
    [0x09, 0],
    [0x81, 127, 0, 0, 0, 0, 4, 0, 0, 1],
  ])("rejects a malformed or oversized message beginning with %i", async (...bytes) => {
    const { socket, stream } = fixture();
    const error = once(stream, "error");
    socket.push(Buffer.from(bytes));
    await error;
    expect(socket.destroyed).toBe(true);
  });
});

describe("cookie encryption fuse", () => {
  const sentinel = "dL7pKGdnNz796PbbjQWNKmHXBZaB9tsX";
  const chunk = 4 * 1024 * 1024;
  const wire = (fuses: string, version = 1) =>
    Buffer.concat([
      Buffer.from(sentinel),
      Buffer.from([version, fuses.length]),
      Buffer.from(fuses),
    ]);

  async function read(...parts: Buffer[]) {
    const home = await mkdtemp(join(tmpdir(), "cy-fuse-"));
    try {
      const binary = join(home, "Electron Framework");
      await writeFile(binary, Buffer.concat(parts));
      return await readCookieEncryptionFuse(binary);
    } finally {
      await rm(home, { recursive: true, force: true });
    }
  }

  it.each<[string, Buffer[], boolean]>([
    ["on", [wire("010011011")], true],
    ["off", [wire("000011011")], false],
    ["removed", [wire("0r0011011")], false],
    ["on in one architecture only", [wire("010011011"), wire("000011011")], false],
    ["in a layout that this app does not know", [wire("010011011", 2)], false],
  ])("reads a fuse that is %s", async (_name, wires, expected) => {
    const padding = Buffer.alloc(512);
    await expect(read(...wires.flatMap(item => [padding, item]), padding)).resolves.toBe(expected);
  });

  it.each([1, 20, sentinel.length, sentinel.length + 3])(
    "finds a wire with %i bytes before the end of a read",
    async before => {
      await expect(read(Buffer.alloc(chunk - before), wire("010011011"))).resolves.toBe(true);
    }
  );

  it("rejects a binary without a complete wire", async () => {
    await expect(read(Buffer.alloc(64))).rejects.toThrow("no fuse wire");
    await expect(read(Buffer.from(sentinel))).rejects.toThrow("no fuse wire");
  });
});

it.skipIf(process.platform === "win32").each([
  [
    "uses a custom socket",
    async (): Promise<boolean> => true,
    ["cookie-encryption"],
    "custom.sock",
  ],
  [
    "encrypts its cookie store",
    async (): Promise<boolean> => true,
    ["cookie-encryption"],
    undefined,
  ],
  ["does not encrypt its cookie store", async (): Promise<boolean> => false, [], undefined],
  [
    "cannot read its fuses",
    async (): Promise<boolean> => {
      throw new Error("unreadable");
    },
    [],
    undefined,
  ],
] as const)(
  "exchanges one local ticket and verifies the WebSocket upgrade for an app that %s",
  async (_name, encryption, facts, custom) => {
    vi.mocked(cookieEncryptionActive).mockImplementation(encryption);
    const home = await mkdtemp(join(tmpdir(), "cy-uds-"));
    const paths: string[] = [];
    const peers = new Set<Duplex>();
    let posted = "";
    let declared: unknown;
    let relay: Duplex | undefined;
    const server = createServer((req, res) => {
      paths.push(req.method + " " + req.url);
      req.setEncoding("utf8");
      req.on("data", (chunk: string) => {
        posted += chunk;
      });
      req.once("end", () => {
        declared = req.headers["compozy-desktop-capabilities"];
        res.end(
          JSON.stringify({
            ticket: "rtkt-fixture",
            protected_origins: ["https://host.invalid"],
            capabilities: ["input_activity", "page_open", "future_message"],
          })
        );
      });
    });
    server.on("upgrade", (req, socket) => {
      peers.add(socket);
      socket.once("error", () => socket.destroy());
      paths.push(req.method + " " + req.url);
      const accept = createHash("sha1")
        .update(String(req.headers["sec-websocket-key"]) + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11")
        .digest("base64");
      socket.write(
        "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " +
          accept +
          "\r\n\r\n"
      );
      socket.write(Buffer.from([0x81, 2, 123, 125]));
    });
    try {
      vi.stubEnv("COMPOZY_HOME", home);
      const socket = join(home, custom ?? "daemon.sock");
      if (custom) await writeFile(join(home, "daemon.json"), JSON.stringify({ socket }));
      server.listen(socket);
      await once(server, "listening");
      const connection = await openBrowserTransport(42, AbortSignal.timeout(3000));
      relay = connection.stream;
      const [data] = await once(relay, "data");
      expect(data.toString()).toBe("{}\n");
      expect(JSON.parse(posted)).toEqual({
        desktop_client_id: expect.any(String),
        product_wc_id: 42,
      });
      expect(paths).toEqual([
        "POST /api/browser/desktop-relay/ticket",
        "GET /api/browser/desktop-relay?ticket=rtkt-fixture",
      ]);
      expect(connection.origins).toEqual(["https://host.invalid"]);
      expect(String(declared).split(/,\s*/u)).toEqual([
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
        ...facts,
      ]);
      expect(connection.capabilities).toEqual(["input_activity", "page_open"]);
    } finally {
      vi.unstubAllEnvs();
      relay?.destroy();
      for (const peer of peers) peer.destroy();
      server.closeAllConnections();
      if (server.listening) await new Promise<void>(resolve => server.close(() => resolve()));
      await rm(home, { recursive: true, force: true });
    }
  }
);
