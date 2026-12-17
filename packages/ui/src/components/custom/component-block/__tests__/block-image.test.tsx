import { fireEvent, render } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { BlockImage } from "../block-image";

describe("BlockImage", () => {
  it("loads through the same-origin proxy first", () => {
    const { container } = render(<BlockImage alt="chart" src="https://cdn.example/chart.png" />);
    const img = container.querySelector("img");
    expect(img?.getAttribute("src")).toBe(
      `/api/image-proxy?url=${encodeURIComponent("https://cdn.example/chart.png")}`
    );
  });

  it("falls back to the direct URL once when the proxy fails", () => {
    const { container } = render(<BlockImage alt="chart" src="https://cdn.example/chart.png" />);
    const img = container.querySelector("img");
    expect(img).not.toBeNull();
    fireEvent.error(img!);
    expect(img!.getAttribute("src")).toBe("https://cdn.example/chart.png");
  });

  it("stays on the direct URL and does not loop when it also errors", () => {
    const { container } = render(<BlockImage src="https://cdn.example/chart.png" />);
    const img = container.querySelector("img");
    fireEvent.error(img!);
    fireEvent.error(img!);
    expect(img!.getAttribute("src")).toBe("https://cdn.example/chart.png");
  });
});
