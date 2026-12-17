import { describe, expect, it } from "vitest";

import { blockImageSrc } from "../block-utils";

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
