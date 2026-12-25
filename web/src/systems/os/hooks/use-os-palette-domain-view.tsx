import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { paletteSectionLabel } from "../lib/palette-section-label";
import { useState } from "react";

import { useActiveWorkspace } from "@/systems/workspace";

import { OsPaletteDomainChips } from "../components/os-palette-domain-chips";
import { OsPaletteDomainRow } from "../components/os-palette-domain-row";
import { OsPaletteRowsSkeleton } from "../components/os-palette-skeletons";
import { OsPaletteViewNote } from "../components/os-palette-view-note";
import { PaletteGridView } from "../components/palette-grid-view";
import type { CmdPaletteViewAction, CmdPaletteViewGrid } from "../lib/cmd-palette-types";
import type {
  PaletteViewContent,
  PaletteViewControllerInput,
  PaletteViewDefinition,
} from "../lib/palette-view-registry";
import { useCmdPaletteRankSignals } from "./use-cmd-palette-rank-signals";
import { domainChips, domainEmptyMessage, domainFilter } from "./os-palette-domain-filters";
import {
  useOsPaletteDomainSearch,
  type OsPaletteDomainRow as OsPaletteDomainRowModel,
} from "./use-os-palette-domain-search";

type OpenDomainRow = (row: OsPaletteDomainRowModel) => void;

export function useOsPaletteDomainView(
  definition: PaletteViewDefinition,
  { query, openDomainRow }: PaletteViewControllerInput & { openDomainRow: OpenDomainRow }
): PaletteViewContent {
  const locale = useLocale();
  const domainTitle = definition.domainTitle ?? definition.title;
  const [filter, setFilter] = useState("all");
  const { dataScope, runtimeWorkspaceId, workspaces } = useActiveWorkspace();
  const signals = useCmdPaletteRankSignals(runtimeWorkspaceId, true);
  const sections = useOsPaletteDomainSearch({
    open: true,
    query,
    workspaceId: runtimeWorkspaceId,
    scope: dataScope,
    workspaceNames: new Map(workspaces.map(workspace => [workspace.id, workspace.name])),
    signals: signals.data,
    targetDomain: domainTitle,
  });
  const section = sections.find(candidate => candidate.title === domainTitle);
  const sourceRows = section?.rows ?? [];
  const chips = domainChips(domainTitle, sourceRows, locale);
  const visible =
    filter === "all" ? sourceRows : sourceRows.filter(row => domainFilter(row) === filter);
  const loading = signals.loading || section?.loading === true;

  if (domainTitle === "Marketplace") {
    const grid: CmdPaletteViewGrid = {
      sections: [
        {
          title: "Marketplace",
          tiles: visible.map(row => ({
            id: row.key,
            title: row.label,
            image: { token: "package" },
            actions: [
              {
                title: m.shell_commands_open({}, { locale }),
                primary: true,
                action: { kind: "navigate", app: row.app, args: { row_key: row.key } },
              },
            ],
          })),
        },
      ],
    };
    return {
      kind: "grid",
      rows: [],
      body: (
        <PaletteGridView
          grid={grid}
          label={definition.title}
          loading={loading}
          query={query}
          empty={{
            title: domainEmptyMessage(
              paletteSectionLabel(domainTitle, locale),
              query,
              filter,
              loading,
              section?.error ?? null,
              locale
            ),
          }}
          onAction={(action: CmdPaletteViewAction) => {
            const rowKey = action.action?.args?.row_key;
            const row = visible.find(candidate => candidate.key === rowKey);
            if (!row) return;
            openDomainRow(row);
          }}
        />
      ),
      header: null,
      hasTiles: visible.length > 0,
      awaitingRows: loading,
      empty: null,
      note: null,
      backHint: m.shell_commands_back({}, { locale }),
      resetKey: "marketplace-grid",
      onEmptyQueryBackspace: () => false,
    };
  }

  return {
    kind: "list",
    rows: visible.map(row => ({
      value: row.key,
      testId: `os-palette-domain-${row.key.replaceAll(":", "-")}`,
      twoLine: Boolean(row.detail || row.workspaceLabel),
      node: <OsPaletteDomainRow row={row} />,
      onSelect: () => {
        openDomainRow(row);
      },
    })),
    header:
      chips.length <= 1 ? null : (
        <OsPaletteDomainChips active={filter} chips={chips} onChange={setFilter} />
      ),
    hasFilters: chips.length > 1,
    awaitingRows: loading,
    // Nothing to show yet and the read is out: the rows' shape, never a sentence about them.
    empty: loading ? (
      <OsPaletteRowsSkeleton
        count={5}
        label={m.shell_commands_loading_2(
          { paletteSectionLabel: paletteSectionLabel(domainTitle, locale).toLowerCase() },
          { locale }
        )}
      />
    ) : (
      <OsPaletteViewNote placement="empty">
        {domainEmptyMessage(
          paletteSectionLabel(domainTitle, locale),
          query,
          filter,
          loading,
          section?.error ?? null,
          locale
        )}
      </OsPaletteViewNote>
    ),
    note: null,
    backHint:
      filter === "all"
        ? m.shell_commands_back({}, { locale })
        : m.shell_commands_clear_filter({}, { locale }),
    resetKey: filter,
    onEmptyQueryBackspace: () => {
      if (filter === "all") return false;
      setFilter("all");
      return true;
    },
  };
}
