// Suite: docs MDX blocks (UT-008)
// Invariant: the redrawn blocks keep rendering the props content authors pass in MDX.
//   Prose elements write no syntax node to the HTML. Code and tables that are wider than their box
//   take the keyboard focus and have a name.
// Boundary IN: OperatorNote, Callout, RouteList/RouteRow, Workflow/WorkflowStep, and the link, code
//   and table of the docs prose.
// Boundary OUT: page layout and styling; real layout (widths are stubbed).
import { LocaleProvider } from "@compozy/i18n/react";
import { render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { DocsCode, DocsInlineCode, DocsLink, DocsTable } from "../docs-prose";
import { Callout, OperatorNote, RouteList, RouteRow, Workflow, WorkflowStep } from "../mdx-blocks";

describe("docs MDX blocks", () => {
  it("labels an operator note, defaulting to Note", () => {
    render(
      <>
        <OperatorNote>
          <p>Default label body</p>
        </OperatorNote>
        <OperatorNote label="Before you start">
          <p>Custom label body</p>
        </OperatorNote>
      </>
    );

    const [first, second] = screen.getAllByRole("note");
    expect(within(first).getByText("Note")).toBeDefined();
    expect(within(first).getByText("Default label body")).toBeDefined();
    expect(within(second).getByText("Before you start")).toBeDefined();
  });

  it("renders a callout's title and body", () => {
    render(
      <Callout type="warn" title="event_key is required">
        <p>Set it on every trigger.</p>
      </Callout>
    );

    const note = screen.getByRole("note");
    expect(within(note).getByText("event_key is required")).toBeDefined();
    expect(within(note).getByText("Set it on every trigger.")).toBeDefined();
  });

  it("links each route row with its label, title, description and meta", () => {
    render(
      <RouteList>
        <RouteRow
          href="/docs/sessions/lifecycle"
          label="Lifecycle"
          title="Create, activate, stop, and classify sessions"
          description="The state machine."
          meta="State model"
        />
      </RouteList>
    );

    const link = screen.getByRole("link");
    expect(link.getAttribute("href")).toBe("/docs/sessions/lifecycle");
    for (const text of [
      "Lifecycle",
      "Create, activate, stop, and classify sessions",
      "The state machine.",
      "State model",
    ]) {
      expect(within(link).getByText(text)).toBeDefined();
    }
  });

  it("renders workflow steps in order with their titles and bodies", () => {
    render(
      <Workflow>
        <WorkflowStep title="Register the webhook">
          <p>Point the sender at the trigger URL.</p>
        </WorkflowStep>
        <WorkflowStep title="Watch the run">
          <p>Open the session it starts.</p>
        </WorkflowStep>
      </Workflow>
    );

    const list = screen.getByRole("list");
    expect(Array.from(list.children, child => child.tagName)).toEqual(["LI", "LI"]);
    const steps = within(list).getAllByRole("listitem");
    expect(steps.map(step => step.querySelector("p")?.textContent)).toEqual([
      "Register the webhook",
      "Watch the run",
    ]);
    expect(within(steps[0]).getByText("Point the sender at the trigger URL.")).toBeDefined();
  });
});

describe("docs prose", () => {
  afterEach(() => vi.restoreAllMocks());

  it("keeps the syntax node of react-markdown out of the HTML", () => {
    const node = { type: "element", tagName: "a" };
    const { container } = render(
      <>
        <DocsLink node={node} href="https://example.com">
          Example
        </DocsLink>
        <DocsInlineCode node={node} className="language-bash">
          ls
        </DocsInlineCode>
        <DocsTable node={node}>
          <tbody>
            <tr>
              <td>Cell</td>
            </tr>
          </tbody>
        </DocsTable>
      </>
    );
    expect(container.querySelectorAll("a, code, table")).toHaveLength(3);
    expect(container.querySelector("[node]")).toBeNull();
  });

  it("lets the keyboard reach only the code and tables that do not fit", () => {
    const blocks = (
      <LocaleProvider locale="pt-BR">
        <DocsCode code="compozy session list" language="bash" />
        <DocsTable>
          <tbody>
            <tr>
              <td>Cell</td>
            </tr>
          </tbody>
        </DocsTable>
      </LocaleProvider>
    );
    const fits = render(blocks);
    expect(screen.queryAllByRole("region")).toEqual([]);
    fits.unmount();

    vi.spyOn(Element.prototype, "scrollWidth", "get").mockReturnValue(900);
    render(blocks);
    for (const name of ["Código", "Tabela"]) {
      expect(screen.getByRole("region", { name }).tabIndex).toBe(0);
    }
  });
});
