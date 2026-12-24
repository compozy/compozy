"use client";

import * as m from "@compozy/i18n/messages/ui_trace_charts";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps } from "react";

import { cn } from "../../../lib/utils";
import { useTalkTable } from "./hooks/use-talk-table";
import type { TalkData } from "./talk-model";
import { messageCountText } from "./talk-texts";
import type { RenderTalkMark, TalkDirection, TalkNode } from "./talk-types";

export interface TalkTableProps
  extends Omit<ComponentProps<"div">, "children" | "onSelect">, TalkData {
  nodes: readonly TalkNode[];
  renderMark: RenderTalkMark;
  selected?: TalkDirection | null;
  onSelect?: (direction: TalkDirection | null) => void;
}

function tint(color: string, share: number): string {
  return `color-mix(in srgb, ${color} ${Math.round(14 + share * 46)}%, transparent)`;
}

/** The data of `TalkMap` as a table: the author is the row and the reader is the column. */
export function TalkTable({
  nodes,
  messages,
  pairs,
  now,
  renderMark,
  selected = null,
  onSelect,
  className,
  ...props
}: TalkTableProps) {
  const locale = useLocale();
  const table = useTalkTable({ nodes, messages, pairs, now, selected, onSelect });
  if (table.people.length === 0) {
    return (
      <p className={cn("m-0 py-4 text-small-body text-muted-foreground", className)}>
        {m.ui_trace_charts_no_talk({}, { locale })}
      </p>
    );
  }
  return (
    <div
      className={cn("min-w-0 overflow-x-auto rounded-lg bg-card pb-2 shadow-card", className)}
      data-slot="talk-table"
      {...props}
    >
      <table className="w-full border-collapse text-meta">
        <caption className="sr-only">{m.ui_trace_charts_table_caption({}, { locale })}</caption>
        <thead>
          <tr>
            <th
              className="sticky left-0 z-10 bg-card px-3 text-left font-normal whitespace-nowrap text-subtle"
              scope="col"
            >
              {m.ui_trace_charts_table_corner({}, { locale })}
            </th>
            {table.people.map(node => (
              <th
                className="min-w-7 px-0.5 py-2.5 font-normal"
                key={node.id}
                scope="col"
                title={node.name}
              >
                <span className="sr-only">{node.name}</span>
                <span aria-hidden="true" className="grid place-items-center">
                  {renderMark(node.id, 20)}
                </span>
              </th>
            ))}
            <th className="px-2.5 text-right font-normal text-subtle" scope="col">
              {m.ui_trace_charts_table_sent({}, { locale })}
            </th>
          </tr>
        </thead>
        <tbody>
          {table.people.map(from => (
            <tr key={from.id}>
              <th
                className="sticky left-0 z-10 bg-card px-3 text-left font-medium whitespace-nowrap text-fg"
                scope="row"
              >
                <span className="flex items-center gap-2">
                  <span aria-hidden="true" className="grid shrink-0 place-items-center">
                    {renderMark(from.id, 20)}
                  </span>
                  {from.name}
                </span>
              </th>
              {table.people.map(to => {
                const count = table.countOf(from.id, to.id);
                const on = table.isSelected(from.id, to.id);
                return (
                  <td className="p-0.5" key={to.id}>
                    {count > 0 ? (
                      <button
                        aria-label={m.ui_trace_charts_direction_label(
                          {
                            from: from.name,
                            to: to.name,
                            messages: messageCountText(count, locale),
                          },
                          { locale }
                        )}
                        aria-pressed={on}
                        className={cn(
                          "grid h-7 w-full min-w-6 place-items-center rounded-xs text-fg-strong tabular-nums outline-none",
                          "hover:ring-1 hover:ring-line-strong focus-visible:shadow-focus-ring",
                          on && "ring-1 ring-fg-strong"
                        )}
                        onClick={() => table.select(from.id, to.id)}
                        onKeyDown={event => table.handleKeyDown(event, from.id, to.id)}
                        ref={table.registerCell(from.id, to.id)}
                        style={{ background: tint(from.color, count / table.most) }}
                        tabIndex={table.tabIndexFor(from.id, to.id)}
                        type="button"
                      >
                        {count}
                      </button>
                    ) : (
                      <span
                        aria-hidden="true"
                        className={cn(
                          "block h-7 rounded-xs",
                          from.id !== to.id && "bg-surface-2/40"
                        )}
                      />
                    )}
                  </td>
                );
              })}
              <td className="px-2.5 text-right text-muted-foreground tabular-nums">
                {table.totalOf(from.id)}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
