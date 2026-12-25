import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ComponentBlock } from "../component-block";
import { ComponentBlockNotice } from "../component-block-states";
import type { BlockNode, ComponentBlockErrorCode, TranscriptBlock } from "../types";

function installClipboard() {
  const writeText = vi.fn<(value: string) => Promise<void>>().mockResolvedValue(undefined);
  const descriptor = Object.getOwnPropertyDescriptor(navigator, "clipboard");
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
  const restore = () => {
    if (descriptor) Object.defineProperty(navigator, "clipboard", descriptor);
    else Reflect.deleteProperty(navigator as unknown as { clipboard?: unknown }, "clipboard");
  };
  return { writeText, restore };
}

function cardBlock(children: BlockNode[], title = "ENG-142 Fix login redirect"): TranscriptBlock {
  return { block: "v1", root: { type: "card", props: { title }, children } };
}

/** The UT-001 block: card with badge, metadata, a 3-row table, progress 0.5, and url + copy actions. */
const LINEAR_ISSUE: TranscriptBlock = {
  block: "v1",
  footer: "From Linear",
  root: {
    type: "card",
    props: { title: "ENG-142 Fix login redirect", badge: { label: "In progress", tone: "info" } },
    children: [
      {
        type: "metadata",
        props: {
          items: [
            { label: "Assignee", value: "Ana Souza" },
            { label: "Priority", value: "High" },
          ],
        },
      },
      {
        type: "table",
        props: {
          columns: [
            { key: "check", label: "Check" },
            { key: "state", label: "State", kind: "badge" },
          ],
          rows: [
            { cells: { check: "Unit", state: { text: "Passed", tone: "success" } } },
            { cells: { check: "Lint", state: { text: "Passed", tone: "success" } } },
            { cells: { check: "E2E", state: { text: "Failed", tone: "danger" } } },
          ],
        },
      },
      { type: "progress", props: { value: 0.5, label: "Sub-issues" } },
      {
        type: "actions",
        props: {
          items: [
            {
              id: "open",
              title: "Open in Linear",
              kind: "url",
              url: "https://linear.app/acme/issue/ENG-142",
            },
            {
              id: "copy",
              title: "Copy link",
              kind: "copy",
              content: "https://linear.app/acme/issue/ENG-142",
            },
          ],
        },
      },
    ],
  },
};

