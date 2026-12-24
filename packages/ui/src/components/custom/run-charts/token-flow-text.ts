import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_run_charts";

import { formatChartCount, formatChartNames, formatChartShare } from "./shared/format";
import { flowParts, type FlowGraph, type FlowNode } from "./token-flow-model";

/** The accessible name of a card: its tokens, its share, and where the tokens go or come from. */
export function describeFlowNode(graph: FlowGraph, node: FlowNode, locale: Locale): string {
  const summary = m.ui_run_charts_tokens_node(
    {
      name: node.label,
      tokens: formatChartCount(node.tokens, locale),
      share: formatChartShare(node.tokens, graph.total, locale),
    },
    { locale }
  );
  const side = node.column === 2 ? "from" : "to";
  const list = formatChartNames(
    flowParts(graph, node.key, side).map(
      part => `${part.node.label} ${formatChartCount(part.tokens, locale)}`
    ),
    locale
  );
  return side === "from"
    ? m.ui_run_charts_tokens_node_from({ summary, list }, { locale })
    : m.ui_run_charts_tokens_node_to({ summary, list }, { locale });
}
