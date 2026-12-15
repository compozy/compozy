import { Fragment, useState } from "react";
import {
  Button,
  Checkbox,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  FiltersWithSearch,
  HelpTip,
  MenuTreeItems,
  NativeSelect,
  Pill,
  Popover,
  PopoverContent,
  PopoverTrigger,
  SearchInput,
  cn,
  type FilterFieldConfig,
  type MenuTreeNode,
} from "@compozy/ui";
import { FolderGit2, ListFilter, Settings2, Tag, X } from "@compozy/ui/icons";
import { computerName } from "@/systems/session/mocks/session-labels.fixtures";
import { choiceText, facetFor, groupText, normalize, toggle, type Facet } from "./model";
import { OPTION_ROW_CLASS } from "./move-helpers";
import { useLabels } from "./workbench";

export function ViewOptions() {
  const { s, patch, groups, board } = useLabels();
  const all = groups.filter(f => f.group.id);
  const single = all.filter(f => f.group.mode === "Single");
  const groupItems = (choices: Facet[]) =>
    choices.map(f => [f.group.id, groupText(f, groups)] as const);
  const nodes: MenuTreeNode[] = [];
  function axis(
    id: "columns" | "sort" | "groupBy" | "lanes",
    title: string,
    items: readonly (readonly [string, string])[]
  ) {
    const item = ([key, name]: readonly [string, string]): MenuTreeNode => ({
      kind: "item",
      id: key,
      label: name,
      checked: s[id] === key,
      onSelect: () => patch({ [id]: key, selected: [] }),
    });
    const children = items.map(item);
    const labelGroups = id === "sort" ? groupItems(all) : [];
    if (labelGroups.length)
      children.push({
        kind: "sub",
        id: "labels",
        label: "Labels",
        children: labelGroups.map(item),
      });
    const selected = [...items, ...labelGroups].find(([key]) => key === s[id]);
    nodes.push({ kind: "sub", id, label: title, hint: selected?.[1], children });
  }
  if (board) axis("columns", "Columns", [["status", "Status"], ...groupItems(single)]);
  axis("sort", "Sort by", [
    ["created", "Created"],
    ["name", "Name"],
    ["last_activity", "Last activity"],
    ["attention", "Attention first"],
    ...(!board ? [["manual", "Manual"] as const] : []),
  ]);
  if (!board || s.columns === "status") {
    axis(board ? "lanes" : "groupBy", "Group by", [
      ["none", "None"],
      ["project", "Project"],
      ["profile", "Profile"],
      ...groupItems(single),
    ]);
    if (board)
      nodes.push({
        id: "children",
        kind: "item",
        label: "Show child sessions",
        checked: s.showChildren,
        onSelect: () => patch({ showChildren: !s.showChildren }),
      });
  }
  if (s.scope === "all")
    nodes.push(
      { kind: "separator", id: "split" },
      {
        kind: "group",
        id: "computers",
        label: "Computers",
        children: ["Together", "Separate"].map((label, i) => ({
          id: label,
          kind: "item",
          label,
          checked: s.together === (i === 0),
          onSelect: () => patch({ together: i === 0 }),
        })),
      }
    );
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label="View options"
        render={
          <Button
            size="icon-sm"
            variant="quiet"
            className={cn(
              (board ? s.columns !== "status" : s.groupBy !== "none") && "text-brand-strong"
            )}
          />
        }
      >
        <Settings2 />
      </DropdownMenuTrigger>
      <DropdownMenuContent className="w-64" align="end">
        <MenuTreeItems host="dropdown" nodes={nodes} />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function LabelCriteria({ only }: { only?: string }) {
  const { s, patch, groups } = useLabels();
  const [query, setQuery] = useState("");
  const [ops, setOps] = useState<Record<string, string>>({});
  const empty = s.filters.some(f => f.field === "empty");
  function change(field: string, values: string[], operator: string) {
    const next = s.filters.filter(f => f.field !== field && f.field !== "empty");
    if (values.length) next.push({ field, id: field || "other", operator, values });
    patch({ filters: next, selected: [] });
  }
  return (
    <div
      className="flex max-h-[min(29rem,70dvh)] flex-col text-small-body"
      onKeyDown={e => {
        if (e.key !== "Escape" && e.key !== "Tab") e.stopPropagation();
      }}
    >
      <div className="flex items-center gap-1 p-2">
        <SearchInput
          aria-label="Find labels"
          value={query}
          onChange={setQuery}
          placeholder="Search labels…"
          containerClassName="min-w-0 flex-1"
        />
        <HelpTip label="How label filters work" side="bottom">
          Match any selected label within a group. Add another group to narrow the results.
        </HelpTip>
      </div>
      <div className="min-h-0 overflow-auto px-2 pb-2">
        {only !== undefined && !facetFor(groups, only) && (
          <p className="p-2 text-subtle">
            This group is unavailable. Remove the filter to see other sessions.
          </p>
        )}
        {only === undefined && !query && (
          <label className={OPTION_ROW_CLASS}>
            <Checkbox
              checked={empty}
              onCheckedChange={v =>
                patch({
                  filters: v
                    ? [{ id: "empty", field: "empty", operator: "is", values: ["empty"] }]
                    : [],
                  selected: [],
                })
              }
            />
            No labels
          </label>
        )}
        {groups.map(f => {
          const key = f.group.id;
          const groupIds = new Set(Object.values(f.groups));
          if (only !== undefined && !groupIds.has(only)) return null;
          const choices = f.options.filter(o =>
            normalize(f.group.name + " " + o.label.name).includes(normalize(query))
          );
          if (!choices.length && query) return null;
          if (!key && !choices.length) return null;
          const active = s.filters.find(x => groupIds.has(x.field));
          const values = active?.values ?? [];
          const valueSet = new Set(values);
          const op = active?.operator ?? ops[key] ?? "is";
          const missing = valueSet.has("missing");
          return (
            <section key={key} className="mt-1 border-t border-line-soft pt-1">
              <div className="flex min-h-9 items-center gap-2 px-2">
                <span className="min-w-0 flex-1 truncate font-medium" title={groupText(f, groups)}>
                  {groupText(f, groups)}
                </span>
                <NativeSelect
                  aria-label={f.group.name + " condition"}
                  size="sm"
                  value={op}
                  disabled={missing}
                  onChange={e => {
                    setOps({ ...ops, [key]: e.target.value });
                    if (values.length) change(active?.field ?? key, values, e.target.value);
                  }}
                >
                  <option value="is">is</option>
                  <option value="is_not">is not</option>
                </NativeSelect>
              </div>
              {choices.map(o => {
                const id = Object.values(o.ids).find(i => valueSet.has(i)) ?? o.label.id;
                const sources = Object.keys(o.ids)
                  .map(k => computerName(k === "local" ? "local" : "omarchy"))
                  .join(" and ");
                return (
                  <label className={OPTION_ROW_CLASS} key={id} title={sources}>
                    <Checkbox
                      checked={valueSet.has(id)}
                      onCheckedChange={() =>
                        change(
                          active?.field ?? key,
                          toggle(
                            values.filter(v => v !== "missing"),
                            id
                          ),
                          op
                        )
                      }
                    />
                    <Pill.Dot color={o.label.color} />
                    <span className="min-w-0 truncate">{choiceText(o, s.scope === "all")}</span>
                    <span className="sr-only">{sources}</span>
                  </label>
                );
              })}
              {key && !query && (
                <label className={OPTION_ROW_CLASS}>
                  <Checkbox
                    checked={missing}
                    onCheckedChange={v => change(active?.field ?? key, v ? ["missing"] : [], "is")}
                  />
                  No {f.group.name}
                </label>
              )}
            </section>
          );
        })}
        {query &&
          !groups.some(f =>
            f.options.some(o =>
              normalize(f.group.name + " " + o.label.name).includes(normalize(query))
            )
          ) && <p className="p-3 text-subtle">No labels found.</p>}
      </div>
      {s.filters.length > 0 && (
        <div className="border-t border-line p-1">
          <Button variant="quiet" size="sm" onClick={() => patch({ filters: [] })}>
            Clear filters
          </Button>
        </div>
      )}
    </div>
  );
}
export function FilterMenu() {
  const { s, patch, rows } = useLabels();
  const projects = [...new Set(rows.map(r => r.session.workspace_id))];
  const fields: FilterFieldConfig<string>[] = [
    {
      key: "labels",
      type: "multiselect",
      label: "Labels",
      icon: <Tag className="size-3.5" />,
      options: [],
      menuPopupClassName: "w-[min(19rem,90vw)] p-0",
      optionsRenderer: () => <LabelCriteria />,
    },
    {
      key: "project",
      type: "select",
      label: "Project",
      icon: <FolderGit2 className="size-3.5" />,
      options: projects.map(value => ({ value, label: value })),
    },
  ];
  const count = s.filters.length + Number(!!s.project);
  return (
    <FiltersWithSearch<string>
      fields={fields}
      filters={
        s.project ? [{ field: "project", id: "project", operator: "is", values: [s.project] }] : []
      }
      onChange={chips =>
        patch({ project: chips.find(c => c.field === "project")?.values[0] ?? "", selected: [] })
      }
      allowMultiple={false}
      showChips={false}
      size="sm"
      menuPopupClassName="w-60"
      trigger={
        <Button
          aria-label="Filter"
          variant="quiet"
          size="icon-sm"
          className={cn(count > 0 && "w-auto gap-1 px-1.5 text-brand-strong")}
        >
          <ListFilter />
          {count > 0 && <span className="text-micro @max-[225px]/sessions:hidden">{count}</span>}
        </Button>
      }
    />
  );
}

export function FilterChips() {
  const { s, groups, patch, clear } = useLabels();
  if (!s.filters.length && !s.project) return null;
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-1.5 px-3 pb-2 text-eyebrow">
      {s.project && (
        <Button variant="secondary" size="xs" onClick={() => patch({ project: "" })}>
          {s.project}
          <X />
        </Button>
      )}
      {s.filters.map((filter, index) => {
        const f = facetFor(groups, filter.field);
        const valueSet = new Set(filter.values);
        const missing = valueSet.has("missing");
        const names: string[] = [];
        for (const o of f?.options ?? []) {
          if (Object.values(o.ids).some(id => valueSet.has(id))) names.push(o.label.name);
        }
        const text =
          filter.field === "empty"
            ? "No labels"
            : missing
              ? f
                ? "No " + f.group.name
                : "Unavailable group"
              : [
                  f?.group.id ? f.group.name : "Label",
                  filter.operator === "is_not" ? "is not" : "is",
                  names?.join(" or ") || "Unavailable",
                ].join(" ");
        return (
          <Fragment key={filter.id}>
            {(index > 0 || s.project) && <span className="text-subtle">and</span>}
            <span className="flex min-w-0 max-w-full items-center rounded-pill bg-surface-2">
              <Popover>
                <PopoverTrigger
                  render={
                    <Button
                      variant="quiet"
                      size="xs"
                      className="min-w-0 shrink pr-1"
                      title={text}
                    />
                  }
                >
                  <span className="truncate">{text}</span>
                </PopoverTrigger>
                <PopoverContent className="w-[min(19rem,90vw)] p-0" align="start">
                  <LabelCriteria only={filter.field === "empty" ? undefined : filter.field} />
                </PopoverContent>
              </Popover>
              <Button
                aria-label={"Remove " + text}
                variant="quiet"
                size="icon-xs"
                onClick={() => patch({ filters: s.filters.filter(c => c.id !== filter.id) })}
              >
                <X />
              </Button>
            </span>
          </Fragment>
        );
      })}
      <Button variant="quiet" size="xs" onClick={clear}>
        Clear
      </Button>
    </div>
  );
}
