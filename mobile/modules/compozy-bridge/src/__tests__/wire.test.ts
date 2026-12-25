import {
  BridgeError,
  computerResponse,
  dataUriResponse,
  decodeBase64,
  decodeBase64Text,
  decodeBridgeResponse,
  encodeBase64,
  encodeBridgeRequest,
  encodeMultipart,
  toBridgeError,
  toResponse,
} from "../wire";

describe("bridge wire codec", () => {
  test("base64 round-trips binary bodies", () => {
    const bytes = new Uint8Array([0, 1, 2, 250, 251, 252, 253, 254, 255]);
    expect(decodeBase64(encodeBase64(bytes))).toEqual(bytes);
    expect(encodeBase64(new TextEncoder().encode("hi"))).toBe("aGk=");
    // More bytes than one call of String.fromCharCode takes.
    const long = Uint8Array.from({ length: 100_000 }, (_, index) => index % 256);
    expect(decodeBase64(encodeBase64(long))).toEqual(long);
  });

  test("accepts line breaks, missing or misplaced padding, and a spare character", () => {
    const bytes = new Uint8Array([104, 105]);
    for (const text of ["aGk=", "aG\r\nk=", "aGk", "aG=k", "aGk==="]) {
      expect(decodeBase64(text)).toEqual(bytes);
    }
    expect(decodeBase64("aGkhY")).toEqual(new Uint8Array([104, 105, 33]));
    expect(decodeBase64("")).toEqual(new Uint8Array());
    expect(decodeBase64Text("aG=k")).toBe("hi");
  });

  test("refuses a body that is not base64", () => {
    for (const text of ["aG*k", "aGk-", "aGk_", "ação"]) {
      for (const decode of [decodeBase64, decodeBase64Text]) {
        expect(() => decode(text)).toThrow(
          expect.objectContaining({ name: "BridgeError", code: "invalid_response" })
        );
      }
    }
  });

  test("decodes the same text as one UTF-8 decoder over the whole body", () => {
    const encoder = new TextEncoder();
    const bodies = [
      // Each offset puts a character of 2, 3, or 4 bytes across a group of base64.
      ...["", "a", "ab"].map(start => encoder.encode(`${start}é—日本🚀é ok 🚀`)),
      encoder.encode("\uFEFFfirst \uFEFFsecond"),
      // A character that is cut before ASCII or at the end, and bytes that start no character.
      new Uint8Array([0x61, 0xf0, 0x9f, 0x9a, 0x62, 0xc3, 0x28, 0x80, 0xff, 0x63, 0xe2, 0x80]),
    ];
    for (const bytes of bodies) {
      expect(decodeBase64Text(encodeBase64(bytes))).toBe(new TextDecoder().decode(bytes));
    }
  });

  test("encodes a client request as the mobilebridge request JSON", async () => {
    const wire = await encodeBridgeRequest(
      "https://computer.compozy.invalid/api/sessions?limit=50",
      {
        method: "post",
        headers: { "Content-Type": "application/json" },
        body: '{"text":"continue"}',
      }
    );
    expect(wire).toEqual({
      method: "POST",
      path: "/api/sessions?limit=50",
      headers: { "content-type": "application/json" },
      body: encodeBase64(new TextEncoder().encode('{"text":"continue"}')),
    });
  });

  test("keeps the method, headers, and body of a Request input", async () => {
    const request = new Request("https://computer.compozy.invalid/api/sessions/s1/prompt", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: '{"message":"continue"}',
    });
    expect(await encodeBridgeRequest(request, undefined)).toMatchObject({
      method: "POST",
      path: "/api/sessions/s1/prompt",
      body: encodeBase64(new TextEncoder().encode('{"message":"continue"}')),
    });
  });

  test("decodes a non-2xx computer response as a normal result", () => {
    const body = encodeBase64(
      new TextEncoder().encode('{"code":"operation_not_allowed_for_device_kind"}')
    );
    const response = decodeBridgeResponse(
      JSON.stringify({ status: 403, headers: { "content-type": "application/json" }, body })
    );
    expect(response.status).toBe(403);
    expect(new TextDecoder().decode(decodeBase64(response.body))).toContain(
      "operation_not_allowed_for_device_kind"
    );
  });

  test("gives a text body to Response as decoded text and a binary body as bytes", async () => {
    const received: unknown[] = [];
    const original = globalThis.Response;
    // React Native decodes a byte body as Latin-1, so the argument itself is the contract here.
    globalThis.Response = class extends original {
      constructor(body?: BodyInit | null, init?: ResponseInit) {
        received.push(body);
        super(body, init);
      }
    };
    try {
      const text = encodeBase64(new TextEncoder().encode('{"title":"Correção — ok"}'));
      const json = { "Content-Type": "application/json; charset=utf-8" };
      computerResponse({ status: 200, headers: json, body: text });
      const image = new Uint8Array([0xff, 0xd8]);
      const jpeg = { "content-type": "image/jpeg" };
      computerResponse({ status: 200, headers: jpeg, body: encodeBase64(image) });
      expect(received).toEqual(['{"title":"Correção — ok"}', image]);
    } finally {
      globalThis.Response = original;
    }
    expect(toResponse(204, {}, "").body).toBeNull();
  });

  test("gives an image as a data URI and keeps the text of a refusal", async () => {
    const image = { status: 200, headers: { "Content-Type": "image/png; q=1" }, body: "/9j/4A==" };
    await expect(dataUriResponse(image).text()).resolves.toBe("data:image/png;base64,/9j/4A==");
    await expect(dataUriResponse({ ...image, headers: {} }).text()).resolves.toBe(
      "data:image/jpeg;base64,/9j/4A=="
    );

    const refusal = dataUriResponse({
      status: 404,
      headers: { "Content-Type": "application/json" },
      body: encodeBase64(new TextEncoder().encode('{"code":"not_found"}')),
    });
    expect(refusal.status).toBe(404);
    await expect(refusal.json()).resolves.toEqual({ code: "not_found" });
  });

  test("maps native and Go errors to stable codes", () => {
    expect(toBridgeError(new Error("tls_pin_mismatch: root certificate changed"))).toMatchObject({
      code: "tls_pin_mismatch",
      message: "root certificate changed",
    });
    expect(
      toBridgeError(Object.assign(new Error("Waiting."), { code: "device_pending_approval" }))
    ).toMatchObject({
      code: "device_pending_approval",
    });
    // Expo wraps the native exception text and keeps its code.
    const wrapped = new Error(
      "Calling the 'connectComputer' function has failed\n→ Caused by: The computer is offline."
    );
    expect(toBridgeError(Object.assign(wrapped, { code: "computer_offline" }))).toMatchObject({
      code: "computer_offline",
      message: "The computer is offline.",
    });
    expect(toBridgeError("boom")).toBeInstanceOf(BridgeError);
    expect(toBridgeError("boom").code).toBe("bridge_failed");
  });

  test("builds a multipart body for image uploads", () => {
    const { body, contentType } = encodeMultipart(
      [
        {
          name: "file",
          filename: "photo.jpg",
          contentType: "image/jpeg",
          value: new Uint8Array([0xff, 0xd8]),
        },
      ],
      "b1"
    );
    expect(contentType).toBe("multipart/form-data; boundary=b1");
    const text = new TextDecoder("latin1").decode(body);
    expect(text).toContain('Content-Disposition: form-data; name="file"; filename="photo.jpg"');
    expect(text.endsWith("--b1--\r\n")).toBe(true);
  });
});
