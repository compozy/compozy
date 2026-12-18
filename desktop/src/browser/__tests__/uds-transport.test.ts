import { once } from "node:events";
import { Duplex } from "node:stream";
import { describe, expect, it } from "vitest";

import { relayStream } from "../uds-transport";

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
