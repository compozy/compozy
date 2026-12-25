import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useState } from "react";

import { useQuery } from "@tanstack/react-query";
import { Blocks } from "@compozy/ui/icons";

import { Button, foldSearchText, searchTextIncludes } from "@compozy/ui";

import { useActiveWorkspace } from "@/systems/workspace";

import { PaletteConfirmation } from "../components/os-palette-confirmation";
import { PaletteDetailView } from "../components/palette-detail-view";
import { PaletteFormView } from "../components/palette-form-view";
import { PaletteGridView } from "../components/palette-grid-view";
import { PaletteListRow } from "../components/palette-list-row";
import { PaletteViewChips } from "../components/palette-view-chips";
import { OsPaletteViewNote } from "../components/os-palette-view-note";
import { OsPaletteProgramBand } from "../components/os-palette-program-status";
import { OsPaletteRowsSkeleton } from "../components/os-palette-skeletons";
import type { CmdPaletteDispatch } from "./use-cmd-palette-dispatch";
import { usePaletteRegistry } from "./use-palette-registry";
import type {
  CmdPaletteViewAction,
  CmdPaletteViewDetail,
  CmdPaletteViewEnvelope,
  CmdPaletteViewGrid,
  CmdPaletteViewPayload,
  CmdPaletteViewRow,
} from "../lib/cmd-palette-types";
import { visibleGridTiles } from "../lib/cmd-palette-grid";
import { cmdPaletteViewOptions } from "../lib/cmd-palette-query-options";
import type { PaletteViewContent, PaletteViewDefinition } from "../lib/palette-view-registry";
import {
  commandForViewAction,
  extensionName,
  viewActionCommandID,
} from "../lib/cmd-palette-view-action-command";
import { useProfileReadScope } from "@/systems/profiles";

const VIEW_TIMEOUT_MS = 3_000;

export interface CmdPaletteDeclarativeViewModel {
  readonly content: PaletteViewContent;
  readonly definition: PaletteViewDefinition;
  readonly error: string | null;
  readonly loading: boolean;
  readonly timedOut: boolean;
  retry(): void;
}

export function useCmdPaletteDeclarativeView({
  dispatch,
  onDismiss,
  query,
  viewId,
  enabled = true,
}: {
  dispatch: CmdPaletteDispatch;
  onDismiss: () => void;
  query: string;
  viewId: string;
  enabled?: boolean;
}): CmdPaletteDeclarativeViewModel {
  const locale = useLocale();
  const { runtimeWorkspaceId } = useActiveWorkspace();
  const registry = usePaletteRegistry();
  const { key: profileKey } = useProfileReadScope();
  const request = useQuery(cmdPaletteViewOptions(runtimeWorkspaceId, profileKey, viewId, enabled));
  const [attempt, setAttempt] = useState(0);
  const requestKey = `${viewId}\u0000${attempt}`;
  const [timedOutKey, setTimedOutKey] = useState("");
  const [selectedRowState, setSelectedRowState] = useState({ value: "", viewId });
  const [activeChipState, setActiveChipState] = useState<{
    revision: string;
    value: string | null;
    viewId: string;
  } | null>(null);
  const [pendingConfirm, setPendingConfirm] = useState<{
    action: CmdPaletteViewAction;
    values: Readonly<Record<string, unknown>>;
    viewId: string;
  } | null>(null);

  useEffect(() => {
    if (!request.isPending) return;
    const timer = window.setTimeout(() => setTimedOutKey(requestKey), VIEW_TIMEOUT_MS);
    return () => window.clearTimeout(timer);
  }, [request.isPending, requestKey]);

  const envelope = request.data;
  const selectedRow = selectedRowState.viewId === viewId ? selectedRowState.value : "";
  const activeChip =
    activeChipState?.viewId === viewId && activeChipState.revision === envelope?.revision
      ? activeChipState.value
      : (envelope?.payload.chrome?.active_chip ?? null);
  const currentPending = pendingConfirm?.viewId === viewId ? pendingConfirm : null;
  const definition = viewDefinition(viewId, envelope, locale);
  const executeAction = async (
    action: CmdPaletteViewAction,
    values: Readonly<Record<string, unknown>>,
    confirmed = false
  ) => {
    if (!action.action)
      throw new Error(
        m.shell_commands_this_view_action_requires_a_live_view_program({}, { locale })
      );
    const command = commandForViewAction(viewId, action, registry, locale);
    const outcome = await dispatch.run(command, { args: values, confirmed });
    if (outcome.status === "refused") throw new Error(outcome.reason);
    if (
      (outcome.status === "ran" || outcome.status === "invoked") &&
      action.action.kind !== "view"
    ) {
      onDismiss();
    }
  };
  const runAction = async (
    action: CmdPaletteViewAction | undefined,
    values: Readonly<Record<string, unknown>> = {}
  ) => {
    if (!action) return;
    const cataloged = registry.byId.has(viewActionCommandID(viewId, action));
    if (action.confirmation && (action.handler || !cataloged)) {
      setPendingConfirm({ action, values, viewId });
      return;
    }
    await executeAction(action, values);
  };

  const content = envelope
    ? contentForEnvelope(
        {
          activeChip,
          envelope,
          query,
          runAction,
          selectedRow,
          setActiveChip: value =>
            setActiveChipState({ revision: envelope.revision, value, viewId }),
          setSelectedRow: value => setSelectedRowState({ value, viewId }),
          filterLocally: hostFiltersLocally(envelope.payload.chrome),
        },
        locale
      )
    : request.isPending
      ? loadingFrame(m.shell_commands_loading_view({}, { locale }), locale)
      : emptyFrame(m.shell_commands_view_unavailable({}, { locale }), locale);

  return {
    definition,
    content: withViewConfirm(content, currentPending, {
      onCancel: () => setPendingConfirm(null),
      onConfirm: () => {
        const pending = currentPending;
        setPendingConfirm(null);
        if (pending) void executeAction(pending.action, pending.values, true);
      },
    }),
    error: request.error instanceof Error ? request.error.message : null,
    loading: request.isPending,
    timedOut: request.isPending && timedOutKey === requestKey,
    retry: () => {
      setAttempt(current => current + 1);
      void request.refetch();
    },
  };
}