describe("ComponentBlock", () => {
  let clipboard: ReturnType<typeof installClipboard>;

  beforeEach(() => {
    clipboard = installClipboard();
  });

  afterEach(() => {
    clipboard.restore();
  });

  it("isolates a renderer failure and recovers when the block changes", () => {
    const broken = {
      type: "table",
      props: { columns: [{ key: "name", label: "Name" }], rows: [{}] },
    } as unknown as BlockNode;
    const view = (block: TranscriptBlock) => (
      <>
        <ComponentBlock block={block} />
        <ComponentBlock block={LINEAR_ISSUE} />
      </>
    );
    const onCaughtError = vi.fn();
    const { rerender } = render(view(cardBlock([broken])), { onCaughtError });

    expect(onCaughtError).toHaveBeenCalled();
    const failure = screen.getByText("Could not show this component.");
    expect(failure).toBeVisible();
    const previous = getLocalePreference();
    try {
      act(() => setLocalePreference("pt-BR"));
      expect(screen.getByText("Não foi possível mostrar este componente.")).toBe(failure);
    } finally {
      act(() => setLocalePreference(previous));
    }
    expect(screen.getByRole("heading", { name: "ENG-142 Fix login redirect" })).toBeVisible();

    rerender(view(cardBlock([], "Updated block")));

    expect(screen.getByRole("heading", { name: "Updated block" })).toBeVisible();
    expect(screen.queryByText("Could not show this component.")).not.toBeInTheDocument();
  });

  // UT-025
  it("Should render the card title, table, progress, actions, and footer of a tool block", () => {
    const { container } = render(<ComponentBlock block={LINEAR_ISSUE} />);

    expect(screen.getByRole("heading", { name: "ENG-142 Fix login redirect" })).toBeInTheDocument();
    const table = screen.getByRole("table");
    expect(table.querySelectorAll("tbody tr")).toHaveLength(3);
    expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "50");
    const actions = container.querySelector<HTMLElement>('[data-slot="component-block-actions"]');
    expect(actions).not.toBeNull();
    const group = within(actions as HTMLElement);
    expect(group.getByRole("link", { name: /Open in Linear/ })).toHaveAttribute(
      "href",
      "https://linear.app/acme/issue/ENG-142"
    );
    expect(group.getByRole("button", { name: /Copy link/ })).toBeInTheDocument();
    expect(container.querySelector('[data-slot="component-block-footer"]')).toHaveTextContent(
      "From Linear"
    );
  });

  // UT-026
  it("Should render nothing for an unknown node type and keep its siblings", () => {
    const unknown = { type: "map", props: { lat: 0, lng: 0 } } as unknown as BlockNode;
    render(
      <ComponentBlock
        block={cardBlock([
          { type: "text", props: { content: "Before the map" } },
          unknown,
          { type: "text", props: { content: "After the map" } },
        ])}
      />
    );

    expect(screen.getByText("Before the map")).toBeInTheDocument();
    expect(screen.getByText("After the map")).toBeInTheDocument();
  });

  // UT-027
  it("Should render only the action kinds the host makes available", () => {
    const onAction = vi.fn();
    render(
      <ComponentBlock
        availableActionKinds={["url", "copy"]}
        block={cardBlock([
          {
            type: "actions",
            props: {
              items: [
                {
                  id: "tool",
                  title: "Run tool",
                  kind: "tool",
                  tool: "linear__update",
                  primary: true,
                },
                {
                  id: "url",
                  title: "Open issue",
                  kind: "url",
                  url: "https://linear.app/acme/issue/ENG-1",
                },
                { id: "copy", title: "Copy ID", kind: "copy", content: "ENG-1" },
                { id: "nav", title: "Open app", kind: "navigate", app: "linear" },
                { id: "prompt", title: "Ask agent", kind: "prompt_session", content: "Summarize" },
              ],
            },
          },
        ])}
        onAction={onAction}
      />
    );

    expect(screen.getByRole("link", { name: /Open issue/ })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Copy ID/ })).toBeInTheDocument();
    expect(screen.queryByText("Run tool")).toBeNull();
    expect(screen.queryByText("Open app")).toBeNull();
    expect(screen.queryByText("Ask agent")).toBeNull();
  });

  // UT-059
  it("Should draw a line chart with a dashed previous period, end labels, and no mount transition", () => {
    const { container } = render(
      <ComponentBlock
        block={cardBlock([
          {
            type: "chart",
            props: {
              kind: "line",
              labels: ["Mon", "Tue", "Wed", "Thu"],
              series: [{ label: "Revenue", values: [4, 6, null, 9], previous: [3, 5, 5, 7] }],
            },
          },
        ])}
      />
    );

    const chart = container.querySelector<HTMLElement>('[data-slot="component-block-chart"]');
    const svgs = chart?.querySelectorAll('svg[role="img"]') ?? [];
    expect(svgs).toHaveLength(1);
    const svg = svgs[0] as SVGElement;
    expect(svg.getAttribute("aria-label")).toContain("Revenue");
    const previous = svg.querySelector('path[data-previous="true"]');
    expect(previous?.getAttribute("stroke-dasharray")).toBeTruthy();
    expect(chart?.querySelector('[data-slot="chart-end-labels"]')).toHaveTextContent("Revenue");
    for (const node of [svg, ...Array.from(svg.querySelectorAll("*"))]) {
      expect(node.getAttribute("class") ?? "").not.toMatch(/transition|animate/u);
    }
  });

  // The total stands beside the ring, so the ring center holds only the share of a part.
  it("Should show the share of the hovered part in the center of a ring breakdown", () => {
    const { container } = render(
      <ComponentBlock
        block={cardBlock([
          {
            type: "breakdown",
            props: {
              variant: "ring",
              items: [
                { label: "Compute", value: 75 },
                { label: "Storage", value: 25 },
              ],
            },
          },
        ])}
      />
    );

    const breakdown = container.querySelector<HTMLElement>(
      '[data-slot="component-block-breakdown"]'
    ) as HTMLElement;
    const ring = breakdown.querySelector("svg")?.parentElement as HTMLElement;
    expect(ring).toHaveTextContent(/^$/);

    fireEvent.pointerEnter(screen.getByText("Storage").closest("li") as HTMLElement);
    expect(ring).toHaveTextContent(/^25%$/);

    fireEvent.pointerLeave(breakdown);
    expect(ring).toHaveTextContent(/^$/);
  });

  // UT-060
  it("Should color a stat delta by goodWhen and copy a totals table as TSV", async () => {
    const stat = (goodWhen: "up" | "down"): BlockNode => ({
      type: "stat",
      id: `stat-${goodWhen}`,
      props: { label: `Open bugs ${goodWhen}`, value: 47, previous: 53, goodWhen },
    });
    const { container } = render(
      <ComponentBlock
        block={cardBlock([
          stat("down"),
          stat("up"),
          {
            type: "table",
            props: {
              columns: [
                { key: "team", label: "Team" },
                { key: "bugs", label: "Bugs", kind: "number" },
              ],
              rows: [{ cells: { team: "Web", bugs: 30 } }, { cells: { team: "Daemon", bugs: 17 } }],
              totals: { cells: { team: "Total", bugs: 47 } },
            },
          },
        ])}
      />
    );

    const deltas = container.querySelectorAll<HTMLElement>('[data-slot="stat-delta"]');
    expect(deltas).toHaveLength(2);
    expect(deltas[0]).toHaveTextContent("−6");
    expect(deltas[0]).toHaveAttribute("data-tone", "success");
    expect(deltas[1]).toHaveTextContent("−6");
    expect(deltas[1]).toHaveAttribute("data-tone", "danger");
    expect(container.querySelector('[data-slot="table-totals"]')).toHaveTextContent("Total");

    fireEvent.click(screen.getByRole("button", { name: /Copy as spreadsheet/ }));
    await waitFor(() => expect(clipboard.writeText).toHaveBeenCalledTimes(1));
    const tsv = clipboard.writeText.mock.calls[0]?.[0] ?? "";
    const lines = tsv.split("\n");
    expect(lines[0]).toBe("Team\tBugs");
    expect(lines).toHaveLength(4);
    expect(lines[3]).toContain("Total");
  });

  // UT-061
  it("Should copy the picked draft variant through $active_draft", async () => {
    render(
      <ComponentBlock
        block={cardBlock([
          {
            type: "draft",
            props: {
              kind: "email",
              body: "Hi team, short version.",
              variants: [
                { id: "short", label: "Short", body: "Hi team, short version." },
                { id: "warm", label: "Warm", body: "Hello everyone, the warm version." },
              ],
            },
          },
          {
            type: "actions",
            props: {
              items: [
                { id: "copy-draft", title: "Copy draft", kind: "copy", content: "$active_draft" },
              ],
            },
          },
        ])}
      />
    );

    fireEvent.click(screen.getByRole("button", { name: "Warm" }));
    fireEvent.click(screen.getByRole("button", { name: /Copy draft/ }));
    await waitFor(() =>
      expect(clipboard.writeText).toHaveBeenCalledWith("Hello everyone, the warm version.")
    );
  });

  it("Should hand a chosen option to the host and keep options static without one", () => {
    const onChoose = vi.fn();
    const choice: BlockNode = {
      type: "choice",
      props: {
        question: "Which release window?",
        options: [
          { id: "fri", title: "Ship Friday", recommended: true },
          { id: "mon", title: "Ship Monday" },
        ],
      },
    };
    const { unmount } = render(<ComponentBlock block={cardBlock([choice])} onChoose={onChoose} />);

    // A chord such as Command+2 belongs to the host and never answers the question.
    const second = screen.getByRole("button", { name: /Ship Monday/ });
    expect(fireEvent.keyDown(second, { key: "2", metaKey: true })).toBe(true);
    expect(onChoose).not.toHaveBeenCalled();
    fireEvent.keyDown(second, { key: "2" });
    expect(onChoose).toHaveBeenCalledExactlyOnceWith({ id: "mon", title: "Ship Monday" });

    onChoose.mockClear();
    fireEvent.click(second);
    expect(onChoose).toHaveBeenCalledExactlyOnceWith({ id: "mon", title: "Ship Monday" });

    unmount();
    render(<ComponentBlock block={cardBlock([choice])} />);
    expect(screen.queryByRole("button", { name: /Ship Monday/ })).toBeNull();
    expect(screen.getByText("Ship Monday")).toBeInTheDocument();
  });

  it("Should show host-run actions only when the daemon lists their ids", () => {
    render(
      <ComponentBlock
        availableActionIds={["assign"]}
        availableActionKinds={["tool", "url", "copy", "navigate", "prompt_session"]}
        block={cardBlock([
          {
            type: "actions",
            props: {
              items: [
                { id: "assign", title: "Assign to me", kind: "tool", tool: "assign_issue" },
                { id: "nav", title: "Open app", kind: "navigate", app: "tasks" },
                { id: "fix", title: "Ask agent", kind: "prompt_session", content: "Fix it" },
                { id: "copy", title: "Copy ID", kind: "copy", content: "ENG-1" },
              ],
            },
          },
        ])}
        onAction={vi.fn()}
      />
    );

    expect(screen.getByRole("button", { name: /Assign to me/ })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Copy ID/ })).toBeInTheDocument();
    expect(screen.queryByText("Open app")).toBeNull();
    expect(screen.queryByText("Ask agent")).toBeNull();
  });

  it("Should send the picked variant with a $active_draft prompt action", () => {
    const onAction = vi.fn();
    render(
      <ComponentBlock
        availableActionKinds={["url", "copy", "prompt_session"]}
        block={cardBlock([
          {
            type: "draft",
            props: {
              kind: "message",
              body: "Short.",
              variants: [
                { id: "short", label: "Short", body: "Short." },
                { id: "warm", label: "Warm", body: "Warm hello." },
              ],
            },
          },
          {
            type: "actions",
            props: {
              items: [
                { id: "send", title: "Send", kind: "prompt_session", content: "$active_draft" },
              ],
            },
          },
        ])}
        onAction={onAction}
      />
    );

    fireEvent.click(screen.getByRole("button", { name: "Warm" }));
    fireEvent.click(screen.getByRole("button", { name: /^Send$/ }));
    expect(onAction).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ id: "send", content: "Warm hello." }),
      { draftVariant: "warm" }
    );
  });

  it("Should link a [n] marker in sibling markdown to source n", async () => {
    const { container } = render(
      <ComponentBlock
        block={cardBlock([
          { type: "markdown", props: { content: "Retention rose after the change [2]." } },
          {
            type: "sources",
            props: {
              items: [
                {
                  id: "a",
                  title: "Pricing memo",
                  site: "notion.so",
                  url: "https://notion.so/memo",
                },
                {
                  id: "b",
                  title: "Retention report",
                  site: "metabase.io",
                  url: "https://metabase.io/r/7",
                },
              ],
            },
          },
        ])}
      />
    );

    await waitFor(() =>
      expect(container.querySelector('[data-slot="citation-marker"]')).toHaveAttribute(
        "href",
        "https://metabase.io/r/7"
      )
    );
    const marker = container.querySelector<HTMLAnchorElement>('[data-slot="citation-marker"]');
    expect(marker?.getAttribute("aria-label")).toContain("Source 2");
  });

  // Business Rule 14
  it("Should load every block image without credentials and without a referrer", () => {
    const { container } = render(
      <ComponentBlock
        block={cardBlock([
          { type: "image", props: { url: "https://cdn.example/chart.png", alt: "Chart" } },
          {
            type: "gallery",
            props: { items: [{ image: "https://cdn.example/room.png", title: "Room" }] },
          },
          {
            type: "list",
            props: {
              items: [
                { title: "Lead", lead: { kind: "image", value: "https://cdn.example/a.png" } },
              ],
            },
          },
        ])}
      />
    );

    const images = [...container.querySelectorAll("img")];
    expect(images.map(image => image.getAttribute("src"))).toEqual([
      "https://cdn.example/chart.png",
      "https://cdn.example/room.png",
      "https://cdn.example/a.png",
    ]);
    for (const image of images) {
      expect(image).toHaveAttribute("crossorigin", "anonymous");
      expect(image).toHaveAttribute("referrerpolicy", "no-referrer");
    }
  });

  it("Should use only the current host image and release it on replacement and unmount", async () => {
    const create = vi.fn(() => "blob:component-image");
    const revoke = vi.fn();
    let resolveOld!: (blob: Blob) => void;
    const pending = new Promise<Blob>(resolve => {
      resolveOld = resolve;
    });
    const loadImage = vi.fn((_url: string, _signal: AbortSignal) =>
      Promise.resolve(new Blob(["image"]))
    );
    loadImage.mockReturnValueOnce(pending);
    vi.stubGlobal("IntersectionObserver", undefined);
    vi.stubGlobal(
      "URL",
      class extends URL {
        static override createObjectURL = create;
        static override revokeObjectURL = revoke;
      }
    );
    const view = (url: string) => (
      <ComponentBlock
        loadImage={loadImage}
        block={cardBlock([{ type: "image", props: { url, alt: "Chart" } }])}
      />
    );
    try {
      const { rerender, unmount } = render(view("https://cdn.example/old.png"));
      const image = () => screen.getByAltText("Chart");
      expect(image()).not.toHaveAttribute("src");
      rerender(view("https://cdn.example/current.png"));
      expect(loadImage.mock.calls[0]?.[1].aborted).toBe(true);
      resolveOld(new Blob(["late"]));
      await waitFor(() => expect(image()).toHaveAttribute("src", "blob:component-image"));
      expect(create).toHaveBeenCalledTimes(1);
      loadImage.mockRejectedValueOnce(new Error("Not found"));
      rerender(view("https://cdn.example/missing.png"));
      expect(image()).not.toHaveAttribute("src");
      expect(revoke).toHaveBeenCalledWith("blob:component-image");

      rerender(view("https://cdn.example/final.png"));
      await waitFor(() => expect(image()).toHaveAttribute("src", "blob:component-image"));
      unmount();
      expect(revoke).toHaveBeenCalledTimes(2);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it.each(["image", "avatar"] as const)(
    "Should never reuse a revoked %s URL when a source returns during a replacement",
    async kind => {
      const revoke = vi.fn();
      const requests: string[] = [];
      vi.stubGlobal("IntersectionObserver", undefined);
      vi.stubGlobal(
        "URL",
        class extends URL {
          static override createObjectURL = vi.fn(() => "blob:first");
          static override revokeObjectURL = revoke;
        }
      );
      vi.stubGlobal(
        "Image",
        class {
          complete = true;
          naturalWidth = 1;
          set src(value: string) {
            requests.push(value);
          }
        }
      );
      let resolveNext!: (blob: Blob) => void;
      const next = new Promise<Blob>(resolve => {
        resolveNext = resolve;
      });
      const loadImage = vi
        .fn<() => Promise<Blob>>()
        .mockResolvedValueOnce(new Blob(["first"]))
        .mockReturnValueOnce(next)
        .mockRejectedValueOnce(new Error("offline"));
      const view = (url: string) => (
        <ComponentBlock
          loadImage={loadImage}
          block={cardBlock([
            kind === "image"
              ? { type: "image", props: { url, alt: "Chart" } }
              : {
                  type: "metadata",
                  props: { items: [{ label: "Owner", value: "Ana Souza", image: url }] },
                },
          ])}
        />
      );
      try {
        const first = "https://cdn.example/first.png";
        const { container, rerender } = render(view(first));
        await waitFor(() =>
          expect(container.querySelector("img")).toHaveAttribute("src", "blob:first")
        );
        rerender(view("https://cdn.example/second.png"));
        expect(revoke).toHaveBeenCalledWith("blob:first");
        requests.length = 0;
        rerender(view(first));
        await act(async () => resolveNext(new Blob(["late"])));
        expect(loadImage).toHaveBeenCalledTimes(3);
        expect(container.querySelector("img[src]")).toBeNull();
        expect(requests).not.toContain("blob:first");
        if (kind === "avatar") expect(screen.getByText("AS")).toBeVisible();
      } finally {
        vi.unstubAllGlobals();
      }
    }
  );

  it("Should request metadata, table and timeline avatars only when each avatar becomes visible", async () => {
    const observed = new Map<Element, () => void>();
    vi.stubGlobal(
      "IntersectionObserver",
      class {
        private readonly targets = new Set<Element>();
        private readonly callback: (entries: { isIntersecting: boolean }[]) => void;
        constructor(callback: (entries: { isIntersecting: boolean }[]) => void) {
          this.callback = callback;
        }
        observe(target: Element) {
          this.targets.add(target);
          observed.set(target, () => this.callback([{ isIntersecting: true }]));
        }
        disconnect() {
          for (const target of this.targets) observed.delete(target);
        }
      }
    );
    const loadImage = vi.fn((_src: string, _signal: AbortSignal) =>
      Promise.reject(new Error("offline"))
    );
    const urls = [
      "https://example.com/a",
      "https://example.com/b",
      "https://example.com/c",
    ] as const;
    try {
      const { container, unmount } = render(
        <ComponentBlock
          loadImage={loadImage}
          block={cardBlock([
            {
              type: "metadata",
              props: { items: [{ label: "Owner", value: "Ana Souza", image: urls[0] }] },
            },
            {
              type: "table",
              props: {
                columns: [{ key: "person", label: "Lead", kind: "person" }],
                rows: [{ cells: { person: { text: "Ian Cho", image: urls[1] } } }],
              },
            },
            {
              type: "timeline",
              props: {
                variant: "agenda",
                entries: [{ title: "Review", people: [{ name: "Dan Yang", image: urls[2] }] }],
              },
            },
          ])}
        />
      );
      expect(loadImage).not.toHaveBeenCalled();
      const avatars = container.querySelectorAll('[data-slot="avatar"]');
      expect(avatars).toHaveLength(3);
      for (const [index, avatar] of Array.from(avatars).entries()) {
        expect(avatar).toHaveTextContent(["AS", "IC", "DY"][index]!);
        const reveal = observed.get(avatar);
        expect(reveal).toBeDefined();
        await act(async () => reveal!());
        expect(loadImage).toHaveBeenCalledTimes(index + 1);
        expect(loadImage.mock.calls[index]?.[0]).toBe(urls[index]);
        expect(observed.has(avatar)).toBe(false);
      }
      unmount();
      expect(observed.size).toBe(0);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  // UT-042
  it("Should show the snapshot with the paused notice when live updates break", () => {
    const { container } = render(
      <ComponentBlock block={LINEAR_ISSUE} live={{ status: "paused" }} />
    );

    expect(screen.getByRole("heading", { name: "ENG-142 Fix login redirect" })).toBeInTheDocument();
    expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "50");
    expect(screen.getByText("Live updates paused")).toBeInTheDocument();
    expect(screen.queryByText("Live", { exact: true })).not.toBeInTheDocument();
    expect(container.querySelector('[data-slot="component-block-root"]')).toHaveAttribute(
      "data-live",
      "paused"
    );
  });
});

describe("ComponentBlockNotice", () => {
  // UT-041
  it.each<[ComponentBlockErrorCode, string]>([
    [
      "component_render_timeout",
      "Couldn't show Linear issue: the extension didn't respond in time.",
    ],
    [
      "component_extension_unavailable",
      "Couldn't show Linear issue: the extension didn't respond in time.",
    ],
    [
      "component_block_invalid",
      "Couldn't show Linear issue: the extension returned an invalid component.",
    ],
    ["component_extension_inactive", "Couldn't show Linear issue: the extension is disabled."],
    ["component_render_interrupted", "Couldn't show Linear issue: rendering was interrupted."],
  ])("Should explain %s in one sentence", (code, sentence) => {
    const { container } = render(<ComponentBlockNotice code={code} title="Linear issue" />);
    expect(container.querySelector('[data-slot="component-block-notice"]')).toHaveTextContent(
      sentence
    );
  });
});
