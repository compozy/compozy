import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { railSections } from "../heading-slug";
import { ProseH2, ProseH3, ProseLink, ProseTable } from "../prose";

describe("blog prose", () => {
  it("derives stable anchors when compiled blog headings do not pass an id", () => {
    render(
      <>
        <ProseH2>Why agents need a workplace</ProseH2>
        <ProseH3>
          Tools and <code>MCP</code>
        </ProseH3>
      </>
    );

    expect(screen.getByRole("heading", { name: "Why agents need a workplace" }).id).toBe(
      "why-agents-need-a-workplace"
    );
    expect(screen.getByRole("heading", { name: "Tools and MCP" }).id).toBe("tools-and-mcp");
  });

  it("links the section rail to the heading id when the heading has punctuation", () => {
    const title = "Retries & idempotency: what's safe?";
    render(<ProseH2>{title}</ProseH2>);

    const [section] = railSections([{ title }]);
    expect(section?.id).toBe("retries-idempotency-whats-safe");
    expect(screen.getByRole("heading", { name: title }).id).toBe(section?.id);
  });

  it("preserves explicit heading ids from MDX when present", () => {
    render(<ProseH2 id="custom-anchor">Custom Anchor</ProseH2>);

    expect(screen.getByRole("heading", { name: "Custom Anchor" }).id).toBe("custom-anchor");
  });

  it("puts tables in a keyboard-reachable region that scrolls on its own", () => {
    render(
      <ProseTable>
        <tbody>
          <tr>
            <td>cell</td>
          </tr>
        </tbody>
      </ProseTable>
    );

    const region = screen.getByRole("region", { name: "Table" });
    expect(region.getAttribute("tabindex")).toBe("0");
    expect(region.querySelector("table")).not.toBeNull();
  });

  it("canonicalizes internal prose links with trailing slashes while preserving fragments and files", () => {
    render(
      <>
        <ProseLink href="/docs/sessions/permissions#cross-workspace-access" locale="pt-BR">
          Permissions
        </ProseLink>
        <ProseLink href="/download" locale="en">
          Download
        </ProseLink>
        <ProseLink href="/blog-examples/retry-lab/retry_lab.py" locale="pt-BR">
          Script
        </ProseLink>
        <ProseLink href="https://example.com/guide" locale="en">
          External
        </ProseLink>
      </>
    );

    expect(screen.getByRole("link", { name: "Permissions" }).getAttribute("href")).toBe(
      "/pt-BR/docs/sessions/permissions/#cross-workspace-access"
    );
    expect(screen.getByRole("link", { name: "Download" }).getAttribute("href")).toBe("/download/");
    expect(screen.getByRole("link", { name: "Script" }).getAttribute("href")).toBe(
      "/blog-examples/retry-lab/retry_lab.py"
    );
    expect(screen.getByRole("link", { name: "External" }).getAttribute("href")).toBe(
      "https://example.com/guide"
    );
  });
});
