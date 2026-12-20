import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import {
  ArchiveX,
  ArrowDownAZ,
  CalendarPlus,
  CircleAlert,
  Clock,
  FolderGit2,
  FolderOpen,
  GripVertical,
  Layers,
  ListTree,
  Monitor,
  Rows3,
  Settings2,
  UserRound,
  Zap,
  type LucideIcon,
} from "@compozy/ui/icons";
import type * as React from "react";

import {
  Button,
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Icon,
  cn,
} from "@compozy/ui";

import {
  DEFAULT_SESSION_LIST_PREFERENCES,
  SESSION_LIST_COMPUTER_LAYOUTS,
  SESSION_LIST_SORTS,
  type SessionListComputerLayout,
  type SessionListGroupBy,
  type SessionListSort,
} from "../lib/session-list-preferences";
import { namedLabelGroupFacets } from "../lib/session-labels-model";
import { SESSION_MENU_CHOICE_ITEM } from "../lib/session-menu-choice-class";
import {
  LabelColumnsSection,
  LabelGroupRadioItems,
  LabelSortSubmenu,
  type SessionViewLabelOptions,
} from "./session-labels/session-view-label-options";

export type { SessionViewLabelOptions };

const SORT_ITEMS: Record<
  SessionListSort,
  { label: typeof m.session_sidebar_created; icon: LucideIcon }
> = {
  created: {
    label: m.session_sidebar_created,
    icon: CalendarPlus,
  },
  name: {
    label: m.session_sidebar_name,
    icon: ArrowDownAZ,
  },
  last_activity: {
    label: m.session_sidebar_last_activity,
    icon: Clock,
  },
  attention: {
    label: m.session_sidebar_attention_first,
    icon: CircleAlert,
  },
  manual: {
    label: m.session_sidebar_manual,
    icon: GripVertical,
  },
};

const GROUP_BY_ITEMS: Record<
  SessionListGroupBy,
  { label: typeof m.session_sidebar_created; icon: LucideIcon }
> = {
  none: {
    label: m.session_sidebar_none,
    icon: Rows3,
  },
  project: {
    label: m.session_sidebar_project,
    icon: FolderGit2,
  },
  profile: {
    label: m.session_sidebar_profile,
    icon: UserRound,
  },
};

const COMPUTER_LAYOUT_ITEMS: Record<
  SessionListComputerLayout,
  { label: typeof m.session_sidebar_created; icon: LucideIcon }
> = {
  together: {
    label: m.session_sidebar_together,
    icon: Layers,
  },
  separate: {
    label: m.session_sidebar_separate,
    icon: Monitor,
  },
};

/** Sections read as blocks: the rule is the line token, not the softer one between rows. */
const SECTION_DIVIDER = "my-1.5 bg-line";

interface ChoiceSectionProps<T extends string> {
  label: string;
  value: T;
  options: readonly T[];
  items: Record<T, { label: typeof m.session_sidebar_created; icon: LucideIcon }>;
  onValueChange: (value: T) => void;
  testId: string;
  children?: React.ReactNode;
}

/** One titled radio section; what belongs to the choice sits under it, in the same section. */
function ChoiceSection<T extends string>({
  label,
  value,
  options,
  items,
  onValueChange,
  testId,
  children,
}: ChoiceSectionProps<T>) {
  const locale = useLocale();
  return (
    <DropdownMenuGroup>
      <DropdownMenuLabel>{label}</DropdownMenuLabel>
      <DropdownMenuRadioGroup value={value} onValueChange={next => onValueChange(next as T)}>
        {options.map(option => (
          <DropdownMenuRadioItem
            className={SESSION_MENU_CHOICE_ITEM}
            data-testid={`${testId}-${option}`}
            key={option}
            value={option}
          >
            <Icon as={items[option].icon} size="sm" />
            {items[option].label({}, { locale })}
          </DropdownMenuRadioItem>
        ))}
      </DropdownMenuRadioGroup>
      {children}
    </DropdownMenuGroup>
  );
}

