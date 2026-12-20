import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";
import { Collapsible, CollapsibleContent, StatusBreakdown, cn } from "@compozy/ui";
import type { SessionContextPayload } from "../types";
import { formatContextBytes, formatContextTokens, formatContextTurn } from "../lib/context-format";
import {
  SessionInspectorDisclosureHead,
  SessionInspectorSection,
} from "./session-inspector-section";

type InjectedRow = NonNullable<SessionContextPayload["injected"]>["rows"][number];

/** Rows and foot sit under the chevron, aligned with the head label. */
const INDENT = "pl-4.75";

/** One sentence per row: when it was sent, then every caveat that still applies. */
function rowSuffix(row: InjectedRow, locale: Locale = getLocale()): string {
  const parts: string[] = [];
  if (row.owner_kind === "startup_opaque") {
    parts.push(m.session_inspector_included_in_the_startup_prompt({}, { locale }));
  } else if (row.unchanged && row.last_seen_turn_id) {
    parts.push(
      m.session_inspector_unchanged_since_turn_value_last_seen_turn_detail1(
        {
          value: formatContextTurn(row.delivered_turn_id),
          detail1: formatContextTurn(row.last_seen_turn_id),
        },
        { locale }
      )
    );
  } else {
    parts.push(
      m.session_inspector_sent_on_turn_value(
        { value: formatContextTurn(row.delivered_turn_id) },
        { locale }
      )
    );
  }
  if (row.stale) parts.push(m.session_inspector_may_have_been_summarized({}, { locale }));
  if (row.hook_modified) parts.push(m.session_inspector_modified_by_a_hook({}, { locale }));
  return parts.join(" · ");
}

function SessionContextInjectedRow({
  row,
  total,
  showBar,
}: {
  row: InjectedRow;
  total: number;
  showBar: boolean;
}) {
  const locale = useLocale();

  const label = row.name || row.label;
  const plain = row.owner_kind === "startup_opaque" || row.tokens == null;
  return (
    <li
      className="flex flex-col gap-0.5"
      data-testid="session-context-injected-row"
      data-stale={row.stale ? "true" : undefined}
    >
      {plain ? (
        <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2.5 text-form-label">
          <span className="truncate text-muted-foreground" title={label}>
            {label}
          </span>
          {row.owner_kind !== "startup_opaque" ? (
            <span className="font-mono text-mono-id tabular-nums text-muted-foreground">
              {formatContextBytes(row.bytes)}
            </span>
          ) : null}
        </div>
      ) : (
        <StatusBreakdown
          className={row.stale ? "[&_[data-slot=status-breakdown-bar]]:bg-brand-dim" : undefined}
          total={total}
          items={[
            {
              id: `${row.key}/${row.delivery_sequence}`,
              label,
              value: row.tokens ?? 0,
              formattedValue: `≈ ${formatContextTokens(row.tokens ?? 0)}`,
              tone: "brand",
              showBar,
            },
          ]}
        />
      )}
      <p className={cn("text-micro leading-4", row.stale ? "text-warning" : "text-faint")}>
        {rowSuffix(row, locale)}
      </p>
    </li>
  );
}

export function SessionContextInjectedSection({
  injected,
  defaultOpen = false,
  showBars = true,
}: {
  injected?: SessionContextPayload["injected"];
  defaultOpen?: boolean;
  showBars?: boolean;
}) {
  const locale = useLocale();

  const rows = injected?.rows ?? [];
  const total = injected && rows.some(row => row.tokens != null) ? injected.tokens : undefined;
  // Absent means absent: the section keeps its slot in the rail but draws nothing until a delivery lands.
  return (
    <SessionInspectorSection data-testid="session-context-injected" hidden={rows.length === 0}>
      <Collapsible defaultOpen={defaultOpen}>
        <SessionInspectorDisclosureHead
          meta={
            total != null ? (
              <>≈ {formatContextTokens(total)}</>
            ) : (
              `${rows.length} ${rows.length === 1 ? m.session_inspector_row({}, { locale }) : m.session_inspector_rows({}, { locale })}`
            )
          }
        >
          {m.session_inspector_compozy_os_context({}, { locale })}
        </SessionInspectorDisclosureHead>
        <CollapsibleContent>
          <ul className={cn("flex flex-col gap-1.75 pt-1.5", INDENT)}>
            {rows.map(row => (
              <SessionContextInjectedRow
                key={`${row.key}/${row.delivery_sequence}/${row.name ?? ""}`}
                row={row}
                showBar={showBars}
                total={total ?? 0}
              />
            ))}
          </ul>
          <p className={cn("pt-1.75 text-micro leading-4 text-faint", INDENT)}>
            {showBars
              ? m.session_inspector_estimated_from_the_text_compozy_os_added_the({}, { locale })
              : m.session_inspector_the_agent_hasnt_said_how_much_it_can({}, { locale })}
          </p>
        </CollapsibleContent>
      </Collapsible>
    </SessionInspectorSection>
  );
}
