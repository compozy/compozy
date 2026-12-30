import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { Entrance, WordsIn } from "@/components/site/motion";
import { SiteMotionProvider } from "@/components/site/motion-provider";
import { Camera, Plate, ProductWindow } from "@/components/site/primitives-client";

const siteDir = resolve(dirname(fileURLToPath(import.meta.url)), "../../..");
const siteShellCSS = readFileSync(resolve(siteDir, "app/styles/site-shell.css"), "utf8");
const globalCSS = readFileSync(resolve(siteDir, "app/global.css"), "utf8");
const motionProviderSource = readFileSync(
  resolve(siteDir, "components/site/motion-provider.tsx"),
  "utf8"
);

afterEach(() => cleanup());

describe("Core Web Vitals motion and image primitives", () => {
  it("preloads priority captures with high fetchPriority without leaking preload onto img", () => {
    render(
      <SiteMotionProvider>
        <Camera src="/images/landing/s-hero-away.jpg" alt="Hero capture" load="priority" />
      </SiteMotionProvider>
    );

    const img = screen.getByRole("img", { name: "Hero capture" });
    expect(img.getAttribute("fetchpriority")).toBe("high");
    expect(img.getAttribute("loading")).toBeNull();
    expect(img.getAttribute("preload")).toBeNull();
  });

  it("keeps non-priority captures lazy or eager without high fetchPriority", () => {
    const { rerender } = render(
      <SiteMotionProvider>
        <Camera src="/images/landing/board.jpg" alt="Board capture" />
      </SiteMotionProvider>
    );

    const lazyImg = screen.getByRole("img", { name: "Board capture" });
    expect(lazyImg.getAttribute("loading")).toBe("lazy");
    expect(lazyImg.getAttribute("fetchpriority")).toBeNull();

    rerender(
      <SiteMotionProvider>
        <Camera src="/images/landing/board.jpg" alt="Board capture" load="eager" />
      </SiteMotionProvider>
    );

    const eagerImg = screen.getByRole("img", { name: "Board capture" });
    expect(eagerImg.getAttribute("loading")).toBe("eager");
    expect(eagerImg.getAttribute("fetchpriority")).toBeNull();
  });

  it("renders static ProductWindow and Plate wrappers cleanly without motion styles", () => {
    const { container } = render(
      <SiteMotionProvider>
        <ProductWindow>
          <span>Window body</span>
        </ProductWindow>
        <Plate src="/images/landing/plate-hero.jpg" />
      </SiteMotionProvider>
    );

    expect(screen.getByText("Window body")).toBeDefined();
    const plate = container.querySelector('[aria-hidden="true"]');
    expect(plate?.tagName).toBe("DIV");
    expect(plate?.getAttribute("style")).toBeNull();
    const plateImg = plate?.querySelector("img");
    expect(plateImg?.getAttribute("loading")).toBe("lazy");
  });

  it("renders Entrance and WordsIn without blur custom properties or inline opacity:0", () => {
    const { container } = render(
      <>
        <Entrance delay={0.1} blur={8}>
          <p>Lead paragraph</p>
        </Entrance>
        <h1>
          <WordsIn text="The autonomous control plane" delay={0.1} />
        </h1>
      </>
    );

    const styled = Array.from(container.querySelectorAll("[style]"));
    expect(styled.length).toBeGreaterThan(0);
    for (const element of styled) {
      const style = element.getAttribute("style") ?? "";
      expect(style).not.toContain("--site-enter-blur");
      expect(style).not.toMatch(/opacity:\s*0(?![.\d])/);
    }
  });

  it("uses domAnimation instead of domMax in SiteMotionProvider", () => {
    expect(motionProviderSource).toContain("domAnimation");
    expect(motionProviderSource).not.toContain("domMax");
  });

  it("keeps site-enter LCP-safe, defines site-float, and scopes optimizeLegibility", () => {
    const enterKeyframes = siteShellCSS.slice(
      siteShellCSS.indexOf("@keyframes site-enter"),
      siteShellCSS.indexOf(".site-enter {")
    );
    expect(enterKeyframes).not.toMatch(/opacity:\s*0\s*;/);
    expect(enterKeyframes).not.toContain("filter:");
    expect(siteShellCSS).toContain("@keyframes site-float");
    expect(siteShellCSS).toContain(".site-float {");
    expect(siteShellCSS).toMatch(/\.site-enter,\s*\.site-float\s*\{\s*animation:\s*none;/);

    const bodyBlock = globalCSS.slice(globalCSS.indexOf("body {"), globalCSS.indexOf("h1,"));
    expect(bodyBlock).not.toContain("optimizeLegibility");
    expect(globalCSS).toMatch(/h1,\s*h2\s*\{\s*text-rendering:\s*optimizeLegibility;/);
  });
});
