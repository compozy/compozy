import { useState, type ReactNode } from "react";
import {
  Button,
  ConnectionIndicator,
  Empty,
  HelpTip,
  NativeSelect,
  Progress,
  SearchInput,
  ToggleGroup,
  ToggleGroupItem,
  cn,
} from "@compozy/ui";
import { Archive, ArrowLeft, Tag, Layers, Plus, Settings as SettingsIcon } from "@compozy/ui/icons";
import { SettingsPageFrame } from "@/systems/settings/components/settings-page-frame";
import { SettingsGroupSkeleton } from "@/systems/settings/components/settings-page-skeleton";
import { SETTINGS_SECTIONS, SETTINGS_SECTION_GROUPS } from "@/systems/settings/lib/sections";
import {
  SettingsNavFrame,
  SettingsNavGroup,
  SettingsNavItemContent,
} from "@/systems/os/apps/settings/settings-nav-parts";
import {
  SETTINGS_NAV_ITEM_CLASS,
  settingsNavItemTone,
} from "@/systems/os/apps/settings/settings-nav-classes";
import { settingsConnectionLabel } from "@/systems/os/apps/settings/settings-connection-label";
import { DraftShell } from "../always-on-agents-shared/draft-shell";
import { groupsOf, normalize, toggle } from "./model";
import { useLabels } from "./workbench";
import { useCatalog } from "./catalog";
import { CatalogSection } from "./catalog-sections";
import { CatalogEditor } from "./catalog-editor";

const labelsSection = {
  slug: "labels",
  label: "Labels",
  icon: Tag,
  group: "workspace",
  keywords: "session labels groups",
};
const nav = SETTINGS_SECTIONS.some(section => section.slug === "labels")
  ? SETTINGS_SECTIONS
  : SETTINGS_SECTIONS.flatMap(section =>
      section.slug === "profiles" ? [section, labelsSection] : [section]
    );

function Navigation() {
  const [query, setQuery] = useState("");
  const visible = nav.filter(section =>
    normalize(section.label + " " + section.keywords).includes(normalize(query))
  );
  return (
    <SettingsNavFrame
      activeSlug="labels"
      search={
        <SearchInput
          placeholder="Search settings"
          aria-label="Search settings"
          value={query}
          onChange={setQuery}
          kbd="/"
          containerClassName="mt-2.5 w-full min-w-0"
        />
      }
      footer={
        <ConnectionIndicator label={settingsConnectionLabel("connected")} status="connected" />
      }
    >
      {SETTINGS_SECTION_GROUPS.map(group => {
        const items = visible.filter(section => section.group === group.id);
        if (!items.length) return null;
        return (
          <SettingsNavGroup label={group.label} key={group.id}>
            {items.map(item => {
              const active = item.slug === "labels";
              return (
                <button
                  key={item.slug}
                  type="button"
                  aria-current={active ? "page" : undefined}
                  disabled={!active}
                  className={cn(
                    SETTINGS_NAV_ITEM_CLASS,
                    settingsNavItemTone(active),
                    "text-left focus-visible:shadow-focus-ring"
                  )}
                  ref={node => {
                    if (active && node && window.innerWidth < 740)
                      node.scrollIntoView({ block: "nearest", inline: "center" });
                  }}
                  onClick={() => {
                    setQuery("");
                    document.getElementById("catalog-search")?.focus();
                  }}
                >
                  <SettingsNavItemContent section={item} isActive={active} />
                </button>
              );
            })}
          </SettingsNavGroup>
        );
      })}
      {!visible.length && (
        <p className="p-2 text-small-body text-subtle">No settings match “{query}”.</p>
      )}
    </SettingsNavFrame>
  );
}

function nextOwnerForProfile(
  remote: boolean,
  value: string
): ReturnType<typeof useLabels>["s"]["owner"] {
  if (value === "personal") return remote ? "omarchy-personal" : "local-personal";
  return remote ? "omarchy" : "local";
}

function CatalogOwnerBar({
  manager: m,
  remote,
  personal,
  showCreateActions,
  onOwnerChange,
}: {
  manager: ReturnType<typeof useCatalog>;
  remote: boolean;
  personal: boolean;
  showCreateActions: boolean;
  onOwnerChange: (owner: ReturnType<typeof useLabels>["s"]["owner"]) => void;
}) {
  return (
    <div className="flex flex-wrap items-center gap-2">
      <NativeSelect
        aria-label="Computer"
        value={remote ? "omarchy" : "local"}
        disabled={m.saving}
        onChange={e => onOwnerChange(e.target.value === "local" ? "local" : "omarchy")}
      >
        <option value="local">This computer</option>
        <option value="omarchy">omarchy</option>
      </NativeSelect>
      <NativeSelect
        aria-label="Profile"
        value={personal ? "personal" : "default"}
        disabled={m.saving}
        onChange={e => onOwnerChange(nextOwnerForProfile(remote, e.target.value))}
      >
        <option value="default">default</option>
        <option value="personal">personal</option>
      </NativeSelect>
      <HelpTip label="Where labels are available" side="bottom">
        Labels are shared across projects in this profile. Each computer has its own labels.
      </HelpTip>
      {showCreateActions && (
        <div className="ml-auto flex items-center gap-2">
          <Button
            variant="outline"
            disabled={m.stale || m.saving}
            onClick={() => m.edit({ kind: "group", value: { id: "", name: "", mode: "Single" } })}
          >
            <Layers />
            New group
          </Button>
          <Button disabled={m.stale || m.saving} onClick={() => m.create()}>
            <Plus />
            New label
          </Button>
        </div>
      )}
    </div>
  );
}

