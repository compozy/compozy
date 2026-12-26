// Suite: command palette view renderers
// Invariant: list, detail, form, grid, and program degradation share one live stack
// chrome while each body keeps its own focus, validation, sanitization, and activation contract.
// Boundary IN: renderer components and the shared view shell.
// Boundary OUT: TanStack domain fetches, daemon patch transport, and browser E2E stack teardown.

import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, onTestFinished, vi } from "vitest";
import { Blocks } from "@compozy/ui/icons";

import { Command, CommandList, UIProvider } from "@compozy/ui";

import { TASK_STATUS_TONE } from "@/lib/status-tone";

import { contentForEnvelope } from "../../hooks/use-cmd-palette-declarative-view";
import type { OsPaletteDomainRow as DomainRow } from "../../hooks/use-os-palette-domain-search";
import type {
  CmdPaletteViewAction,
  CmdPaletteViewDetail,
  CmdPaletteViewForm,
  CmdPaletteViewGrid,
  CmdPaletteViewEnvelope,
} from "../../lib/cmd-palette-types";
import type { PaletteViewContent, PaletteViewDefinition } from "../../lib/palette-view-registry";
import { OsPaletteDomainChips } from "../os-palette-domain-chips";
import { OsPaletteDomainRow } from "../os-palette-domain-row";
import { OsPaletteDomainSections } from "../os-palette-domain-sections";
import { OsPaletteViewShell } from "../os-palette-view-shell";
import { OsPaletteViewUnavailable } from "../os-palette-view-stack";
import { PALETTE_VIEW_VIRTUAL_THRESHOLD } from "../os-palette-virtual-rows-constants";
import { OsPaletteProgramBand, OsPaletteProgramFailure } from "../os-palette-program-status";
import { PaletteDetailView } from "../palette-detail-view";
import { PaletteFormView } from "../palette-form-view";
import { PaletteGridView } from "../palette-grid-view";

const ACTION: CmdPaletteViewAction = {
  title: "Open",
  primary: true,
  action: { kind: "tool", tool: "open" },
};

function withUI(node: React.ReactNode) {
  return render(<UIProvider reducedMotion="always">{node}</UIProvider>);
}

function viewDefinitionFixture(
  id: string,
  title: string,
  placeholder: string,
  description: string
): PaletteViewDefinition {
  return { id, title, icon: Blocks, placeholder, enterHint: "open", description };
}

function shellContent(
  kind: "list" | "detail" | "form" | "grid",
  rows: PaletteViewContent["rows"] = []
): PaletteViewContent {
  return {
    kind,
    rows,
    body: kind === "list" ? undefined : <div>{kind} body</div>,
    header: null,
    empty: <p>No rows</p>,
    note: null,
    backHint: "back",
    resetKey: kind,
    onEmptyQueryBackspace: () => false,
  };
}

function listRows(count: number): PaletteViewContent["rows"] {
  return Array.from({ length: count }, (_, index) => ({
    value: `row-${index}`,
    testId: `row-${index}`,
    node: `Row ${index}`,
    onSelect: () => undefined,
  }));
}

