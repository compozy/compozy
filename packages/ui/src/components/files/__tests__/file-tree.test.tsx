import { FileTree as PierreFileTree } from "@pierre/trees";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import * as React from "react";
import { describe, expect, it, vi } from "vitest";

import { DropdownMenuItem } from "../../dropdown-menu";
import { FileTree, type FileTreeHandle, type FileTreeProps } from "../file-tree";
import { FileTypeIcon } from "../file-type-icon";
import {
  buildRowDecoration,
  planPathSync,
  soleChildDirectories,
  toGitStatusEntries,
  TREE_SPINNER_ICON,
  TREE_SPINNER_STATIC_ICON,
  TREE_SPRITE_SHEET,
  UNLOADED_CHANGES_ENTRY,
} from "../file-tree-model";

function treeRoot(container: HTMLElement): ShadowRoot {
  const host = container.querySelector("file-tree-container");
  if (!host?.shadowRoot) throw new Error("file tree host did not render");
  return host.shadowRoot;
}

function row(container: HTMLElement, path: string): HTMLElement {
  const element = treeRoot(container).querySelector<HTMLElement>(
    `[data-type="item"][data-item-path="${path}"]`
  );
  if (!element) throw new Error(`row ${path} is not rendered`);
  return element;
}

function LazyTree(props: Partial<FileTreeProps> & { onExpand: (dir: string) => void }) {
  const [paths, setPaths] = React.useState<string[]>(["src/", "README.md"]);
  return (
    <FileTree
      aria-label="Project files"
      paths={paths}
      {...props}
      onExpand={dir => {
        props.onExpand(dir);
        // The bridge inserts the children once the listing arrives.
        setPaths(current => [...current, `${dir}index.ts`, `${dir}lib/`]);
      }}
    />
  );
}

