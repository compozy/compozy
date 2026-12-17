import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { Avatar, AvatarFallback } from "../../../avatar";
import { BlockAvatarImage, BlockImage } from "../block-image";

describe("BlockImage", () => {
  it("loads through the same-origin proxy first", () => {
    const { container } = render(<BlockImage alt="chart" src="https://cdn.example/chart.png" />);
    const img = container.querySelector("img");
    expect(img?.getAttribute("src")).toBe(
      `/api/image-proxy?url=${encodeURIComponent("https://cdn.example/chart.png")}`
    );
    // Credentials mode is fixed from the first render so the fallback never changes it mid-update.
    expect(img?.getAttribute("crossorigin")).toBe("anonymous");
  });

  it("falls back to the direct URL once when the proxy fails", () => {
    const { container } = render(<BlockImage alt="chart" src="https://cdn.example/chart.png" />);
    const img = container.querySelector("img");
    expect(img).not.toBeNull();
    fireEvent.error(img!);
    expect(img!.getAttribute("src")).toBe("https://cdn.example/chart.png");
    expect(img!.getAttribute("crossorigin")).toBe("anonymous");
  });

  it("stays on the direct URL and does not loop when it also errors", () => {
    const { container } = render(<BlockImage src="https://cdn.example/chart.png" />);
    const img = container.querySelector("img");
    fireEvent.error(img!);
    fireEvent.error(img!);
    expect(img!.getAttribute("src")).toBe("https://cdn.example/chart.png");
  });
});

describe("BlockAvatarImage", () => {
  it("retries the direct URL through loading status when the proxy preload errors", async () => {
    const OriginalImage = window.Image;
    const statuses: string[] = [];

    class AdaptiveImageMock {
      onload: null | (() => void) = null;
      onerror: null | (() => void) = null;
      complete = false;
      naturalWidth = 0;
      private srcValue = "";

      get src(): string {
        return this.srcValue;
      }

      set src(value: string) {
        this.srcValue = value;
        this.complete = true;
        if (value.includes("/api/image-proxy")) {
          queueMicrotask(() => this.onerror?.());
        } else {
          this.naturalWidth = 64;
          queueMicrotask(() => this.onload?.());
        }
      }
    }

    window.Image = AdaptiveImageMock as unknown as typeof Image;
    const onLoadingStatusChange = vi.fn((status: string) => statuses.push(status));

    try {
      render(
        <Avatar>
          <BlockAvatarImage
            alt="me"
            src="https://cdn.example/me.png"
            onLoadingStatusChange={onLoadingStatusChange}
          />
          <AvatarFallback>ME</AvatarFallback>
        </Avatar>
      );

      const img = await waitFor(() => screen.getByRole("img", { name: "me" }));
      await waitFor(() => expect(img.getAttribute("src")).toBe("https://cdn.example/me.png"));
      expect(img.getAttribute("crossorigin")).toBe("anonymous");
      expect(statuses).toContain("error");
      expect(statuses).toContain("loaded");
      expect(onLoadingStatusChange).toHaveBeenCalled();
    } finally {
      window.Image = OriginalImage;
    }
  });
});
