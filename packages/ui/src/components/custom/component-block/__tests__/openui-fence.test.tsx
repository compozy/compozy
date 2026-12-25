import { act, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { StreamMarkdown } from "../../stream-markdown";
import { OpenUIFence } from "../openui-fence";
import { convertOpenUITree, type ConvertContext } from "../openui/convert";
import { parseOpenUIFence, type ElementNode } from "../openui/parse";
import type {
  OpenUIComponentDescriptor,
  OpenUIFenceHost,
  OpenUILibrary,
  OpenUIResolveExtensionNode,
  OpenUIResolveResult,
  OpenUISnapshot,
} from "../openui/types";
import type { ActionKind, BlockActionHandler, TranscriptBlock } from "../types";

const runtime = vi.hoisted(() => ({
  createQueryManager: vi.fn(),
  createStore: vi.fn(),
}));

vi.mock("@openuidev/lang-core", async importOriginal => {
  const actual = await importOriginal<typeof import("@openuidev/lang-core")>();
  return {
    ...actual,
    createQueryManager: runtime.createQueryManager,
    createStore: runtime.createStore,
  };
});

type Signature = [name: string, type: string | string[]][];

/** A subset of the daemon built-ins (`internal/components/openui_builtins.go`). */
const BUILTINS: Record<string, { args: Signature; required: string[] }> = {
  Card: {
    args: [
      ["title", "string"],
      ["children", "array"],
      ["subtitle", "string"],
      ["icon", "string"],
      ["badge", "object"],
    ],
    required: [],
  },
  Stack: {
    args: [
      ["direction", "string"],
      ["gap", "string"],
      ["children", "array"],
      ["columns", "number"],
    ],
    required: ["direction", "gap"],
  },
  Text: {
    args: [
      ["content", "string"],
      ["tone", "string"],
      ["weight", "string"],
    ],
    required: ["content"],
  },
  Stat: {
    args: [
      ["label", "string"],
      ["value", ["string", "number"]],
    ],
    required: ["label", "value"],
  },
  Image: {
    args: [
      ["url", "string"],
      ["alt", "string"],
    ],
    required: ["url", "alt"],
  },
  Chart: {
    args: [
      ["kind", "string"],
      ["labels", "array"],
      ["series", "array"],
    ],
    required: ["kind", "labels", "series"],
  },
  Table: {
    args: [
      ["columns", "array"],
      ["rows", "array"],
      ["totals", ["object", "array"]],
      ["highlight", "number"],
    ],
    required: ["columns", "rows"],
  },
  Metadata: { args: [["items", "array"]], required: ["items"] },
  Breakdown: { args: [["items", "array"]], required: ["items"] },
  List: { args: [["items", "array"]], required: ["items"] },
  Timeline: {
    args: [
      ["variant", "string"],
      ["entries", "array"],
    ],
    required: ["variant", "entries"],
  },
  Gallery: { args: [["items", "array"]], required: ["items"] },
  Draft: {
    args: [
      ["kind", "string"],
      ["body", "string"],
      ["fields", "array"],
    ],
    required: ["kind", "body"],
  },
  Sources: { args: [["items", "array"]], required: ["items"] },
  Choice: {
    args: [
      ["question", "string"],
      ["options", "array"],
    ],
    required: ["question", "options"],
  },
  Progress: {
    args: [
      ["value", ["number", "null"]],
      ["label", "string"],
      ["tone", "string"],
      ["segments", "array"],
    ],
    required: ["value"],
  },
  Actions: { args: [["items", "array"]], required: ["items"] },
  Link: {
    args: [
      ["title", "string"],
      ["url", "string"],
    ],
    required: ["title", "url"],
  },
  Copy: {
    args: [
      ["title", "string"],
      ["text", "string"],
    ],
    required: ["title", "text"],
  },
};

function definition(args: Signature, required: string[]) {
  return {
    type: "object",
    properties: Object.fromEntries(args.map(([name, type]) => [name, { type }])),
    required,
  };
}

const ISSUE_CARD: OpenUIComponentDescriptor = {
  openuiName: "Ext_Linear_IssueCard",
  id: "ext.linear.issue_card",
  title: "Linear issue",
  status: "ok",
};

function library(
  extensions: Record<string, unknown> = {},
  components: OpenUIComponentDescriptor[] = []
): OpenUILibrary {
  const defs: Record<string, unknown> = {};
  for (const [name, { args, required }] of Object.entries(BUILTINS)) {
    defs[name] = definition(args, required);
  }
  return { root: "Card", schema: { $defs: { ...defs, ...extensions } }, components };
}

const LINEAR_LIBRARY = library(
  { Ext_Linear_IssueCard: definition([["issue_id", "string"]], ["issue_id"]) },
  [ISSUE_CARD]
);

function issueBlock(title: string): TranscriptBlock {
  return {
    block: "v1",
    footer: "From Linear",
    root: {
      type: "card",
      props: { title },
      children: [{ type: "text", props: { content: "Open" } }],
    },
  };
}

function resolver(
  result: OpenUIResolveResult | ((issue: unknown) => OpenUIResolveResult)
): ReturnType<typeof vi.fn<OpenUIResolveExtensionNode>> {
  return vi.fn<OpenUIResolveExtensionNode>(request =>
    Promise.resolve(typeof result === "function" ? result(request.props.issue_id) : result)
  );
}

function host(overrides: Partial<OpenUIFenceHost> = {}): OpenUIFenceHost {
  return { library: LINEAR_LIBRARY, ...overrides };
}

const ALL_ACTION_KINDS: readonly ActionKind[] = [
  "tool",
  "url",
  "copy",
  "navigate",
  "prompt_session",
  "handler",
];

/** A host action scope that runs every kind and records the block ids it wraps. */
function actionScope(onAction: BlockActionHandler, scopedIds: (string | null)[] = []) {
  const ActionScope: NonNullable<OpenUIFenceHost["ActionScope"]> = ({
    blockId,
    block,
    children,
  }) => {
    scopedIds.push(blockId);
    return children(
      { onAction, availableActionKinds: ALL_ACTION_KINDS },
      { block, live: { status: "none" } }
    );
  };
  return ActionScope;
}

const ISSUE_FENCE = [
  'root = Card("Release v0.9.4", [Text("Two issues remain."), issue])',
  'issue = Ext_Linear_IssueCard("ENG-142")',
].join("\n");

function snapshot(nodePath: string, title: string): OpenUISnapshot {
  return {
    fenceIndex: 0,
    nodePath,
    openuiName: "Ext_Linear_IssueCard",
    componentId: "ext.linear.issue_card",
    title: "Linear issue",
    status: "ok",
    block: issueBlock(title),
  };
}

/** A fence with `count` Linear issue nodes named `{prefix}-1` … `{prefix}-{count}`. */
function issueFence(title: string, prefix: string, count: number): string {
  const ids = Array.from({ length: count }, (_, index) => `${prefix}-${index + 1}`);
  return [
    `root = Card("${title}", [${ids.map((_, index) => `i${index}`).join(", ")}])`,
    ...ids.map((id, index) => `i${index} = Ext_Linear_IssueCard("${id}")`),
  ].join("\n");
}

/** Slot structure and text of a render; generated ids differ between two mounts. */
function renderedShape(container: HTMLElement) {
  const slots = Array.from(container.querySelectorAll("[data-slot]"), element =>
    element.getAttribute("data-slot")
  );
  return { slots, text: container.textContent };
}

describe("OpenUIFence", () => {
  it("renders positional table rows and keeps empty cells in their original columns", () => {
    const code = [
      'root = Card("Preparar fechamento comercial", [steps])',
      'steps = Table(["Etapa", "Situação"], [["Identificar cliente", "Concluída"], ["Preparar contrato", "Aguardando revisão"], [null, true], [0, "Pendente"]], ["Total", 4])',
    ].join("\n");
    render(<OpenUIFence code={code} host={host()} />);

    const table = within(screen.getByRole("table"));
    expect(table.getByRole("columnheader", { name: "Etapa" })).toBeVisible();
    expect(table.getByRole("columnheader", { name: "Situação" })).toBeVisible();
    expect(table.getByRole("row", { name: "Identificar cliente Concluída" })).toBeVisible();
    expect(table.getByRole("row", { name: "Preparar contrato Aguardando revisão" })).toBeVisible();
    const blank = within(table.getByRole("row", { name: "true" })).getAllByRole("cell");
    expect(blank[0]).toBeEmptyDOMElement();
    expect(blank[1]).toHaveTextContent("true");
    expect(table.getByRole("row", { name: "0 Pendente" })).toBeVisible();
    expect(table.getByRole("row", { name: "Total 4" })).toBeVisible();
  });

  it("renders keyed tables with SDK column alignment and skips empty rows", () => {
    const code = [
      'root = Card("Review", [steps])',
      'steps = Table([{key: "stage", label: "Stage", align: "right"}], [null, {cells: {stage: "Done"}}, null], {cells: {stage: "Total"}})',
    ].join("\n");
    render(<OpenUIFence code={code} host={host()} />);

    const table = within(screen.getByRole("table"));
    expect(table.getByRole("columnheader", { name: "Stage" })).toBeVisible();
    expect(table.getByRole("cell", { name: "Done" })).toBeVisible();
    expect(table.getByRole("cell", { name: "Total" })).toBeVisible();
  });

  it("keeps the highlight on its original row when an empty row is skipped", () => {
    const code = 'root = Card("Review", [Table(["Owner"], [null, ["Ada"], ["Grace"]], null, 1)])';
    render(<OpenUIFence code={code} host={host()} />);

    const table = within(screen.getByRole("table"));
    expect(table.getByRole("row", { name: "Ada" })).toHaveAttribute("data-highlighted", "true");
    expect(table.getByRole("row", { name: "Grace" })).not.toHaveAttribute("data-highlighted");
  });

  it("keeps a later fence visible when an earlier fence contains a malformed element", () => {
    const transcript = [
      "```openui",
      'root = Card("Earlier fence", [{type: "element", typeName: "Text"}])',
      "```",
      "",
      "```openui",
      'root = Card("Later fence", [Text("Still visible")])',
      "```",
    ].join("\n");
    render(<StreamMarkdown openUI={host()}>{transcript}</StreamMarkdown>);

    expect(screen.getByRole("heading", { name: "Earlier fence" })).toBeVisible();
    expect(screen.getByRole("heading", { name: "Later fence" })).toBeVisible();
    expect(screen.getByText("Still visible")).toBeVisible();
  });

  it("shows fence source when host rendering fails and preserves surrounding prose", () => {
    const ActionScope: NonNullable<OpenUIFenceHost["ActionScope"]> = () => {
      throw new Error("Fixture render failed");
    };
    const code = 'root = Card("Sample card")';
    const onCaughtError = vi.fn();
    const { container } = render(
      <StreamMarkdown openUI={host({ ActionScope })}>
        {["Before the fence.", "", "```openui", code, "```", "", "After the fence."].join("\n")}
      </StreamMarkdown>,
      { onCaughtError }
    );

    expect(screen.getByText("Before the fence.")).toBeVisible();
    expect(screen.getByText("After the fence.")).toBeVisible();
    expect(onCaughtError).toHaveBeenCalled();
    expect(container.querySelector("code")).toHaveTextContent(code);
    expect(screen.queryByRole("heading", { name: "Sample card" })).not.toBeInTheDocument();
  });

  it("UT-028: renders the root while streaming and settles on the full-text render", () => {
    const lines = [
      'root = Card("Release v0.9.4", [stats, note])',
      'stats = Stack("horizontal", "md", [Stat("Unit tests", "98%"), Stat("Coverage", "84%")])',
      'note = Text("Ready after two fixes.")',
    ];
    const fenceHost = host();
    const streamed = render(
      <OpenUIFence code={lines[0] ?? ""} complete={false} host={fenceHost} />
    );
    expect(screen.getByRole("heading", { name: "Release v0.9.4" })).toBeInTheDocument();

    for (let count = 2; count <= lines.length; count += 1) {
      const code = lines.slice(0, count).join("\n");
      streamed.rerender(
        <OpenUIFence code={code} complete={count === lines.length} host={fenceHost} />
      );
    }
    expect(screen.getByText("Unit tests")).toBeInTheDocument();
    expect(screen.getByText("Ready after two fixes.")).toBeInTheDocument();
    const streamedShape = renderedShape(streamed.container);
    streamed.unmount();

    const whole = render(<OpenUIFence code={lines.join("\n")} host={fenceHost} />);
    expect(renderedShape(whole.container)).toEqual(streamedShape);
  });

  it("keeps completed facts and table rows visible during a partial update", () => {
    const fenceHost = host();
    const root = 'root = Card("Summary", [facts, steps])';
    const facts = 'facts = Metadata([{label: "Owner", value: "Ada"}])';
    const steps = 'steps = Table(["Stage", "Status"], [["Review", "Done"]])';
    const { rerender } = render(
      <OpenUIFence code={[root, facts, steps].join("\n")} complete={false} host={fenceHost} />
    );

    rerender(
      <OpenUIFence
        code={[root, facts, 'steps = Table(["Stage", "Status"], [["Review", "Done"], ["Ship"'].join(
          "\n"
        )}
        complete={false}
        host={fenceHost}
      />
    );
    expect(screen.getByRole("row", { name: "Review Done" })).toBeVisible();

    rerender(
      <OpenUIFence
        code={[
          root,
          steps,
          'facts = Metadata([{label: "Owner", value: "Ada"}, {label: "Version"',
        ].join("\n")}
        complete={false}
        host={fenceHost}
      />
    );
    expect(screen.getByText("Ada")).toBeVisible();
    expect(screen.getByRole("row", { name: "Review Done" })).toBeVisible();
  });

  it("UT-029: falls back to an openui code block when the finished fence does not parse", () => {
    const { container } = render(<OpenUIFence code="root = Card(" host={host()} />);

    expect(container.querySelector('[data-slot="component-block"]')).toBeNull();
    expect(container.querySelector('[data-slot="code-block-language"]')).toHaveTextContent(
      "openui"
    );
    expect(container.querySelector('[data-slot="code-block-pre"]')).toHaveTextContent(
      "root = Card("
    );
  });

  it("UT-030: drops an unknown component and renders the rest of root", () => {
    const code = ['root = Card("Release", [x, Text("Still here")])', 'x = Unknown("a")'].join("\n");
    const { container } = render(<OpenUIFence code={code} host={host()} />);

    expect(screen.getByText("Still here")).toBeInTheDocument();
    expect(container).not.toHaveTextContent("Unknown");
    expect(container.querySelector('[data-slot="code-block"]')).toBeNull();
  });

  it("UT-031: resolves an extension node once and shows a skeleton until it resolves", async () => {
    let finish: (result: OpenUIResolveResult) => void = () => {};
    const resolveExtensionNode = vi.fn<OpenUIResolveExtensionNode>(
      () =>
        new Promise(resolve => {
          finish = resolve;
        })
    );
    const fenceHost = host({ resolveExtensionNode });
    const view = render(<OpenUIFence code={ISSUE_FENCE} host={fenceHost} />);
    for (let index = 0; index < 5; index += 1) {
      view.rerender(<OpenUIFence code={ISSUE_FENCE} host={fenceHost} />);
    }

    expect(screen.getByText("Two issues remain.")).toBeInTheDocument();
    expect(screen.getByText("Loading Linear issue")).toBeInTheDocument();
    expect(resolveExtensionNode).toHaveBeenCalledTimes(1);
    expect(resolveExtensionNode).toHaveBeenCalledWith({
      fenceIndex: 0,
      nodePath: "root/1",
      openuiName: "Ext_Linear_IssueCard",
      component: "ext.linear.issue_card",
      props: { issue_id: "ENG-142" },
    });

    await act(async () => finish({ kind: "block", block: issueBlock("ENG-142 Fix login") }));
    expect(screen.getByRole("heading", { name: "ENG-142 Fix login" })).toBeInTheDocument();
    expect(screen.queryByText("Loading Linear issue")).toBeNull();
    expect(resolveExtensionNode).toHaveBeenCalledTimes(1);
  });

  it("UT-032: resolves 20 extension nodes and shows the limit row for the 21st", async () => {
    const ids = Array.from({ length: 21 }, (_, index) => `ENG-${index + 1}`);
    const code = [
      `root = Card("Cycle 42", [${ids.map((_, index) => `i${index}`).join(", ")}])`,
      ...ids.map((id, index) => `i${index} = Ext_Linear_IssueCard("${id}")`),
    ].join("\n");
    const resolveExtensionNode = resolver(issue => ({
      kind: "block",
      block: issueBlock(String(issue)),
    }));
    render(<OpenUIFence code={code} host={host({ resolveExtensionNode })} />);

    await waitFor(() => expect(screen.getByRole("heading", { name: "ENG-20" })).toBeVisible());
    expect(resolveExtensionNode).toHaveBeenCalledTimes(20);
    expect(screen.queryByRole("heading", { name: "ENG-21" })).toBeNull();
    expect(screen.getAllByText("Component not shown (limit reached)")).toHaveLength(1);
  });

  it("keeps the 20-node limit for the first nodes of the message across fences", async () => {
    const first = issueFence("Cycle 42", "A", 15);
    const second = issueFence("Cycle 43", "B", 15);
    const resolveExtensionNode = resolver(issue => ({
      kind: "block",
      block: issueBlock(String(issue)),
    }));
    const fenceHost = host({ resolveExtensionNode, messageFences: [first, second] });
    render(
      <>
        <OpenUIFence code={first} fenceIndex={0} host={fenceHost} />
        <OpenUIFence code={second} fenceIndex={1} host={fenceHost} />
      </>
    );

    await waitFor(() => expect(screen.getByRole("heading", { name: "B-5" })).toBeVisible());
    expect(screen.getByRole("heading", { name: "A-15" })).toBeVisible();
    expect(resolveExtensionNode).toHaveBeenCalledTimes(20);
    const secondFence = resolveExtensionNode.mock.calls.filter(
      ([request]) => request.fenceIndex === 1
    );
    expect(secondFence).toHaveLength(5);
    expect(screen.queryByRole("heading", { name: "B-6" })).toBeNull();
    expect(screen.getAllByText("Component not shown (limit reached)")).toHaveLength(10);
  });

  it("gives two identical fences of one document their own fence indexes", async () => {
    const fence = ["```openui", ISSUE_FENCE, "```"].join("\n");
    const resolveExtensionNode = resolver({ kind: "block", block: issueBlock("ENG-142") });
    render(
      <StreamMarkdown openUI={host({ resolveExtensionNode })}>
        {["Before the release:", fence, "After the release:", fence].join("\n\n")}
      </StreamMarkdown>
    );

    await waitFor(() => expect(resolveExtensionNode).toHaveBeenCalledTimes(2));
    const indexes = resolveExtensionNode.mock.calls.map(([request]) => request.fenceIndex);
    expect([...indexes].sort((a, b) => a - b)).toEqual([0, 1]);
    expect(screen.getAllByRole("heading", { name: "ENG-142" })).toHaveLength(2);
  });

  it("prefers the active descriptor when an inactive extension declares the same name", async () => {
    const shadowed = library(
      { Ext_Linear_IssueCard: definition([["issue_id", "string"]], ["issue_id"]) },
      [
        ISSUE_CARD,
        {
          ...ISSUE_CARD,
          id: "ext.linear1x.issue_card",
          title: "Old Linear issue",
          status: "extension_inactive",
        },
      ]
    );
    const resolveExtensionNode = resolver({
      kind: "block",
      block: issueBlock("ENG-142 Fix login"),
    });
    render(
      <OpenUIFence code={ISSUE_FENCE} host={host({ library: shadowed, resolveExtensionNode })} />
    );

    await waitFor(() =>
      expect(screen.getByRole("heading", { name: "ENG-142 Fix login" })).toBeVisible()
    );
    expect(resolveExtensionNode).toHaveBeenCalledWith(
      expect.objectContaining({
        component: "ext.linear.issue_card",
        props: { issue_id: "ENG-142" },
      })
    );
    expect(screen.queryByText(/the extension is disabled/)).toBeNull();
  });

  it("UT-033: renders an agent Link as a link and drops a Tool action", () => {
    // Deviation: url actions run in the renderer (S3a `ActionsNodeView`), so the link is an
    // anchor that opens the URL instead of an `onAction({ kind: "url" })` callback.
    const onAction = vi.fn();
    const code = [
      'root = Card("Links", [Text("Body"), Link("Open", "https://a.b"), Tool("x")])',
    ].join("\n");
    const { container } = render(
      <OpenUIFence code={code} host={host({ ActionScope: actionScope(onAction) })} />
    );

    const link = screen.getByRole("link", { name: /Open/ });
    expect(link).toHaveAttribute("href", "https://a.b");
    expect(link).toHaveAttribute("target", "_blank");
    expect(container).not.toHaveTextContent("Tool");
    expect(screen.getAllByRole("link")).toHaveLength(1);
    expect(screen.queryByRole("button", { name: "x" })).toBeNull();
    expect(onAction).not.toHaveBeenCalled();
  });

  it("UT-034: renders no image element for a non-https image", () => {
    const code = 'root = Card("Shot", [Image("http://a/b.png", "alt"), Text("Caption")])';
    const { container } = render(<OpenUIFence code={code} host={host()} />);

    expect(screen.getByText("Caption")).toBeInTheDocument();
    expect(container.querySelector("img")).toBeNull();
  });

  it("ignores an action with a malformed element ID and keeps valid fence content", () => {
    const code = [
      'root = Card("Links", [bad, Text("Body"), Link("Open", "https://a.b")])',
      'bad = {type: "element", typeName: "Copy", props: {title: "Invalid", text: "Example"}, componentId: {toString: "invalid"}}',
    ].join("\n");
    render(<OpenUIFence code={code} host={host()} />);

    expect(screen.getByRole("heading", { name: "Links" })).toBeVisible();
    expect(screen.getByText("Body")).toBeVisible();
    expect(screen.getByRole("link", { name: "Open" })).toBeVisible();
    expect(screen.queryByRole("button", { name: "Invalid" })).not.toBeInTheDocument();
  });

  it("UT-043: replays a snapshot after the extension left the library", () => {
    const resolveExtensionNode = resolver({ kind: "dropped" });
    render(
      <OpenUIFence
        code={ISSUE_FENCE}
        host={host({
          library: library(),
          snapshots: [snapshot("root/1", "ENG-142 Fix login redirect")],
          resolveExtensionNode,
        })}
      />
    );

    expect(screen.getByRole("heading", { name: "ENG-142 Fix login redirect" })).toBeVisible();
    expect(resolveExtensionNode).not.toHaveBeenCalled();
  });

  it("wraps the fence card and each persisted extension render in the host action scope", () => {
    const scopedIds: (string | null)[] = [];
    render(
      <OpenUIFence
        code={ISSUE_FENCE}
        host={host({
          library: library(),
          snapshots: [{ ...snapshot("root/1", "ENG-142 Fix login redirect"), blockId: "cb_1" }],
          ActionScope: actionScope(vi.fn(), scopedIds),
        })}
      />
    );

    expect(screen.getByRole("heading", { name: "ENG-142 Fix login redirect" })).toBeVisible();
    expect(new Set(scopedIds)).toEqual(new Set([null, "cb_1"]));
  });

  it.each(["active", "removed"] as const)(
    "names the extension of a nested render when the extension is %s",
    status => {
      render(
        <OpenUIFence
          code={ISSUE_FENCE}
          host={host({
            snapshots: [snapshot("root/1", "ENG-142 Fix login redirect")],
            provenance: () => ({ extensionTitle: "Linear", status }),
          })}
        />
      );

      expect(screen.getByRole("img", { name: "From Linear" })).toBeInTheDocument();
    }
  );

  it("UT-044: replays a snapshot through an incompatible schema and drops an unsnapshotted node", () => {
    const incompatible = library(
      { Ext_Linear_IssueCard: definition([["issue", "object"]], ["issue"]) },
      [ISSUE_CARD]
    );
    const code = [
      'root = Card("Release v0.9.4", [Text("Two issues remain."), first, second])',
      'first = Ext_Linear_IssueCard("ENG-142")',
      'second = Ext_Linear_IssueCard("ENG-999")',
    ].join("\n");
    const resolveExtensionNode = resolver({ kind: "dropped" });
    const { container } = render(
      <OpenUIFence
        code={code}
        host={host({
          library: incompatible,
          snapshots: [snapshot("root/1", "ENG-142 Fix login redirect")],
          resolveExtensionNode,
        })}
      />
    );

    expect(screen.getByRole("heading", { name: "ENG-142 Fix login redirect" })).toBeVisible();
    expect(container).not.toHaveTextContent("ENG-999");
    expect(screen.queryByRole("status")).toBeNull();
    expect(resolveExtensionNode).not.toHaveBeenCalled();
  });

  it("UT-049: keeps OpenUI runtime features inert", () => {
    const onAction = vi.fn();
    const resolveExtensionNode = resolver({ kind: "dropped" });
    const code = [
      'root = Card("Inert", [Text("Built-in stays"), Button("Go", @ToAssistant("hi")), Button("Run", @Run(q)), Button("Web", @OpenUrl("https://a.b"))])',
      'q = Query("ext__fixture__get_issue", {})',
      'm = Mutation("ext__fixture__close_issue", {})',
      "$count = 0",
    ].join("\n");
    const { container } = render(
      <OpenUIFence
        code={code}
        host={host({ ActionScope: actionScope(onAction), resolveExtensionNode })}
      />
    );

    expect(screen.getByText("Built-in stays")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Go|Run|Web/ })).toBeNull();
    expect(container).not.toHaveTextContent("ext__fixture");
    expect(onAction).not.toHaveBeenCalled();
    expect(resolveExtensionNode).not.toHaveBeenCalled();
    expect(runtime.createQueryManager).not.toHaveBeenCalled();
    expect(runtime.createStore).not.toHaveBeenCalled();
  });

  it("shows the disabled-extension notice inside the fence card", () => {
    const inactive = library({}, [
      { ...ISSUE_CARD, status: "extension_inactive", title: "Sentry error" },
    ]);
    const resolveExtensionNode = resolver({ kind: "dropped" });
    render(
      <OpenUIFence code={ISSUE_FENCE} host={host({ library: inactive, resolveExtensionNode })} />
    );

    expect(screen.getByText(/unavailable: the extension is disabled\./)).toBeInTheDocument();
    expect(screen.getByText("Sentry error")).toBeInTheDocument();
    expect(resolveExtensionNode).not.toHaveBeenCalled();
  });
});