export function contentForEnvelope(
  input: {
    activeChip: string | null;
    envelope: CmdPaletteViewEnvelope;
    query: string;
    runAction: (
      action: CmdPaletteViewAction | undefined,
      values?: Readonly<Record<string, unknown>>
    ) => Promise<void>;
    selectedRow: string;
    setActiveChip: (id: string | null) => void;
    setSelectedRow: (id: string) => void;
    filterLocally?: boolean;
    runHandler?: (handler: string, args: readonly unknown[], controlled: boolean) => void;
  },
  locale: Locale = getLocale()
): PaletteViewContent {
  const { envelope, runAction } = input;
  switch (envelope.kind) {
    case "list":
      return listContent(input, locale);
    case "detail":
      return bodyContent(
        "detail",
        <PaletteDetailView detail={envelope.payload.detail ?? null} onAction={runAction} />,
        chromeHeader(envelope.payload),
        locale
      );
    case "form":
      return envelope.payload.form
        ? bodyContent(
            "form",
            <PaletteFormView
              form={envelope.payload.form}
              onEvent={input.runHandler}
              onSubmit={(action, values) => {
                const handler = envelope.payload.form?.on_submit;
                if (handler && input.runHandler) {
                  input.runHandler(handler, [values], false);
                  return Promise.resolve();
                }
                return runAction(action, values);
              }}
            />,
            chromeHeader(envelope.payload),
            locale
          )
        : emptyFrame(m.shell_commands_form_unavailable({}, { locale }), locale);
    case "grid":
      return envelope.payload.grid
        ? gridContent(input, envelope.payload.grid, locale)
        : emptyFrame(m.shell_commands_grid_unavailable({}, { locale }), locale);
    default:
      return emptyFrame(
        m.shell_commands_this_host_cannot_render_the_view_kind({ kind: envelope.kind }, { locale }),
        locale
      );
  }
}