export interface SessionViewOptionsMenuProps {
  sort: SessionListSort;
  onSortChange: (sort: SessionListSort) => void;
  /** Defaults to every list sort; the board leaves out `manual`. */
  sortOptions?: readonly SessionListSort[];
  groupBy: SessionListGroupBy;
  onGroupByChange: (groupBy: SessionListGroupBy) => void;
  /** Groupings available now; with only `none` the section has nothing to offer. */
  groupByOptions: readonly SessionListGroupBy[];
  /**
   * How remote computers share the list: merged, or one section per computer with the grouping
   * inside each. Absent when the window shows one computer.
   */
  computerLayout?: {
    value: SessionListComputerLayout;
    onValueChange: (value: SessionListComputerLayout) => void;
  };
  /** Project grouping's "Show empty projects" (#1085), shared by the window's List and Kanban. */
  showEmptyProjects: boolean;
  onShowEmptyProjectsChange: (show: boolean) => void;
  /** The board's "Hide child sessions" filter; absent where a surface has no such filter. */
  hideChildren?: boolean;
  onHideChildrenChange?: (hide: boolean) => void;
  /** The board's "Show automation runs" (#1355); the list moved it to its Filter menu. */
  showAutomation?: boolean;
  onShowAutomationChange?: (show: boolean) => void;
  /**
   * "Archive stopped" over the list's scope: its label names the scope, and it is disabled while
   * a run for that scope is in flight. Absent where the list has no single profile and scope.
   */
  archiveStopped?: { label: string; running: boolean; onSelect: () => void };
  /** Label sort, label grouping, and board label columns (`_uiux.md` §E, §F). */
  labelOptions?: SessionViewLabelOptions;
  /** Prefix of every item's test id. */
  testId: string;
  className?: string;
}

function deriveViewOptionsState({
  groupBy,
  groupByOptions,
  computerLayout,
  hideChildren,
  onHideChildrenChange,
  showAutomation,
  onShowAutomationChange,
  labelOptions,
}: {
  groupBy: SessionListGroupBy;
  groupByOptions: readonly SessionListGroupBy[];
  computerLayout: SessionViewOptionsMenuProps["computerLayout"];
  hideChildren: boolean;
  onHideChildrenChange: SessionViewOptionsMenuProps["onHideChildrenChange"];
  showAutomation: boolean;
  onShowAutomationChange: SessionViewOptionsMenuProps["onShowAutomationChange"];
  labelOptions: SessionViewOptionsMenuProps["labelOptions"];
}) {
  // The filter starts on, so showing child sessions is the choice worth marking.
  const showsChildren = onHideChildrenChange !== undefined && !hideChildren;
  const showsAutomation = onShowAutomationChange !== undefined && showAutomation;
  // The default grouping renders where the breadth offers it and flat elsewhere; only a choice
  // that differs from it is worth marking.
  const defaultGroupBy = groupByOptions.includes(DEFAULT_SESSION_LIST_PREFERENCES.groupBy)
    ? DEFAULT_SESSION_LIST_PREFERENCES.groupBy
    : "none";
  const nonDefaultComputers =
    computerLayout !== undefined &&
    computerLayout.value !== DEFAULT_SESSION_LIST_PREFERENCES.computers;
  const hasLabelSort = Boolean(labelOptions?.sortGroup);
  const hasLabelGroupBy = Boolean(labelOptions?.groupByGroup);
  const hasLabelColumns = Boolean(labelOptions?.columnGroup);
  const labelGroups = labelOptions ? namedLabelGroupFacets(labelOptions.facets) : [];
  const showGroupBySection =
    !hasLabelColumns &&
    (groupByOptions.length > 1 ||
      (labelOptions?.onGroupByGroupChange !== undefined &&
        (labelGroups.length > 0 || hasLabelGroupBy)));
  const marked =
    groupBy !== defaultGroupBy ||
    showsChildren ||
    showsAutomation ||
    nonDefaultComputers ||
    hasLabelSort ||
    hasLabelGroupBy ||
    hasLabelColumns;
  return { hasLabelSort, hasLabelGroupBy, showGroupBySection, marked };
}

