import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { Plus } from "@compozy/ui/icons";

import { cn, Eyebrow, SkeletonRegion, SkeletonText } from "@compozy/ui";

import { ModelRow } from "./model-row";
import type {
  GroupAvailability,
  RuntimeGroupModel,
  RuntimeListModel,
} from "./use-runtime-selector";

const AVAILABILITY_TONE: Record<GroupAvailability["tone"], string> = {
  success: "text-success",
  warning: "text-warning",
  destructive: "text-destructive",
};

const GROUP_HEAD_CLASS = "flex items-center gap-1.5 bg-popover px-2 pt-[7px] pb-[3px]";
const MODEL_ROW_CLASS = "flex h-7 w-full items-center gap-2 pr-0.5 pl-2";
const SKELETON_MODEL_ROWS = ["first", "second", "third", "fourth"] as const;

/**
 * Compact sticky group head (design ref: runtime-selector-variations.html,
 * variation A): provider name, optional harness badge, and availability as a
 * dot — labelled for AT and on hover, since color alone never carries state.
 */
function GroupHead({
  name,
  harnessBadge,
  availability,
}: {
  name: string;
  harnessBadge?: string;
  availability?: GroupAvailability;
}) {
  return (
    <div role="presentation" className={cn("sticky top-0 z-[1]", GROUP_HEAD_CLASS)}>
      <Eyebrow className="text-faint">{name}</Eyebrow>
      {harnessBadge ? (
        <span className="rounded-xs bg-surface-2 px-[5px] py-px text-subtle">
          <Eyebrow>{harnessBadge.toUpperCase()}</Eyebrow>
        </span>
      ) : null}
      {availability ? (
        <span
          title={availability.label}
          className={cn("ml-auto grid place-items-center", AVAILABILITY_TONE[availability.tone])}
        >
          <span aria-hidden="true" className="size-1.5 rounded-full bg-current" />
          <span className="sr-only">{availability.label}</span>
        </span>
      ) : null}
    </div>
  );
}

type RenderModelRow = (row: RuntimeGroupModel, showGlyph: boolean) => React.ReactNode;

function ModelListGroups({
  listModel,
  renderRow,
}: {
  listModel: RuntimeListModel;
  renderRow: RenderModelRow;
}) {
  return (
    <>
      {listModel.pinned.length > 0 ? (
        <div>
          <GroupHead name={listModel.pinnedHeading} />
          {/* Pinned rows span providers, so they keep the provider mark. */}
          {listModel.pinned.map(row => renderRow(row, true))}
        </div>
      ) : null}
      {listModel.groups.map(group => (
        <div key={group.key}>
          <GroupHead
            name={group.name}
            harnessBadge={group.harnessBadge}
            availability={group.availability}
          />
          {group.models.map(row => renderRow(row, false))}
        </div>
      ))}
    </>
  );
}

function ModelListContents({
  loading,
  listModel,
  renderRow,
}: {
  loading: boolean;
  listModel: RuntimeListModel;
  renderRow: RenderModelRow;
}) {
  const locale = useLocale();

  if (loading) {
    return (
      <SkeletonRegion
        data-testid="runtime-selector-loading"
        label={m.web_core_loading_models({}, { locale })}
      >
        <div aria-hidden="true" className={GROUP_HEAD_CLASS}>
          <SkeletonText className="w-20 text-eyebrow" />
        </div>
        {SKELETON_MODEL_ROWS.map(row => (
          <div aria-hidden="true" className={MODEL_ROW_CLASS} key={row}>
            <SkeletonText className="w-40 text-small-body" />
          </div>
        ))}
      </SkeletonRegion>
    );
  }
  if (listModel.flatRows.length === 0) {
    return (
      <div
        className="px-4 py-8 text-center text-small-body text-subtle"
        data-testid="runtime-selector-empty"
      >
        {m.web_core_no_models_match_your_search({}, { locale })}
        <br />
        {m.web_core_try_a_provider_name_a_shorter_query_or({}, { locale })}
      </div>
    );
  }
  return <ModelListGroups listModel={listModel} renderRow={renderRow} />;
}

/**
 * The custom-ID affordance: commits a typed exact ID when one is ready,
 * otherwise opens exact entry.
 */