function gridContent(
  input: Parameters<typeof contentForEnvelope>[0],
  grid: CmdPaletteViewGrid,
  locale: Locale
): PaletteViewContent {
  const { payload, title } = input.envelope;
  const filterLocally = input.filterLocally ?? hostFiltersLocally(payload.chrome);
  return {
    ...bodyContent(
      "grid",
      <PaletteGridView
        columns={payload.chrome?.columns}
        empty={payload.empty}
        filterLocally={filterLocally}
        grid={grid}
        label={title}
        loading={payload.chrome?.is_loading}
        query={input.query}
        onAction={action => void input.runAction(action)}
        onSelectionChange={input.setSelectedRow}
      />,
      chromeHeader(payload, paginationControl(payload, input.runHandler, locale)),
      locale
    ),
    hasTiles: visibleGridTiles(grid, input.query, filterLocally).length > 0,
    awaitingRows: payload.chrome?.is_loading === true,
  };
}

function listContent(
  input: {
    activeChip: string | null;
    envelope: CmdPaletteViewEnvelope;
    query: string;
    runAction: (action: CmdPaletteViewAction | undefined) => Promise<void>;
    selectedRow: string;
    setActiveChip: (id: string | null) => void;
    setSelectedRow: (id: string) => void;
    filterLocally?: boolean;
    runHandler?: (handler: string, args: readonly unknown[], controlled: boolean) => void;
  },
  locale: Locale = getLocale()
): PaletteViewContent {
  const payload = input.envelope.payload;
  const rows = (payload.sections ?? []).flatMap(section => section.rows);
  const filterLocally = input.filterLocally ?? hostFiltersLocally(payload.chrome);
  const filtered = filterLocally
    ? rows.filter(row => rowMatches(row, input.query, input.activeChip))
    : rows;
  const selected = filtered.find(row => row.id === input.selectedRow) ?? filtered[0] ?? null;
  return {
    kind: "list",
    rows: filtered.map(row => {
      const action = primaryAction(row);
      return {
        value: row.id,
        testId: `palette-view-row-${row.id}`,
        twoLine: Boolean(row.subtitle),
        node: <PaletteListRow row={row} />,
        disabled: action === undefined,
        onSelect: () => {
          if (action) void input.runAction(action);
        },
      };
    }),
    header: chromeHeader(
      payload,
      payload.chips && payload.chips.length > 0 ? (
        <PaletteViewChips
          active={input.activeChip}
          allCount={rows.length}
          chips={payload.chips}
          onChange={input.setActiveChip}
        />
      ) : null,
      paginationControl(payload, input.runHandler, locale)
    ),
    hasFilters: (payload.chips?.length ?? 0) > 0,
    awaitingRows: payload.chrome?.is_loading === true,
    empty: payload.chrome?.is_loading ? null : (
      <OsPaletteViewNote placement="empty">
        {payload.empty?.title ?? m.shell_commands_no_items_yet({}, { locale })}
        {payload.empty?.hint ? ` — ${payload.empty.hint}` : ""}
      </OsPaletteViewNote>
    ),
    note: null,
    aside: listAside(rows, payload, selected) ? (
      <PaletteDetailView
        detail={rowDetail(selected, payload)}
        onAction={action => void input.runAction(action)}
      />
    ) : undefined,
    backHint:
      input.activeChip === null
        ? m.shell_commands_back({}, { locale })
        : m.shell_commands_clear_filter({}, { locale }),
    resetKey: input.activeChip ?? "all",
    onSelectionChange: input.setSelectedRow,
    onEmptyQueryBackspace: () => {
      if (input.activeChip === null) return false;
      input.setActiveChip(null);
      return true;
    },
  };
}

function bodyContent(
  kind: "detail" | "form" | "grid",
  body: React.ReactNode,
  header: React.ReactNode = null,
  locale: Locale = getLocale()
): PaletteViewContent {
  return {
    kind,
    rows: [],
    body,
    header,
    empty: null,
    note: null,
    backHint: m.shell_commands_back({}, { locale }),
    resetKey: kind,
    onEmptyQueryBackspace: () => false,
  };
}

/** A view whose first read is out: rows' shape under one busy region, never a sentence. */
export function loadingFrame(label: string, locale: Locale = getLocale()): PaletteViewContent {
  return {
    ...emptyFrame(label, locale),
    awaitingRows: true,
    empty: <OsPaletteRowsSkeleton count={5} label={label} />,
  };
}