describe("command palette view renderers", () => {
  it("Should mount every kind under the same stack chrome and pop on empty Backspace [UT-130]", async () => {
    const user = userEvent.setup();
    const onPop = vi.fn();
    const view = withUI(
      <OsPaletteViewShell
        breadcrumb={{ truncated: false, visible: ["Example"] }}
        content={shellContent("list")}
        definition={viewDefinitionFixture("example", "Example", "Search example…", "Example")}
        query=""
        onPop={onPop}
        onQueryChange={vi.fn()}
      />
    );
    const frame = screen.getByTestId("os-command-palette");
    for (const kind of ["list", "detail", "form", "grid"] as const) {
      view.rerender(
        <UIProvider reducedMotion="always">
          <OsPaletteViewShell
            breadcrumb={{ truncated: false, visible: ["Example"] }}
            content={shellContent(kind)}
            definition={viewDefinitionFixture("example", "Example", "Search example…", "Example")}
            query=""
            onPop={onPop}
            onQueryChange={vi.fn()}
          />
        </UIProvider>
      );
      expect(frame).toHaveAttribute("data-palette-kind", kind);
      expect(screen.getByPlaceholderText("Search example…")).toBeVisible();
    }
    await user.type(screen.getByPlaceholderText("Search example…"), "{Backspace}");
    expect(onPop).toHaveBeenCalledOnce();
  });

  it("Should mark the shell busy from the declarative loading field [RA0279]", () => {
    withUI(
      <OsPaletteViewShell
        breadcrumb={{ truncated: false, visible: ["Notes"] }}
        content={shellContent("list")}
        definition={viewDefinitionFixture("notes", "Notes", "Search notes…", "Notes")}
        loading
        query=""
        onPop={vi.fn()}
        onQueryChange={vi.fn()}
      />
    );
    const frame = screen.getByTestId("os-command-palette");
    expect(frame).toHaveAttribute("aria-busy", "true");
    expect(frame).toHaveAttribute("data-palette-loading", "true");
  });

  it("Should virtualize list rows with the shared mount threshold [RA0191]", () => {
    const atCap = withUI(
      <OsPaletteViewShell
        breadcrumb={{ truncated: false, visible: ["Notes"] }}
        content={shellContent("list", listRows(PALETTE_VIEW_VIRTUAL_THRESHOLD))}
        definition={viewDefinitionFixture("notes", "Notes", "Search notes…", "Notes")}
        query=""
        onPop={vi.fn()}
        onQueryChange={vi.fn()}
      />
    );
    expect(screen.getByRole("listbox")).not.toHaveAttribute("data-virtualized");

    atCap.rerender(
      <UIProvider reducedMotion="always">
        <OsPaletteViewShell
          breadcrumb={{ truncated: false, visible: ["Notes"] }}
          content={shellContent("list", listRows(PALETTE_VIEW_VIRTUAL_THRESHOLD + 1))}
          definition={viewDefinitionFixture("notes", "Notes", "Search notes…", "Notes")}
          query=""
          onPop={vi.fn()}
          onQueryChange={vi.fn()}
        />
      </UIProvider>
    );
    expect(screen.getByRole("listbox")).toHaveAttribute("data-virtualized", "true");
  });

  it("Should scroll a long list to the keyboard selection and stay still under the pointer", async () => {
    const user = userEvent.setup();
    withUI(
      <OsPaletteViewShell
        breadcrumb={{ truncated: false, visible: ["Notes"] }}
        content={shellContent("list", listRows(PALETTE_VIEW_VIRTUAL_THRESHOLD + 1))}
        definition={viewDefinitionFixture("notes", "Notes", "Search notes…", "Notes")}
        query=""
        onPop={vi.fn()}
        onQueryChange={vi.fn()}
      />
    );
    await user.click(screen.getByPlaceholderText("Search notes…"));
    const scroll = vi.spyOn(Element.prototype, "scrollIntoView");
    onTestFinished(() => scroll.mockRestore());

    await user.hover(screen.getByTestId("row-2"));
    expect(screen.getByTestId("row-2")).toHaveAttribute("aria-selected", "true");
    expect(scroll).not.toHaveBeenCalled();

    await user.keyboard("{ArrowDown}");
    expect(screen.getByTestId("row-3")).toHaveAttribute("aria-selected", "true");
    expect(scroll.mock.contexts.at(-1)).toBe(screen.getByTestId("row-3"));
  });

  it("Should name an unavailable extension and retain the pop path [UT-131]", async () => {
    const user = userEvent.setup();
    const onPop = vi.fn();
    withUI(
      <OsPaletteViewUnavailable
        breadcrumb={{ truncated: false, visible: ["ext.notes.dead"] }}
        onPop={onPop}
        viewId="ext.notes.dead"
      />
    );
    expect(screen.getByText(/notes view is not available/i)).toBeVisible();
    await user.type(screen.getByPlaceholderText("Search…"), "{Backspace}");
    expect(onPop).toHaveBeenCalledOnce();
  });

  it("Should use shared task tones and single-select truthful chips [UT-133]", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    const row: DomainRow = {
      key: "loop:1",
      label: "Review release",
      status: "in_progress",
      app: "loops",
      route: { pathname: "/loops", search: {} },
    };
    withUI(
      <>
        <OsPaletteDomainRow row={row} />
        <OsPaletteDomainChips
          active="all"
          chips={[
            { id: "all", label: "All", count: 4 },
            { id: "running", label: "Running", count: 1 },
          ]}
          onChange={onChange}
        />
      </>
    );
    expect(screen.getByTestId("os-palette-domain-status")).toHaveAttribute(
      "data-tone",
      TASK_STATUS_TONE.in_progress
    );
    expect(screen.getByRole("toolbar", { name: "Filter results" })).toBeVisible();
    expect(screen.getByRole("button", { name: "All, 4" })).toHaveAttribute("aria-pressed", "true");
    await user.click(screen.getByRole("button", { name: "Running, 1" }));
    expect(onChange).toHaveBeenCalledWith("running");
  });

  it("Should restore input focus when a hidden parent view becomes visible [RD0054]", async () => {
    const parent = viewDefinitionFixture("parent", "Parent", "Search parent…", "Parent");
    const child = viewDefinitionFixture("child", "Child", "Search child…", "Child");
    const stacked = (active: "parent" | "child") => (
      <>
        <div hidden={active !== "parent"}>
          <OsPaletteViewShell
            breadcrumb={{ truncated: false, visible: ["Parent"] }}
            content={shellContent("list")}
            definition={parent}
            query=""
            onPop={vi.fn()}
            onQueryChange={vi.fn()}
          />
        </div>
        <div hidden={active !== "child"}>
          <OsPaletteViewShell
            breadcrumb={{ truncated: false, visible: ["Parent", "Child"] }}
            content={shellContent("list")}
            definition={child}
            query=""
            onPop={vi.fn()}
            onQueryChange={vi.fn()}
          />
        </div>
      </>
    );
    const view = withUI(stacked("child"));
    expect(screen.getByPlaceholderText("Search child…")).toHaveFocus();
    view.rerender(<UIProvider reducedMotion="always">{stacked("parent")}</UIProvider>);
    await waitFor(() => expect(screen.getByPlaceholderText("Search parent…")).toHaveFocus());
  });

  it("Should keep hostile markdown inert and render metadata [UT-135, UT-136]", async () => {
    const detail: CmdPaletteViewDetail = {
      markdown: [
        "<script>globalThis.pwned=true</script>",
        "",
        "[bad](javascript:alert(1)) **Safe**",
      ].join("\n"),
      metadata: [{ label: "State", value: "Ready" }],
    };
    withUI(<PaletteDetailView detail={detail} />);
    expect(document.querySelector("script")).toBeNull();
    expect(await screen.findByText("Safe")).toBeVisible();
    expect(document.querySelector("script")).toBeNull();
    expect(screen.getByText("Ready")).toBeVisible();
    expect(document.querySelector('a[href^="javascript:"]')).toBeNull();
    expect(screen.getByText(/bad \[blocked\]/i)).toBeVisible();
  });

  it("Should hold the detail pane in one busy region while a detail loads", () => {
    withUI(<PaletteDetailView detail={{ is_loading: true }} />);

    expect(screen.getByRole("status")).toHaveTextContent("Loading details");
    expect(screen.queryByTestId("palette-detail-pane")).toBeNull();
  });

  it("Should trail a domain section's loaded rows with its placeholder instead of moving them", () => {
    const row: DomainRow = {
      key: "loop:one",
      label: "Ship the release",
      app: "loops",
      route: { pathname: "/loops/one", search: {} },
    } as DomainRow;
    withUI(
      <Command shouldFilter={false}>
        <CommandList>
          <OsPaletteDomainSections
            onOpen={vi.fn()}
            sections={[{ title: "Loops", rows: [row], total: 1, loading: true, error: null }]}
          />
        </CommandList>
      </Command>
    );

    const loaded = screen.getByTestId("os-palette-domain-row-loop:one");
    const loading = screen.getByRole("status");
    expect(loading).toHaveTextContent("Loading loops");
    expect(loaded.compareDocumentPosition(loading) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.queryByText("Loading…")).not.toBeInTheDocument();
  });

  it("Should validate fields in order and preserve masked values after failure [UT-137, UT-138]", async () => {
    const user = userEvent.setup();
    const form: CmdPaletteViewForm = {
      fields: [
        { id: "title", type: "text", label: "Title", required: true },
        { id: "password", type: "password", label: "Password", required: true },
        {
          id: "kind",
          type: "dropdown",
          label: "Kind",
          required: false,
          options: [],
          empty_hint: "No kinds are available.",
        },
      ],
      submit: { ...ACTION, title: "Save" },
    };
    const onSubmit = vi.fn().mockRejectedValue(new Error("Provider rejected the form"));
    withUI(<PaletteFormView form={form} onSubmit={onSubmit} />);
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(screen.getByLabelText("Title")).toHaveFocus();
    expect(screen.getAllByText("Required")).toHaveLength(2);
    expect(screen.getByText("No kinds are available.")).toBeVisible();

    await user.type(screen.getByLabelText("Title"), "Release notes");
    await user.type(screen.getByLabelText("Password"), "top-secret");
    expect(screen.getByLabelText("Password")).toHaveAttribute("type", "password");
    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(onSubmit).toHaveBeenCalledOnce());
    expect(onSubmit).toHaveBeenCalledWith(form.submit, {
      title: "Release notes",
      password: "top-secret",
      kind: "",
    });
    expect(screen.getByTestId("palette-form-error")).toHaveTextContent(
      "Provider rejected the form"
    );
    expect(screen.getByLabelText("Title")).toHaveValue("Release notes");
    expect(screen.getByLabelText("Password")).toHaveValue("top-secret");
  });

  it("Should navigate a grid in two dimensions, activate, and degrade broken media [UT-139]", async () => {
    const user = userEvent.setup();
    const onAction = vi.fn();
    const grid: CmdPaletteViewGrid = {
      sections: [
        {
          title: "Featured",
          tiles: [
            { id: "one", title: "One", image: { url: "/one.png" }, actions: [ACTION] },
            { id: "two", title: "Two", image: { emoji: "✦" }, actions: [ACTION] },
            { id: "three", title: "Three", image: { token: "box" }, actions: [ACTION] },
          ],
        },
      ],
    };
    withUI(<PaletteGridView columns={2} grid={grid} label="Themes" onAction={onAction} />);
    const control = screen.getByRole("grid", { name: "Themes" });
    control.focus();
    await user.keyboard("{ArrowDown}{Enter}");
    expect(screen.getByTestId("palette-grid-tile-three")).toHaveAttribute("aria-selected", "true");
    expect(onAction).toHaveBeenCalledWith(ACTION);
    const image = document.querySelector("img");
    expect(image).not.toBeNull();
    fireEvent.error(image!);
    expect(document.querySelector("img")).toBeNull();
  });

  it("Should go from the field to the tiles, name the selected one, and come back [UT-139]", async () => {
    const user = userEvent.setup();
    const onAction = vi.fn();
    const open = { one: { ...ACTION, title: "Open one" }, two: { ...ACTION, title: "Open two" } };
    const remove: CmdPaletteViewAction = { ...ACTION, title: "Remove", primary: false };
    const grid: CmdPaletteViewGrid = {
      sections: [
        {
          title: "Featured",
          tiles: [
            { id: "one", title: "One", image: { emoji: "✦" }, actions: [open.one, remove] },
            { id: "two", title: "Two", image: { emoji: "✦" }, actions: [open.two] },
          ],
        },
      ],
    };
    withUI(
      <OsPaletteViewShell
        breadcrumb={{ truncated: false, visible: ["Themes"] }}
        content={{
          ...shellContent("grid"),
          body: <PaletteGridView grid={grid} label="Themes" onAction={onAction} />,
          hasTiles: true,
        }}
        definition={viewDefinitionFixture("themes", "Themes", "Search themes…", "Themes")}
        query=""
        onPop={vi.fn()}
        onQueryChange={vi.fn()}
      />
    );
    const field = screen.getByPlaceholderText("Search themes…");
    await user.click(field);
    await user.keyboard("{Enter}");
    expect(onAction).toHaveBeenLastCalledWith(open.one);

    await user.keyboard("{ArrowDown}");
    const control = screen.getByRole("grid", { name: "Themes" });
    expect(control).toHaveFocus();
    expect(control).toHaveAttribute(
      "aria-activedescendant",
      screen.getByTestId("palette-grid-tile-one").id
    );
    await user.keyboard("{ArrowRight}");
    expect(control).toHaveAttribute(
      "aria-activedescendant",
      screen.getByTestId("palette-grid-tile-two").id
    );

    await user.keyboard("{ArrowUp}");
    expect(field).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(onAction).toHaveBeenLastCalledWith(open.two);

    // A second action keeps its own Enter: the grid does not open the selected tile.
    screen.getByRole("button", { name: "Remove" }).focus();
    await user.keyboard("{Enter}");
    expect(onAction).toHaveBeenLastCalledWith(remove);
    expect(onAction).toHaveBeenCalledTimes(3);
  });

  it("Should name only the keys that do something in the view", () => {
    const shell = (content: PaletteViewContent) => (
      <UIProvider reducedMotion="always">
        <OsPaletteViewShell
          breadcrumb={{ truncated: false, visible: ["Example"] }}
          content={content}
          definition={viewDefinitionFixture("example", "Example", "Search example…", "Example")}
          query=""
          onPop={vi.fn()}
          onQueryChange={vi.fn()}
        />
      </UIProvider>
    );
    const view = render(shell(shellContent("list")));
    const footer = screen.getByTestId("os-palette-footer");
    expect(footer).toHaveTextContent("back");
    expect(footer).not.toHaveTextContent(/move|open|filters/);

    // Rows on their way keep the keys, so the footer does not jump when they come.
    view.rerender(shell({ ...shellContent("list"), awaitingRows: true, hasFilters: true }));
    expect(footer).toHaveTextContent(/move.*open.*filters/);

    // A band above the rows is not a filter.
    view.rerender(
      shell({
        ...shellContent("list", listRows(1)),
        header: <OsPaletteProgramBand phase="degraded" onRetry={vi.fn()} />,
      })
    );
    expect(footer).toHaveTextContent(/move.*open/);
    expect(footer).not.toHaveTextContent("filters");
  });

  it("Should use the list empty grammar for an empty grid [UT-139]", () => {
    withUI(
      <PaletteGridView
        empty={{ title: "No extensions", hint: "Try another source." }}
        grid={{ sections: [] }}
        label="Extensions"
        onAction={vi.fn()}
      />
    );
    expect(screen.getByText("No extensions")).toBeVisible();
    expect(screen.getByText("Try another source.")).toBeVisible();
  });

  it("Should virtualize grids beyond the mount threshold [UT-139]", () => {
    const tiles = Array.from({ length: PALETTE_VIEW_VIRTUAL_THRESHOLD + 1 }, (_, index) => ({
      id: `tile-${index}`,
      title: `Tile ${index}`,
      image: { token: "image" },
      actions: [ACTION],
    }));
    withUI(
      <PaletteGridView
        grid={{ sections: [{ title: "Large", tiles }] }}
        label="Images"
        onAction={vi.fn()}
      />
    );
    expect(screen.getByRole("grid")).toHaveAttribute("data-virtualized", "true");
    expect(screen.queryAllByRole("gridcell").length).toBeLessThan(tiles.length);
  });

  it("Should keep the shell and last-good rows live across busy and degraded bands [UT-165]", async () => {
    const user = userEvent.setup();
    const onPop = vi.fn();
    const onQueryChange = vi.fn();
    const content = {
      ...shellContent("list"),
      rows: [
        {
          value: "last-good",
          testId: "last-good",
          node: <span>Last good row</span>,
          onSelect: vi.fn(),
        },
      ],
      header: <OsPaletteProgramBand phase="busy" onRetry={vi.fn()} />,
    } satisfies PaletteViewContent;
    const view = withUI(
      <OsPaletteViewShell
        breadcrumb={{ truncated: false, visible: ["Notes"] }}
        content={content}
        definition={viewDefinitionFixture(
          "ext.notes.browser",
          "Browse notes",
          "Search notes…",
          "Browse notes from Notes"
        )}
        query=""
        onPop={onPop}
        onQueryChange={onQueryChange}
      />
    );
    expect(screen.getByText("Updating…")).toBeVisible();
    expect(screen.getByText("Last good row")).toBeVisible();
    await user.type(screen.getByPlaceholderText("Search notes…"), "n");
    expect(onQueryChange).toHaveBeenCalledWith("n");

    view.rerender(
      <UIProvider reducedMotion="always">
        <OsPaletteViewShell
          breadcrumb={{ truncated: false, visible: ["Notes"] }}
          content={{
            ...content,
            header: <OsPaletteProgramBand phase="degraded" onRetry={vi.fn()} />,
          }}
          definition={viewDefinitionFixture(
            "ext.notes.browser",
            "Browse notes",
            "Search notes…",
            "Browse notes from Notes"
          )}
          query=""
          onPop={onPop}
          onQueryChange={onQueryChange}
        />
      </UIProvider>
    );
    expect(screen.getByText("Some results may be out of date")).toBeVisible();
    expect(screen.getByRole("button", { name: "Retry" })).toBeVisible();
    expect(screen.getByText("Last good row")).toBeVisible();
    await user.type(screen.getByPlaceholderText("Search notes…"), "{Backspace}");
    expect(onPop).toHaveBeenCalledOnce();
  });

  it("Should render circuit and crash frames without trapping the shared chrome [UT-165]", () => {
    withUI(
      <OsPaletteViewShell
        breadcrumb={{ truncated: false, visible: ["Notes", "Browse notes"] }}
        content={{
          ...shellContent("list"),
          empty: (
            <OsPaletteProgramFailure
              error={null}
              phase="circuit-open"
              source="Browse notes (ext.notes)"
              onRetry={vi.fn()}
            />
          ),
        }}
        definition={viewDefinitionFixture(
          "ext.notes.browser",
          "Browse notes",
          "Search notes…",
          "Browse notes from Notes"
        )}
        query=""
        onPop={vi.fn()}
        onQueryChange={vi.fn()}
      />
    );
    expect(screen.getByText("This view stopped working")).toBeVisible();
    expect(screen.getByText("Browse notes (ext.notes)")).toBeVisible();
    expect(screen.getByText("Close and reopen the palette to try again")).toBeVisible();
    expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();
    expect(screen.getByPlaceholderText("Search notes…")).toBeVisible();
  });

  it("Should open an unavailable view again with the keyboard and return to the field [UT-165]", async () => {
    const user = userEvent.setup();
    const onRetry = vi.fn();
    withUI(
      <OsPaletteViewShell
        breadcrumb={{ truncated: false, visible: ["Notes", "Browse notes"] }}
        content={{
          ...shellContent("list"),
          empty: (
            <OsPaletteProgramFailure
              error="The extension process stopped responding."
              phase="unavailable"
              source="Browse notes (ext.notes)"
              onRetry={onRetry}
            />
          ),
        }}
        definition={viewDefinitionFixture(
          "ext.notes.browser",
          "Browse notes",
          "Search notes…",
          "Browse notes from Notes"
        )}
        query=""
        onPop={vi.fn()}
        onQueryChange={vi.fn()}
      />
    );
    screen.getByRole("button", { name: "Retry" }).focus();
    await user.keyboard("{Enter}");

    expect(onRetry).toHaveBeenCalledOnce();
    expect(screen.getByPlaceholderText("Search notes…")).toHaveFocus();
  });

  it("Should filter complete frames locally and leave incomplete frames provider-owned [UT-163]", () => {
    const complete = viewEnvelope(true);
    const incomplete = viewEnvelope(false);
    const shared = {
      activeChip: null,
      query: "alpha",
      runAction: vi.fn(),
      selectedRow: "",
      setActiveChip: vi.fn(),
      setSelectedRow: vi.fn(),
    };
    expect(
      contentForEnvelope({ ...shared, envelope: complete, filterLocally: true }).rows.map(
        row => row.value
      )
    ).toEqual(["alpha"]);
    expect(
      contentForEnvelope({ ...shared, envelope: incomplete, filterLocally: false }).rows.map(
        row => row.value
      )
    ).toEqual(["alpha", "beta"]);
  });
});

function viewEnvelope(complete: boolean): CmdPaletteViewEnvelope {
  return {
    profile_lens: { profile_lens_id: "00000000000000000000000000", profile_name: "default" },
    view_id: "ext.notes.browser",
    title: "Browse notes",
    kind: "list",
    revision: "vr_1",
    stream_epoch: "session:vs_test",
    payload: {
      view: "v1",
      chrome: { complete },
      sections: [
        {
          rows: [
            { id: "alpha", title: "Alpha" },
            { id: "beta", title: "Beta" },
          ],
        },
      ],
    },
  };
}
