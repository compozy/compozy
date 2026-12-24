import { createHash } from "node:crypto";
import { once } from "node:events";
import { mkdtemp, rm } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { Duplex } from "node:stream";
import { describe, expect, it, vi } from "vitest";

import { openBrowserTransport, relayStream } from "../uds-transport";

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

it.skipIf(process.platform === "win32")(
  "exchanges one local ticket and verifies the WebSocket upgrade",
  async () => {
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
      server.listen(join(home, "daemon.sock"));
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