function CustomModelButton({
  listModel,
  onCustomCommit,
  onStartExactEntry,
}: Pick<ModelListProps, "listModel" | "onCustomCommit" | "onStartExactEntry">) {
  if (!listModel.customLabel) return null;
  return (
    <button
      type="button"
      data-testid="runtime-selector-custom"
      disabled={listModel.exactEntry && !listModel.customCommit}
      className="mx-1 mt-1 mb-0.5 flex w-[calc(100%-0.5rem)] items-center gap-2 rounded-md border border-dashed border-line-strong px-2 py-1.5 text-left text-small-body text-muted-foreground outline-none transition-colors hover:bg-surface-2 hover:text-fg focus-visible:text-fg focus-visible:shadow-focus-ring disabled:cursor-not-allowed disabled:opacity-45 disabled:hover:border-line-strong disabled:hover:text-muted-foreground"
      onClick={() => {
        if (listModel.customCommit) onCustomCommit(listModel.customCommit);
        else onStartExactEntry();
      }}
    >
      <Plus aria-hidden="true" className="size-3 shrink-0" />
      <span className="min-w-0 truncate">{listModel.customLabel}</span>
    </button>
  );
}

export interface ModelListProps {
  listId: string;
  /** Stable DOM id for the option at a keyboard row index (active-descendant). */
  optionId: (rowIndex: number) => string;
  listModel: RuntimeListModel;
  highlightIndex: number;
  loading?: boolean;
  providerName: (providerId: string) => string;
  providerKind: (providerId: string) => string;
  onSelect: (provider: string, id: string) => void;
  /** Pointer hover activates a row by its keyboard index. */
  onHover: (rowIndex: number) => void;
  /** Pointer path for a row's favorite star (keyboard path is Alt+F in search). */
  onToggleFavorite: (row: RuntimeGroupModel) => void;
  onCustomCommit: (id: string) => void;
  onStartExactEntry: () => void;
  /** Several rows can be chosen at once (a filter); the runtime selector picks one. */
  multiselectable?: boolean;
}

export function ModelList({
  listId,
  optionId,
  listModel,
  highlightIndex,
  loading = false,
  multiselectable = false,
  providerName,
  providerKind,
  onSelect,
  onHover,
  onToggleFavorite,
  onCustomCommit,
  onStartExactEntry,
}: ModelListProps) {
  const locale = useLocale();

  const renderRow = (row: RuntimeGroupModel, showGlyph: boolean) => (
    <ModelRow
      key={row.cursor}
      id={optionId(row.rowIndex)}
      model={row.model}
      providerName={providerName(row.model.provider)}
      iconKind={providerKind(row.model.provider)}
      showGlyph={showGlyph}
      selected={row.selected}
      favorite={row.favorite}
      highlighted={row.rowIndex === highlightIndex}
      onSelect={onSelect}
      onHover={() => onHover(row.rowIndex)}
      onToggleFavorite={() => onToggleFavorite(row)}
    />
  );

  const showsOptions = !loading && listModel.flatRows.length > 0;

  return (
    // Outer scroller owns the overflow so sticky group heads stick to its top,
    // while the `role="listbox"` stays PURE options — the custom-ID affordance is an
    // action, not a selectable option, so it sits OUTSIDE the listbox.
    <div
      className="flex min-h-16 min-w-0 flex-1 flex-col overflow-y-auto overscroll-contain px-1 pt-0.5 pb-1.5"
      data-testid="runtime-selector-scroll"
    >
      {listModel.exactEntry ? null : (
        <div
          role={showsOptions ? "listbox" : "status"}
          id={listId}
          aria-label={showsOptions ? m.web_core_models({}, { locale }) : undefined}
          aria-multiselectable={showsOptions && multiselectable ? true : undefined}
          aria-live={showsOptions ? undefined : "polite"}
          data-testid="runtime-selector-list"
        >
          <ModelListContents listModel={listModel} loading={loading} renderRow={renderRow} />
        </div>
      )}
      <CustomModelButton
        listModel={listModel}
        onCustomCommit={onCustomCommit}
        onStartExactEntry={onStartExactEntry}
      />
    </div>
  );
}
