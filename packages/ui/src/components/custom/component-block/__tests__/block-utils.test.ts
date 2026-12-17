import { describe, expect, it } from "vitest";

import { blockImageSrc, isHttpsUrl } from "../block-utils";

describe("blockImageSrc", () => {
  it("points an https image at the same-origin daemon proxy and encodes the target", () => {
    expect(blockImageSrc("https://cdn.example/chart.png?x=1&y=2")).toBe(
      `/api/image-proxy?url=${encodeURIComponent("https://cdn.example/chart.png?x=1&y=2")}`
    );
  });

  it("encodes punctuation so the target survives the query string", () => {
    const raw = "https://host.test/a b(c).png";
    const src = blockImageSrc(raw);
    expect(src.startsWith("/api/image-proxy?url=")).toBe(true);
    expect(new URL(src, "http://localhost").searchParams.get("url")).toBe(raw);
  });
});

describe("isHttpsUrl", () => {
  it("accepts well-formed https URLs including paired surrogate emoji", () => {
    expect(isHttpsUrl("https://cdn.example/a.png")).toBe(true);
    expect(isHttpsUrl("https://cdn.example/a-😀.png")).toBe(true);
  });

  it("rejects strings with an unpaired surrogate that would make encodeURIComponent throw", () => {
    expect(isHttpsUrl("https://cdn.example/\uD800.png")).toBe(false);
    expect(isHttpsUrl("https://cdn.example/\uDC00.png")).toBe(false);
    // A high surrogate at the very end yields NaN from charCodeAt(index + 1).
    expect(isHttpsUrl("https://cdn.example/end-\uD800")).toBe(false);
  });

  it("rejects non-https and malformed values", () => {
    expect(isHttpsUrl("http://cdn.example/a.png")).toBe(false);
    expect(isHttpsUrl("not-a-url")).toBe(false);
    expect(isHttpsUrl(null)).toBe(false);
    expect(isHttpsUrl("")).toBe(false);
  });
});