function CatalogLoadedContent({
  manager: m,
  count,
  empty,
  folded,
  onToggleFold,
}: {
  manager: ReturnType<typeof useCatalog>;
  count: number;
  empty: boolean;
  folded: string[];
  onToggleFold: (id: string) => void;
}) {
  const foldedSet = new Set(folded);
  const emptyTitle = m.query
    ? "No matching labels"
    : m.archived
      ? "No archived labels"
      : "No labels yet";
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <ToggleGroup
          aria-label="Show labels"
          value={[m.archived ? "archived" : "active"]}
          multiple={false}
          onValueChange={v => {
            if (!v.length) return;
            m.setArchived(v[0] === "archived");
            m.setQuery("");
            m.setError("");
          }}
        >
          <ToggleGroupItem value="active">Active</ToggleGroupItem>
          <ToggleGroupItem value="archived">Archived</ToggleGroupItem>
        </ToggleGroup>
        <SearchInput
          id="catalog-search"
          aria-label="Search labels"
          value={m.query}
          onChange={m.setQuery}
          placeholder="Search labels…"
          containerClassName="w-full min-w-0 sm:w-56"
        />
      </div>
      {count >= 100 && !m.archived && (
        <div className="flex flex-col gap-2 text-small-body text-muted-foreground">
          <Progress aria-label="100 active labels" value={count} />
          100 of 100 active labels. Archive a label to add another.
        </div>
      )}
      {m.stale && (
        <div role="alert" className="flex items-center gap-3 text-small-body">
          Labels changed in another window. Reload before editing.
          <Button variant="outline" size="sm" onClick={m.reload}>
            Reload
          </Button>
        </div>
      )}
      {m.error && !m.draft && (
        <p role="alert" className="text-small-body text-destructive">
          {m.error}
        </p>
      )}
      {empty ? (
        <Empty
          fill={false}
          icon={m.archived ? Archive : Tag}
          title={emptyTitle}
          action={
            m.query ? (
              <Button size="sm" variant="outline" onClick={() => m.setQuery("")}>
                Clear search
              </Button>
            ) : undefined
          }
        />
      ) : (
        <div className={cn("flex flex-col gap-4", m.readonly && "opacity-80")}>
          {groupsOf(m.book).map((g, i) => (
            <CatalogSection
              key={g.id}
              manager={m}
              group={g}
              index={i}
              collapsed={foldedSet.has(g.id)}
              onFold={() => onToggleFold(g.id)}
            />
          ))}
        </div>
      )}
      <CatalogEditor manager={m} />
    </>
  );
}

function Catalog() {
  const { s, patch } = useLabels();
  const m = useCatalog();
  const [folded, setFolded] = useState<string[]>([]);
  const count = m.book.labels.filter(l => !l.archived).length;
  const empty = m.archived || !!m.query ? !m.filtered.length : !count && !m.book.groups.length;
  const remote = s.owner.startsWith("omarchy");
  const personal = s.owner.endsWith("personal");
  return (
    <SettingsPageFrame slug="labels" width="form">
      <CatalogOwnerBar
        manager={m}
        remote={remote}
        personal={personal}
        showCreateActions={!m.readonly && !s.failed && !s.loading}
        onOwnerChange={owner => patch({ owner, notice: undefined })}
      />
      {s.loading ? (
        <div aria-busy="true" className="grid gap-4">
          <SettingsGroupSkeleton
            action
            rows={[
              { id: "a", control: "button" },
              { id: "b", control: "button" },
              { id: "c", control: "button" },
            ]}
          />
          <SettingsGroupSkeleton
            action
            rows={[
              { id: "d", control: "button" },
              { id: "e", control: "button" },
            ]}
          />
        </div>
      ) : s.failed ? (
        <Empty
          icon={Tag}
          title="Couldn’t load labels"
          fill={false}
          action={
            <Button variant="outline" onClick={() => patch({ failed: false })}>
              Retry
            </Button>
          }
        />
      ) : (
        <CatalogLoadedContent
          manager={m}
          count={count}
          empty={empty}
          folded={folded}
          onToggleFold={id => setFolded(toggle(folded, id))}
        />
      )}
    </SettingsPageFrame>
  );
}
export function Settings({ notices }: { notices: ReactNode }) {
  const { s, patch } = useLabels();
  const back = () => patch({ screen: s.back });
  return (
    <DraftShell
      app="sessions"
      title="Settings"
      glyph={<SettingsIcon />}
      scope="All projects"
      topbar={{
        crumb: "Labels",
        actions: (
          <Button variant="quiet" size="sm" onClick={back}>
            <ArrowLeft />
            Sessions
          </Button>
        ),
      }}
    >
      <div className="@container flex min-h-0 flex-1 flex-col">
        <div className="flex min-h-0 flex-1 flex-col @min-settings-takeover:flex-row">
          <Navigation />
          <div className="flex min-h-0 min-w-0 flex-1 flex-col">
            {notices}
            <Catalog key={s.owner} />
          </div>
        </div>
      </div>
    </DraftShell>
  );
}