function GroupByMenuSection({
  groupBy,
  groupByOptions,
  hasLabelGroupBy,
  labelOptions,
  onGroupByChange,
  showEmptyProjects,
  onShowEmptyProjectsChange,
  testId,
}: {
  groupBy: SessionListGroupBy;
  groupByOptions: readonly SessionListGroupBy[];
  hasLabelGroupBy: boolean;
  labelOptions: SessionViewOptionsMenuProps["labelOptions"];
  onGroupByChange: (groupBy: SessionListGroupBy) => void;
  showEmptyProjects: boolean;
  onShowEmptyProjectsChange: (show: boolean) => void;
  testId: string;
}) {
  const locale = useLocale();

  return (
    <>
      <DropdownMenuSeparator className={SECTION_DIVIDER} />
      <ChoiceSection
        items={GROUP_BY_ITEMS}
        label={m.session_sidebar_group_by({}, { locale })}
        onValueChange={next => {
          labelOptions?.onGroupByGroupChange?.(null);
          onGroupByChange(next);
        }}
        options={groupByOptions}
        testId={`${testId}-group-by`}
        value={hasLabelGroupBy ? ("" as SessionListGroupBy) : groupBy}
      >
        {labelOptions?.onGroupByGroupChange ? (
          <LabelGroupRadioItems
            facets={labelOptions.facets}
            groupByGroup={labelOptions.groupByGroup ?? null}
            onGroupByGroupChange={labelOptions.onGroupByGroupChange}
            testId={testId}
          />
        ) : null}
        {!hasLabelGroupBy && groupBy === "project" ? (
          <DropdownMenuCheckboxItem
            checked={showEmptyProjects}
            className={SESSION_MENU_CHOICE_ITEM}
            data-testid={`${testId}-show-empty-projects`}
            onCheckedChange={checked => onShowEmptyProjectsChange(checked === true)}
          >
            <Icon as={FolderOpen} size="sm" />
            {m.session_sidebar_show_empty_projects({}, { locale })}
          </DropdownMenuCheckboxItem>
        ) : null}
      </ChoiceSection>
    </>
  );
}

/**
 * How a window shows its sessions, in one menu: order, grouping and filters (the folds have
 * their own toolbar control: `SessionFoldMenu` in the List, `SessionFoldAllButton` on the board). The List and the
 * Kanban render the same menu over the same window state.
 */