export function emptyFrame(message: string, locale: Locale = getLocale()): PaletteViewContent {
  return {
    kind: "list",
    rows: [],
    header: null,
    empty: <OsPaletteViewNote placement="empty">{message}</OsPaletteViewNote>,
    note: null,
    backHint: m.shell_commands_back({}, { locale }),
    resetKey: message,
    onEmptyQueryBackspace: () => false,
  };
}

export function viewDefinition(
  viewId: string,
  envelope: CmdPaletteViewEnvelope | undefined,
  locale: Locale = getLocale()
): PaletteViewDefinition {
  const source = extensionName(viewId);
  return {
    id: viewId,
    title: envelope?.title ?? viewId,
    icon: Blocks,
    placeholder:
      envelope?.payload.chrome?.search_placeholder ?? m.shell_commands_search_view({}, { locale }),
    enterHint: m.shell_commands_open_3({}, { locale }),
    description: source
      ? m.shell_commands_from({ value: envelope?.title ?? viewId, source }, { locale })
      : (envelope?.title ?? viewId),
  };
}

function rowMatches(row: CmdPaletteViewRow, query: string, activeChip: string | null): boolean {
  const normalized = foldSearchText(query.trim());
  const chipMatches = activeChip === null || row.keywords?.includes(activeChip);
  if (!chipMatches) return false;
  if (normalized === "") return true;
  return [row.title, row.subtitle, ...(row.keywords ?? [])].some(
    value => value && searchTextIncludes(value, normalized)
  );
}

function primaryAction(row: CmdPaletteViewRow): CmdPaletteViewAction | undefined {
  return row.actions?.find(action => action.primary) ?? row.actions?.[0];
}

function paginationControl(
  payload: CmdPaletteViewPayload,
  runHandler:
    | ((handler: string, args: readonly unknown[], controlled: boolean) => void)
    | undefined,
  locale: Locale = getLocale()
): React.ReactNode {
  const handler = payload.chrome?.on_load_more;
  if (!payload.chrome?.pagination?.has_more || !handler || !runHandler) return null;
  return (
    <div className="flex justify-center border-b border-line px-3 py-2">
      <Button size="sm" variant="secondary" onClick={() => runHandler(handler, [], false)}>
        {m.shell_commands_load_more({}, { locale })}
      </Button>
    </div>
  );
}

function chromeHeader(
  payload: CmdPaletteViewPayload,
  primary?: React.ReactNode,
  secondary?: React.ReactNode
): React.ReactNode {
  const loading = payload.chrome?.is_loading === true;
  if (!primary && !secondary && !loading) return null;
  return (
    <>
      {primary}
      {secondary}
      {loading ? <OsPaletteProgramBand phase="busy" onRetry={() => undefined} /> : null}
    </>
  );
}

export function hostFiltersLocally(chrome: CmdPaletteViewPayload["chrome"] | undefined): boolean {
  if (typeof chrome?.filtering === "boolean") return chrome.filtering;
  return chrome?.complete === true;
}

function listAside(
  rows: readonly CmdPaletteViewRow[],
  payload: CmdPaletteViewPayload,
  selected: CmdPaletteViewRow | null
): boolean {
  return (
    payload.detail != null ||
    rows.some(row => row.detail != null || (row.actions?.length ?? 0) > 0) ||
    (selected?.actions?.length ?? 0) > 0
  );
}

function rowDetail(
  row: CmdPaletteViewRow | null,
  payload: CmdPaletteViewPayload
): CmdPaletteViewDetail | null {
  if (row?.detail) return row.detail;
  if (payload.detail) return payload.detail;
  if (row?.actions && row.actions.length > 0) return { actions: [...row.actions] };
  return null;
}

function withViewConfirm(
  content: PaletteViewContent,
  pending: { action: CmdPaletteViewAction; values: Readonly<Record<string, unknown>> } | null,
  handlers: { onCancel: () => void; onConfirm: () => void }
): PaletteViewContent {
  const confirmation = pending?.action.confirmation;
  if (!confirmation) return content;
  return {
    ...content,
    header: (
      <>
        <PaletteConfirmation
          confirmation={confirmation}
          destructive={pending.action.destructive ?? false}
          invalidatedReason=""
          onCancel={handlers.onCancel}
          onConfirm={handlers.onConfirm}
        />
        {content.header}
      </>
    ),
  };
}