describe("convertOpenUITree", () => {
  const lib = library();
  const context: ConvertContext = {
    isExtension: () => false,
    definition: name => lib.schema.$defs?.[name] as ReturnType<ConvertContext["definition"]>,
  };

  it.each([
    'Metadata([{label: "Count", value: {count: 2}}])',
    'Table([{key: "state", label: "State"}], [{cells: "Done"}])',
    'Table(["A", null, "C"], [["a", "b"]])',
    'Chart("bar", ["Mon"], [{label: "Runs", values: 7}])',
    'Chart("bar", ["Mon", null, "Wed"], [{label: "Runs", values: [10, 20, 30]}])',
    'Chart("bar", ["Mon", "Tue"], [{label: "Runs", values: [10]}])',
    'Breakdown([{label: {text: "North"}, value: 2}])',
    'List([{title: {text: "Review"}}])',
    'Timeline("steps", [{title: ["Review"]}])',
    'Gallery([{image: {src: "https://example.com/a.png"}, title: "Review"}])',
    'Sources([{id: "s", title: "Source", site: {name: "Example"}, url: "https://example.com"}])',
    'Choice("Proceed?", [{id: "yes", title: {text: "Yes"}}])',
  ])("drops malformed nested data in %s and keeps the valid sibling", call => {
    const parsed = parseOpenUIFence(`root = Card("Summary", [${call}, Text("Kept")])`, lib, []);
    const tree = convertOpenUITree(parsed.root as ElementNode, context);

    expect(tree.root).toMatchObject({
      type: "card",
      children: [{ type: "text", props: { content: "Kept" } }],
    });
  });

  it("retains readable content when optional hints use unsupported values", () => {
    const code = [
      'root = Card("Summary", [body, facts, steps], null, null, {label: "Draft", tone: "green"})',
      'body = Stack("row", "md", [Text("Kept", null, "bold")])',
      'facts = Metadata([{label: "Files", value: 12}])',
      'steps = Table(["Year", 2026], [["Ready", true]])',
    ].join("\n");
    render(<OpenUIFence code={code} host={host()} />);

    expect(screen.getByRole("heading", { name: "Summary" })).toBeVisible();
    expect(screen.getByText("Kept")).toBeVisible();
    expect(screen.getByText("Draft")).toBeVisible();
    expect(screen.getByText("12")).toBeVisible();
    expect(screen.getByRole("columnheader", { name: "2026" })).toBeVisible();
    expect(screen.getByRole("row", { name: "Ready true" })).toBeVisible();
  });

  it("drops a positional table if the parser removes a cell reference", () => {
    const code = [
      'root = Card("Summary", [Table(["Owner", "Status"], [[owner, "Done"]]), Text("Kept")])',
      "owner = null",
    ].join("\n");
    const parsed = parseOpenUIFence(code, lib, []);
    const tree = convertOpenUITree(parsed.root as ElementNode, context);

    expect(tree.root).toMatchObject({
      type: "card",
      children: [{ type: "text", props: { content: "Kept" } }],
    });
  });

  // Greptile P1 on PR #2219: chart values mark missing data with `null`, so a removed or `null`
  // entry must not move later values under the wrong label.
  it("keeps every position of a numeric array and drops null object keys and list entries", () => {
    const code = [
      'root = Card("Runs", [Chart("bar", ["Mon", "Tue", "Wed", "Thu"], series)])',
      "series = [runs, builds, empty, null]",
      'runs = {label: "Runs", values: [10, null, 30, $day], tone: null}',
      'builds = {label: "Builds", values: [1, Text("x"), 3, 4]}',
      'empty = {label: "Empty", values: [null, null, null, null]}',
      "$day = 20",
    ].join("\n");
    const parsed = parseOpenUIFence(code, lib, []);
    const tree = convertOpenUITree(parsed.root as ElementNode, context);

    expect(tree.root).toEqual({
      type: "card",
      props: { title: "Runs" },
      children: [
        {
          type: "chart",
          props: {
            kind: "bar",
            labels: ["Mon", "Tue", "Wed", "Thu"],
            series: [
              { label: "Runs", values: [10, null, 30, null] },
              { label: "Builds", values: [1, null, 3, 4] },
              { label: "Empty", values: [null, null, null, null] },
            ],
          },
        },
      ],
    });
  });
});