export function SessionViewOptionsMenu({
  sort,
  onSortChange,
  sortOptions = SESSION_LIST_SORTS,
  groupBy,
  onGroupByChange,
  groupByOptions,
  computerLayout,
  showEmptyProjects,
  onShowEmptyProjectsChange,
  hideChildren = true,
  onHideChildrenChange,
  showAutomation = false,
  onShowAutomationChange,
  archiveStopped,
  labelOptions,
  testId,
  className,
}: SessionViewOptionsMenuProps) {
  const locale = useLocale();

  const { hasLabelSort, hasLabelGroupBy, showGroupBySection, marked } = deriveViewOptionsState({
    groupBy,
    groupByOptions,
    computerLayout,
    hideChildren,
    onHideChildrenChange,
    showAutomation,
    onShowAutomationChange,
    labelOptions,
  });
  return (
    <DropdownMenu>
      {/* No tooltip: focus returns here when the menu closes, and an open tooltip would take
          the next Escape that should dismiss the surrounding dialog. The name says it all. */}
      <DropdownMenuTrigger
        aria-label={m.session_sidebar_view_options({}, { locale })}
        data-testid={`${testId}-view-options-trigger`}
        render={
          <Button
            className={cn(
              "shrink-0",
              // A non-default view reads as an active toggle: brand ink, no plate (DESIGN.md §9).
              marked && "text-brand-strong hover:text-brand-strong",
              className
            )}
            size="icon-sm"
            type="button"
            variant="quiet"
          />
        }
      >
        <Icon as={Settings2} size="sm" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-60">
        {labelOptions?.onColumnGroupChange ? (
          <>
            <LabelColumnsSection
              facets={labelOptions.facets}
              columnGroup={labelOptions.columnGroup ?? null}
              onColumnGroupChange={labelOptions.onColumnGroupChange}
              testId={testId}
            />
            <DropdownMenuSeparator className={SECTION_DIVIDER} />
          </>
        ) : null}
        <ChoiceSection
          items={SORT_ITEMS}
          label={m.session_sidebar_sort_by({}, { locale })}
          onValueChange={next => {
            labelOptions?.onSortGroupChange(null);
            onSortChange(next);
          }}
          options={sortOptions}
          testId={`${testId}-sort`}
          value={hasLabelSort ? ("" as SessionListSort) : sort}
        >
          {labelOptions ? (
            <LabelSortSubmenu
              facets={labelOptions.facets}
              sortGroup={labelOptions.sortGroup}
              onSortGroupChange={labelOptions.onSortGroupChange}
              testId={testId}
            />
          ) : null}
        </ChoiceSection>
        {showGroupBySection ? (
          <GroupByMenuSection
            groupBy={groupBy}
            groupByOptions={groupByOptions}
            hasLabelGroupBy={hasLabelGroupBy}
            labelOptions={labelOptions}
            onGroupByChange={onGroupByChange}
            onShowEmptyProjectsChange={onShowEmptyProjectsChange}
            showEmptyProjects={showEmptyProjects}
            testId={testId}
          />
        ) : null}
        {computerLayout ? (
          <>
            <DropdownMenuSeparator className={SECTION_DIVIDER} />
            <ChoiceSection
              items={COMPUTER_LAYOUT_ITEMS}
              label={m.session_sidebar_computers({}, { locale })}
              onValueChange={computerLayout.onValueChange}
              options={SESSION_LIST_COMPUTER_LAYOUTS}
              testId={`${testId}-computers`}
              value={computerLayout.value}
            />
          </>
        ) : null}
        <FilterSection
          hideChildren={hideChildren}
          onHideChildrenChange={onHideChildrenChange}
          onShowAutomationChange={onShowAutomationChange}
          showAutomation={showAutomation}
          testId={testId}
        />
        {archiveStopped ? (
          <>
            <DropdownMenuSeparator className={SECTION_DIVIDER} />
            <DropdownMenuItem
              data-testid={`${testId}-archive-stopped`}
              disabled={archiveStopped.running}
              onClick={archiveStopped.onSelect}
            >
              <Icon as={ArchiveX} size="sm" />
              {archiveStopped.label}
            </DropdownMenuItem>
          </>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** The Filter section: each item shows only where its surface passes a handler. */
function FilterSection({
  hideChildren,
  onHideChildrenChange,
  showAutomation,
  onShowAutomationChange,
  testId,
}: Pick<
  SessionViewOptionsMenuProps,
  "onHideChildrenChange" | "onShowAutomationChange" | "testId"
> & { hideChildren: boolean; showAutomation: boolean }) {
  const locale = useLocale();

  if (!onHideChildrenChange && !onShowAutomationChange) return null;
  return (
    <>
      <DropdownMenuSeparator className={SECTION_DIVIDER} />
      <DropdownMenuGroup>
        <DropdownMenuLabel>{m.session_sidebar_filter({}, { locale })}</DropdownMenuLabel>
        {onHideChildrenChange ? (
          <DropdownMenuCheckboxItem
            checked={hideChildren}
            className={SESSION_MENU_CHOICE_ITEM}
            data-testid={`${testId}-hide-children`}
            onCheckedChange={checked => onHideChildrenChange(checked === true)}
          >
            <Icon as={ListTree} size="sm" />
            {m.session_sidebar_hide_child_sessions({}, { locale })}
          </DropdownMenuCheckboxItem>
        ) : null}
        {onShowAutomationChange ? (
          <DropdownMenuCheckboxItem
            checked={showAutomation}
            className={SESSION_MENU_CHOICE_ITEM}
            data-testid={`${testId}-show-automation`}
            onCheckedChange={checked => onShowAutomationChange(checked === true)}
          >
            <Icon as={Zap} size="sm" />
            {m.session_sidebar_show_automation_runs({}, { locale })}
          </DropdownMenuCheckboxItem>
        ) : null}
      </DropdownMenuGroup>
    </>
  );
}