describe("FileTree", () => {
  // UT-040: lazy expansion fires once, children render, selection re-fires.
  it("Should call onExpand once per lazy directory and render inserted children", async () => {
    const onExpand = vi.fn();
    const { container } = render(<LazyTree onExpand={onExpand} />);
    await waitFor(() => row(container, "src/"));

    act(() => row(container, "src/").click());
    await waitFor(() => expect(onExpand).toHaveBeenCalledTimes(1));
    expect(onExpand).toHaveBeenCalledWith("src/");
    await waitFor(() => row(container, "src/index.ts"));

    act(() => row(container, "src/").click());
    act(() => row(container, "src/").click());
    await waitFor(() => row(container, "src/index.ts"));
    expect(onExpand).toHaveBeenCalledTimes(1);
  });

  it("Should fire onExpand again when a still-childless directory is re-expanded", async () => {
    const onExpand = vi.fn();
    const { container } = render(
      <FileTree aria-label="Project files" paths={["src/", "README.md"]} onExpand={onExpand} />
    );
    await waitFor(() => row(container, "src/"));

    act(() => row(container, "src/").click());
    await waitFor(() => expect(onExpand).toHaveBeenCalledTimes(1));
    act(() => row(container, "src/").click());
    act(() => row(container, "src/").click());
    await waitFor(() => expect(onExpand).toHaveBeenCalledTimes(2));
    expect(onExpand).toHaveBeenLastCalledWith("src/");
  });

  it("Should fire onSelect for every file click, with its click count", async () => {
    const onSelect = vi.fn();
    const { container } = render(
      <FileTree
        aria-label="Project files"
        paths={["README.md", "go.mod"]}
        selectedPath="README.md"
        onSelect={onSelect}
      />
    );
    await waitFor(() => row(container, "README.md"));

    act(() => row(container, "README.md").click());
    fireEvent.click(row(container, "README.md"), { detail: 1 });
    fireEvent.click(row(container, "README.md"), { detail: 2 });
    expect(onSelect.mock.calls).toEqual([
      ["README.md", 0],
      ["README.md", 1],
      ["README.md", 2],
    ]);
  });

  it("Should reveal a selected directory open with its children", async () => {
    const { container } = render(
      <FileTree
        aria-label="Project files"
        paths={["web/", "web/src/", "web/src/main.tsx", "README.md"]}
        selectedPath="web/src/"
      />
    );
    await waitFor(() =>
      expect(row(container, "web/src/")).toHaveAttribute("aria-selected", "true")
    );
    await waitFor(() => row(container, "web/src/main.tsx"));
  });

  // Invariant: a pressed row is a plain native drag source for its caller, filter or not.
  it("Should hand a dragged row's path and transfer to its caller", async () => {
    const onRowDragStart = vi.fn();
    const { container } = render(
      <FileTree
        aria-label="Project files"
        paths={["web/", "README.md"]}
        onRowDragStart={onRowDragStart}
      />
    );
    await waitFor(() => row(container, "web/"));
    const dataTransfer = { setData: vi.fn() };
    for (const path of ["web/", "README.md"]) {
      fireEvent.mouseDown(row(container, path));
      expect(row(container, path).draggable).toBe(true);
      fireEvent.dragStart(row(container, path), { dataTransfer });
    }
    expect(onRowDragStart.mock.calls).toEqual([
      ["web/", dataTransfer],
      ["README.md", dataTransfer],
    ]);
  });

  it("Should open the row menu at a right-clicked row and close it after an action", async () => {
    const onCopy = vi.fn();
    const { container } = render(
      <FileTree
        aria-label="Project files"
        paths={["web/", "README.md"]}
        rowMenu={(item, { close }) =>
          item.path === "README.md" ? null : (
            <DropdownMenuItem
              onClick={() => {
                onCopy(item);
                close();
              }}
            >
              Copy path
            </DropdownMenuItem>
          )
        }
      />
    );
    await waitFor(() => row(container, "web/"));

    fireEvent.contextMenu(row(container, "web/"));
    const menu = await screen.findByRole("menu", { name: "Actions for web" });
    expect(menu).toHaveAttribute("data-file-tree-context-menu-root", "true");
    fireEvent.click(screen.getByRole("menuitem", { name: "Copy path" }));
    expect(onCopy).toHaveBeenCalledWith({ kind: "directory", name: "web", path: "web/" });
    await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());

    fireEvent.contextMenu(row(container, "README.md"));
    expect(screen.queryByRole("menu")).toBeNull();
  });

  // Greptile regression on the perf batch. Invariant: a user's collapse of the selected file's
  // ancestor sticks when the path set changes (a listing arrives, a folder collapses); only a
  // new reveal request (another path or revealKey) expands ancestors again.
  it("Should keep a collapsed ancestor of the selection collapsed until a new reveal", async () => {
    // `web/package.json` keeps `web/` its own row; a lone `web/src/` would join it as `web / src`.
    const paths = [
      "web/",
      "web/package.json",
      "web/src/",
      "web/src/main.tsx",
      "web/src/app.tsx",
      "README.md",
    ];
    const view = (props: Partial<FileTreeProps>) => (
      <FileTree
        aria-label="Project files"
        paths={paths}
        selectedPath="web/src/main.tsx"
        revealKey="open-1"
        {...props}
      />
    );
    const { container, rerender } = render(view({}));
    await waitFor(() => expect(row(container, "web/")).toHaveAttribute("aria-expanded", "true"));
    await waitFor(() => row(container, "web/src/main.tsx"));

    act(() => row(container, "web/").click());
    await waitFor(() => expect(row(container, "web/")).toHaveAttribute("aria-expanded", "false"));
    // A path change (a listing arriving) must not undo the collapse.
    rerender(view({ paths: [...paths, "docs/"] }));
    await waitFor(() => row(container, "docs/"));
    expect(row(container, "web/")).toHaveAttribute("aria-expanded", "false");

    // Selecting another deep file is a new reveal request.
    rerender(
      view({ paths: [...paths, "docs/"], selectedPath: "web/src/app.tsx", revealKey: "open-2" })
    );
    await waitFor(() => expect(row(container, "web/")).toHaveAttribute("aria-expanded", "true"));
    await waitFor(() =>
      expect(row(container, "web/src/app.tsx")).toHaveAttribute("aria-selected", "true")
    );

    // So is "Reveal in tree" for the same file, after another collapse.
    act(() => row(container, "web/").click());
    await waitFor(() => expect(row(container, "web/")).toHaveAttribute("aria-expanded", "false"));
    rerender(
      view({
        paths: [...paths, "docs/"],
        selectedPath: "web/src/app.tsx",
        revealKey: "open-2:reveal",
      })
    );
    await waitFor(() => expect(row(container, "web/")).toHaveAttribute("aria-expanded", "true"));
  });

  // Files app UX D4. Invariant: a file opened from the tree does not move the tree, and a click that
  // opens nothing new (a double click only keeps the tab) never cancels the next reveal.
  it("Should not scroll to a file activated here, and still reveal it when asked", async () => {
    const scrollToPath = vi.spyOn(PierreFileTree.prototype, "scrollToPath");
    try {
      function OpeningTree() {
        const [open, setOpen] = React.useState({ path: "README.md", request: 0 });
        const request = (path: string) =>
          setOpen(current => ({ path, request: current.request + 1 }));
        return (
          <>
            <button type="button" onClick={() => request(open.path)}>
              Reveal
            </button>
            <FileTree
              aria-label="Project files"
              paths={["README.md", "go.mod"]}
              selectedPath={open.path}
              revealKey={open.request}
              onSelect={(path, clicks) => {
                if (clicks !== 2) request(path);
              }}
            />
          </>
        );
      }
      const { container } = render(<OpeningTree />);
      await waitFor(() => row(container, "go.mod"));
      scrollToPath.mockClear();

      fireEvent.click(row(container, "go.mod"), { detail: 1 });
      await waitFor(() =>
        expect(row(container, "go.mod")).toHaveAttribute("aria-selected", "true")
      );
      fireEvent.click(row(container, "go.mod"), { detail: 2 });
      await act(() => new Promise<void>(resolve => setTimeout(resolve)));
      expect(scrollToPath).not.toHaveBeenCalled();

      fireEvent.click(screen.getByRole("button", { name: "Reveal" }));
      expect(scrollToPath).toHaveBeenCalledExactlyOnceWith("go.mod", { offset: "nearest" });
    } finally {
      scrollToPath.mockRestore();
    }
  });

  // #1480: single-child chains render as one `cmd / compozy` row. A lazy listing that brings a
  // lone subfolder opens it, so one click on `cmd` reaches its files; a later collapse sticks.
  it("Should open a lone lazily listed subfolder with its parent and keep a later collapse", async () => {
    const listings: Record<string, string[]> = {
      "cmd/": ["cmd/compozy/"],
      "cmd/compozy/": ["cmd/compozy/main.go"],
    };
    const onExpand = vi.fn();
    function Explorer({ extra = [] }: { extra?: string[] }) {
      const [paths, setPaths] = React.useState<string[]>(["cmd/", "README.md"]);
      return (
        <FileTree
          aria-label="Project files"
          paths={[...paths, ...extra]}
          onExpand={dir => {
            onExpand(dir);
            setPaths(current => [...current, ...(listings[dir] ?? [])]);
          }}
        />
      );
    }
    const { container, rerender } = render(<Explorer />);
    await waitFor(() => row(container, "cmd/"));

    act(() => row(container, "cmd/").click());
    await waitFor(() => row(container, "cmd/compozy/main.go"));
    expect(onExpand.mock.calls).toEqual([["cmd/"], ["cmd/compozy/"]]);
    expect(row(container, "cmd/compozy/")).toHaveAttribute("aria-label", "cmd / compozy");

    act(() => row(container, "cmd/compozy/").click());
    await waitFor(() =>
      expect(row(container, "cmd/compozy/")).toHaveAttribute("aria-expanded", "false")
    );
    rerender(<Explorer extra={["go.mod"]} />);
    await waitFor(() => row(container, "go.mod"));
    expect(row(container, "cmd/compozy/")).toHaveAttribute("aria-expanded", "false");
  });

  // #1480: rows show truncated names, so hovering one puts its full path in the tooltip.
  it("Should title the tree with the hovered row's full path", async () => {
    const path = "packages/frontend/proto/review/admin-billing-customer-detail.proto.tsx";
    const onMouseMove = vi.fn();
    const { container } = render(
      <FileTree
        aria-label="Changed files"
        paths={[path, "README.md"]}
        initialExpansion="open"
        onMouseMove={onMouseMove}
      />
    );
    await waitFor(() => row(container, path));
    const tree = container.querySelector('[data-slot="file-tree"]');

    fireEvent.mouseMove(row(container, path));
    expect(tree).toHaveAttribute("title", path);
    // A consumer's handler still runs beside the tooltip tracking.
    expect(onMouseMove).toHaveBeenCalledTimes(1);
    fireEvent.mouseMove(row(container, "packages/frontend/proto/review/"));
    expect(tree).toHaveAttribute("title", "packages/frontend/proto/review");
    fireEvent.mouseLeave(tree as Element);
    expect(tree).not.toHaveAttribute("title");
  });

  // Invariant: an expansion saved by the host comes back as the listings arrive, parents first; it
  // only opens a directory that arrives, so it never undoes a later collapse.
  it("Should reopen saved directories as they arrive and leave a later collapse alone", async () => {
    const listings: Record<string, string[]> = {
      "web/": ["web/package.json", "web/src/"],
      "web/src/": ["web/src/main.tsx"],
    };
    function Explorer({ extra = [] }: { extra?: string[] }) {
      const [paths, setPaths] = React.useState<string[]>(["web/", "README.md"]);
      return (
        <FileTree
          aria-label="Project files"
          paths={[...paths, ...extra]}
          initialExpandedPaths={["web/", "web/src/"]}
          onExpand={dir => setPaths(current => [...current, ...(listings[dir] ?? [])])}
        />
      );
    }
    const { container, rerender } = render(<Explorer />);
    await waitFor(() => row(container, "web/src/main.tsx"));

    act(() => row(container, "web/").click());
    await waitFor(() => expect(row(container, "web/")).toHaveAttribute("aria-expanded", "false"));
    rerender(<Explorer extra={["go.mod"]} />);
    await waitFor(() => row(container, "go.mod"));
    expect(row(container, "web/")).toHaveAttribute("aria-expanded", "false");
  });

  // Invariant: a collapse from the host closes the named directories, or all of them, and
  // reports the result once instead of every step.
  it("Should collapse one directory or all of them and report each change once", async () => {
    const treeRef = React.createRef<FileTreeHandle>();
    const onExpandedChange = vi.fn();
    const { container } = render(
      <FileTree
        treeRef={treeRef}
        aria-label="Project files"
        initialExpansion="open"
        paths={["docs/", "docs/a.md", "docs/b.md", "web/", "web/c.ts", "web/d.ts"]}
        onExpandedChange={onExpandedChange}
      />
    );
    await waitFor(() => row(container, "web/c.ts"));
    expect(onExpandedChange).toHaveBeenLastCalledWith(["docs/", "web/"]);
    onExpandedChange.mockClear();

    act(() => treeRef.current?.collapse(["docs/"]));
    expect(onExpandedChange.mock.calls).toEqual([[["web/"]]]);
    await waitFor(() => expect(row(container, "docs/")).toHaveAttribute("aria-expanded", "false"));
    expect(row(container, "web/")).toHaveAttribute("aria-expanded", "true");

    act(() => treeRef.current?.collapse());
    expect(onExpandedChange.mock.calls).toEqual([[["web/"]], [[]]]);
    await waitFor(() => expect(row(container, "web/")).toHaveAttribute("aria-expanded", "false"));
  });

  // Invariant: the filter opens every folder it matches, and none of those is a request for that
  // folder's children; a folder the user activates still is.
  it("Should ask for children under a filter only for a directory the user activates", async () => {
    const onExpand = vi.fn();
    const { container } = render(
      <FileTree
        aria-label="Project files"
        paths={["src/", "src/lib/", "src/index.ts", "README.md"]}
        filter="src"
        onExpand={onExpand}
      />
    );
    await waitFor(() => row(container, "src/lib/"));
    expect(onExpand).not.toHaveBeenCalled();
    act(() => row(container, "src/lib/").click());
    expect(onExpand.mock.calls).toEqual([["src/lib/"]]);
  });

  it("Should render the empty slot when there are no paths", () => {
    const { getByText } = render(
      <FileTree aria-label="Project files" paths={[]} empty={<p>This folder is empty</p>} />
    );
    expect(getByText("This folder is empty")).toBeInTheDocument();
  });

  it("Should plan parents before children and collapse subtree removals", () => {
    expect(
      planPathSync(new Set(["a/", "a/b.ts", "a/c/", "z.ts"]), ["z.ts", "n/m.ts", "n/"])
    ).toEqual([
      { type: "remove", path: "a/", recursive: true },
      { type: "add", path: "n/" },
      { type: "add", path: "n/m.ts" },
    ]);
  });

  it("Should pick only arriving directories that are their parent's sole entry", () => {
    expect(
      soleChildDirectories(
        ["cmd/compozy/", "web/src/", "web/package.json", "top/"],
        ["cmd/", "cmd/compozy/", "web/", "web/src/", "web/package.json", "top/"]
      )
    ).toEqual(["cmd/compozy/"]);
    // Parents first, so opening `a/b/` happens before `a/b/c/` checks it.
    expect(soleChildDirectories(["a/b/c/", "a/b/"], ["a/", "a/b/", "a/b/c/"])).toEqual([
      "a/b/",
      "a/b/c/",
    ]);
  });

  // US-001.AC-4: an unloaded changed directory gets Pierre's own dot through one placeholder.
  it("Should mark an unloaded changed directory with a placeholder descendant status", () => {
    expect(
      toGitStatusEntries({ "web/": { containsChanges: true }, "go.mod": { status: "modified" } })
    ).toEqual([
      { path: `web/${UNLOADED_CHANGES_ENTRY}`, status: "modified" },
      { path: "go.mod", status: "modified" },
    ]);
  });

  // Invariant: a file has one icon in the product. A tab or a list names the type the tree names.
  it("Should give a file outside the tree the type that its row has", async () => {
    const paths = ["README.md", "archive.bin", "main.go", "view.tsx"];
    const { container } = render(
      <>
        <FileTree aria-label="Project files" paths={paths} />
        {paths.map(path => (
          <FileTypeIcon key={path} path={path} data-testid={path} />
        ))}
      </>
    );
    await waitFor(() => row(container, "main.go"));
    for (const path of paths) {
      const token = row(container, path).querySelector<SVGElement>("[data-icon-token]");
      expect(screen.getByTestId(path)).toHaveAttribute("data-file-type", token?.dataset.iconToken);
    }
    expect(screen.getByTestId("main.go")).toHaveAttribute("data-file-type", "go");
    expect(screen.getByTestId("archive.bin")).toHaveAttribute("data-file-type", "default");
  });

  // Reduced motion: the loading mark keeps its shape but never spins (UI guide, motion).
  it("Should show a still loading mark under reduced motion", () => {
    expect(buildRowDecoration(undefined, true, true)).toEqual({
      icon: TREE_SPINNER_STATIC_ICON,
      title: "Loading",
    });
    expect(TREE_SPRITE_SHEET).toContain(`<symbol id="${TREE_SPINNER_STATIC_ICON}"`);
    const still = TREE_SPRITE_SHEET.slice(TREE_SPRITE_SHEET.indexOf(TREE_SPINNER_STATIC_ICON));
    expect(still.slice(0, still.indexOf("</symbol>"))).not.toContain("animate");
  });

  it("Should prefer the loading spinner, then counts, and never guess an unknown status", () => {
    expect(buildRowDecoration({ additions: 3 }, true)).toMatchObject({
      title: "Loading",
      icon: TREE_SPINNER_ICON,
    });
    expect(buildRowDecoration({ additions: 1200, deletions: 4 }, false)).toMatchObject({
      text: "+1,200 −4",
    });
    expect(buildRowDecoration({ status: "conflicted" }, false)).toMatchObject({ text: "C" });
    expect(
      buildRowDecoration({ status: "conflicted", additions: 3, deletions: 3 }, false)
    ).toMatchObject({ text: "+3\u00a0−3 C", title: "Conflicted" });
    expect(buildRowDecoration({}, false)).toBeNull();
  });
});
