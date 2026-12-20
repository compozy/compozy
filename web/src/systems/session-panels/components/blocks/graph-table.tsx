import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@compozy/ui";
import { ArrowRight } from "@compozy/ui/icons";
import { formatGraphWeight } from "../../lib/panel-format";
import { panelGraphNodeTitle, type PanelGraphLink } from "../../lib/panel-graph-links";
import type { PanelNode } from "../../types";

export function GraphTable({
  label,
  nodes,
  links,
  selectedKey,
  onSelect,
}: {
  label: string;
  nodes: readonly PanelNode[];
  links: readonly PanelGraphLink[];
  selectedKey: string | null;
  onSelect: (link: PanelGraphLink) => void;
}) {
  const locale = useLocale();

  const max = Math.max(1, ...links.map(link => link.weight));
  return (
    <div className="max-h-[min(46vh,26rem)] overflow-y-auto" data-slot="panel-graph-table">
      <Table className="table-fixed" overflowX="hidden" aria-label={label}>
        <TableHeader>
          <TableRow>
            <TableHead>{m.panels_from({}, { locale })}</TableHead>
            <TableHead>{m.panels_to({}, { locale })}</TableHead>
            <TableHead className="w-1/4 text-right">{m.panels_count({}, { locale })}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {links.map(link => (
            <TableRow
              className="relative focus-within:bg-surface-2"
              data-graph-link={link.key}
              data-state={selectedKey === link.key ? "selected" : undefined}
              key={link.key}
            >
              <TableCell className="font-medium text-fg-strong">
                <button
                  aria-pressed={selectedKey === link.key}
                  className="block max-w-full truncate rounded-xs text-left outline-none after:absolute after:inset-0 focus-visible:shadow-focus-ring"
                  aria-description={m.panels_to_value_count_detail1(
                    {
                      value: panelGraphNodeTitle(nodes, link.to),
                      detail1: formatGraphWeight(link.weight, locale),
                    },
                    { locale }
                  )}
                  title={`${panelGraphNodeTitle(nodes, link.from)} → ${panelGraphNodeTitle(nodes, link.to)}`}
                  onClick={() => onSelect(link)}
                  type="button"
                >
                  {panelGraphNodeTitle(nodes, link.from)}
                </button>
              </TableCell>
              <TableCell className="text-fg">
                <span className="flex items-center gap-1.5">
                  <ArrowRight aria-hidden="true" className="size-3 shrink-0 text-subtle" />
                  <span className="truncate">{panelGraphNodeTitle(nodes, link.to)}</span>
                </span>
              </TableCell>
              <TableCell className="text-right tabular-nums">
                {formatGraphWeight(link.weight, locale)}
                <span aria-hidden="true" className="mt-1 block h-0.5 rounded-pill bg-surface-2">
                  <span
                    className="ml-auto block h-full rounded-pill bg-brand-strong/85"
                    style={{ width: `${(100 * Math.max(0, link.weight)) / max}%` }}
                  />
                </span>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}
