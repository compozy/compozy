import type {
  OpenUIComponentDescriptor,
  OpenUIFenceHost,
  OpenUILibrary,
} from "../component-block/openui/types";
import type { TranscriptBlock } from "../component-block/types";

type Arg = [name: string, type: string | string[]];

function definition(args: Arg[], required: string[] = []) {
  return {
    type: "object",
    properties: Object.fromEntries(args.map(([name, type]) => [name, { type }])),
    required,
  };
}

const LINEAR_ISSUE_CARD: OpenUIComponentDescriptor = {
  openuiName: "Ext_Linear_IssueCard",
  id: "ext.linear.issue_card",
  title: "Linear issue",
  status: "ok",
};

/** A subset of the daemon library: the built-ins these stories call and one extension. */
export const OPENUI_LIBRARY: OpenUILibrary = {
  root: "Card",
  schema: {
    $defs: {
      Card: definition([
        ["title", "string"],
        ["children", "array"],
        ["subtitle", "string"],
        ["icon", "string"],
        ["badge", "object"],
      ]),
      Stack: definition(
        [
          ["direction", "string"],
          ["gap", "string"],
          ["children", "array"],
          ["columns", "number"],
        ],
        ["direction", "gap"]
      ),
      Text: definition(
        [
          ["content", "string"],
          ["tone", "string"],
        ],
        ["content"]
      ),
      Stat: definition(
        [
          ["label", "string"],
          ["value", ["string", "number"]],
        ],
        ["label", "value"]
      ),
      Table: definition(
        [
          ["columns", "array"],
          ["rows", "array"],
          ["totals", ["object", "array"]],
          ["highlight", "number"],
        ],
        ["columns", "rows"]
      ),
      Link: definition(
        [
          ["title", "string"],
          ["url", "string"],
        ],
        ["title", "url"]
      ),
      Ext_Linear_IssueCard: definition([["issue_id", "string"]], ["issue_id"]),
    },
  },
  components: [LINEAR_ISSUE_CARD],
};

export const RELEASE_FENCE = [
  'root = Card("Release v0.9.4", [stats, Text("Two Linear issues remain open before the tag."), issue, Link("Open release checklist", "https://github.com/compozy/compozy/releases")])',
  'stats = Stack("horizontal", "md", [Stat("Unit tests", "98%"), Stat("Coverage", "84%"), Stat("Open issues", 2)])',
  'issue = Ext_Linear_IssueCard("COMP-2481")',
].join("\n");

export const MALFORMED_FENCE = 'root = Card("Release v0.9.4", [Stat("Unit tests", "98%"';

export const POSITIONAL_TABLE_FENCE = [
  'root = Card("Preparar fechamento comercial", [steps])',
  'steps = Table(["Etapa", "Situação"], [["Identificar cliente", "Concluída"], ["Preparar contrato", "Aguardando revisão"]])',
].join("\n");

export const BAR_ALIGNMENT_FENCE = [
  'root = Card("Release checks", [metrics])',
  'metrics = Table([{key: "passed", label: "Checks passed", kind: "bar", align: "left"}, {key: "total", label: "Total checks", kind: "bar", align: "right"}], [[18, 24], [15, 22]])',
].join("\n");

export const RENDER_FAILURE_HOST: OpenUIFenceHost = {
  library: OPENUI_LIBRARY,
  ActionScope: () => {
    throw new Error("Fixture render failed");
  },
};

export const LINEAR_ISSUE_BLOCK: TranscriptBlock = {
  block: "v1",
  footer: "From Linear",
  root: {
    type: "card",
    props: {
      title: "COMP-2481 Checkout retry backoff",
      subtitle: "Cycle 42 · Ana Souza",
      badge: { label: "In progress", tone: "info" },
    },
    children: [
      {
        type: "text",
        props: { content: "Retry backoff doubles the wait after each failed payment submit." },
      },
    ],
  },
};

export const SETTLED_HOST: OpenUIFenceHost = {
  library: OPENUI_LIBRARY,
  snapshots: [
    {
      fenceIndex: 0,
      nodePath: "root/2",
      openuiName: "Ext_Linear_IssueCard",
      componentId: "ext.linear.issue_card",
      title: "Linear issue",
      status: "ok",
      block: LINEAR_ISSUE_BLOCK,
    },
  ],
  provenance: () => ({ extensionTitle: "Linear", componentId: "ext.linear.issue_card" }),
};

export const PENDING_HOST: OpenUIFenceHost = {
  library: OPENUI_LIBRARY,
  resolveExtensionNode: () => new Promise(() => {}),
  provenance: () => ({ extensionTitle: "Linear", componentId: "ext.linear.issue_card" }),
};

export const INACTIVE_HOST: OpenUIFenceHost = {
  library: {
    ...OPENUI_LIBRARY,
    components: [{ ...LINEAR_ISSUE_CARD, status: "extension_inactive" }],
  },
};
