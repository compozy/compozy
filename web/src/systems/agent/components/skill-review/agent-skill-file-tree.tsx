import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
/**
 * The proposed skill's folders and files: a nested list of buttons, the open file marked current.
 * For an edit, each changed file is marked added, removed or modified.
 * The surrounding `nav` names it; no tree role, since it has no tree keyboard model.
 */
import { ChevronRight, FileCode, FileText, Folder, FolderOpen } from "@compozy/ui/icons";
import { useMemo, useState, type ReactNode } from "react";

import { cn } from "@compozy/ui";

import type { SkillReviewFile as SkillFile } from "../../lib/agent-skill-review";

interface TreeFolder {
  name: string;
  path: string;
  folders: TreeFolder[];
  files: SkillFile[];
}

function buildTree(files: readonly SkillFile[]): TreeFolder {
  const root: TreeFolder = { name: "", path: "", folders: [], files: [] };
  for (const file of files) {
    const parts = file.path.split("/");
    let folder = root;
    for (const part of parts.slice(0, -1)) {
      const path = folder.path ? `${folder.path}/${part}` : part;
      let next = folder.folders.find(item => item.name === part);
      if (!next) {
        next = { name: part, path, folders: [], files: [] };
        folder.folders.push(next);
      }
      folder = next;
    }
    folder.files.push(file);
  }
  return root;
}

/** Edit reviews mark each changed file; unchanged files carry no mark. */
const CHANGE_MARK = (locale: Locale) =>
  ({
    added: {
      letter: "A",
      get label() {
        return m.agent_added({}, { locale });
      },
      tone: "text-success",
    },
    removed: {
      letter: "D",
      get label() {
        return m.agent_removed({}, { locale });
      },
      tone: "text-destructive",
    },
    modified: {
      letter: "M",
      get label() {
        return m.agent_modified({}, { locale });
      },
      tone: "text-warning",
    },
  }) as const;

const ROW =
  "flex h-8 w-full min-w-0 items-center gap-1.5 rounded-sm pr-2 text-left text-small-body outline-none hover:bg-hover focus-visible:shadow-focus-ring";

function indent(depth: number) {
  return { paddingLeft: `${depth * 14 + 8}px` };
}

function TreeRowButton({
  depth,
  className,
  onClick,
  children,
  ...aria
}: {
  depth: number;
  className: string;
  onClick: () => void;
  children: ReactNode;
  "aria-expanded"?: boolean;
  "aria-current"?: "true";
}) {
  return (
    <button
      className={cn(ROW, className)}
      onClick={onClick}
      style={indent(depth)}
      type="button"
      {...aria}
    >
      {children}
    </button>
  );
}

function FolderRow({
  folder,
  depth,
  children,
}: {
  folder: TreeFolder;
  depth: number;
  children: ReactNode;
}) {
  const [open, setOpen] = useState(true);
  const Glyph = open ? FolderOpen : Folder;
  return (
    <li>
      <TreeRowButton
        aria-expanded={open}
        className="text-muted-foreground"
        depth={depth}
        onClick={() => setOpen(value => !value)}
      >
        <ChevronRight
          aria-hidden="true"
          className={cn(
            "size-3.5 shrink-0 text-faint transition-transform duration-base motion-reduce:transition-none",
            open && "rotate-90"
          )}
        />
        <Glyph aria-hidden="true" className="size-4 shrink-0 text-subtle" />
        <span className="truncate">{folder.name}</span>
      </TreeRowButton>
      {open ? <ul>{children}</ul> : null}
    </li>
  );
}

function FileRow({
  file,
  depth,
  selected,
  onSelect,
}: {
  file: SkillFile;
  depth: number;
  selected: boolean;
  onSelect: () => void;
}) {
  const locale = useLocale();

  const Glyph = file.language === "markdown" ? FileText : FileCode;
  const name = file.path.split("/").at(-1);
  const mark = file.change && file.change !== "unchanged" ? CHANGE_MARK(locale)[file.change] : null;
  return (
    <li>
      <TreeRowButton
        aria-current={selected ? "true" : undefined}
        className={selected ? "bg-selected text-fg" : "text-fg-2"}
        depth={depth + 1}
        onClick={onSelect}
      >
        <Glyph aria-hidden="true" className="size-4 shrink-0 text-subtle" />
        <span className={cn("truncate", file.change === "removed" && "line-through")}>{name}</span>
        <span className="ml-auto flex shrink-0 items-center gap-1.5">
          {file.automatic ? (
            <span
              aria-label={m.agent_runs_automatically({}, { locale })}
              className="size-1.5 shrink-0 rounded-full bg-warning"
              role="img"
            />
          ) : null}
          {mark ? (
            <span
              aria-label={mark.label}
              className={cn("font-mono text-transcript-caption font-medium", mark.tone)}
              role="img"
            >
              {mark.letter}
            </span>
          ) : null}
        </span>
      </TreeRowButton>
    </li>
  );
}

function FolderItems({
  folder,
  depth,
  selected,
  onSelect,
}: {
  folder: TreeFolder;
  depth: number;
  selected: string;
  onSelect: (path: string) => void;
}) {
  return (
    <>
      {folder.folders.map(child => (
        <FolderRow depth={depth} folder={child} key={child.path}>
          <FolderItems depth={depth + 1} folder={child} onSelect={onSelect} selected={selected} />
        </FolderRow>
      ))}
      {folder.files.map(file => (
        <FileRow
          depth={depth}
          file={file}
          key={file.path}
          onSelect={() => onSelect(file.path)}
          selected={file.path === selected}
        />
      ))}
    </>
  );
}

export function AgentSkillFileTree({
  files,
  selected,
  onSelect,
}: {
  files: readonly SkillFile[];
  selected: string;
  onSelect: (path: string) => void;
}) {
  const tree = useMemo(() => buildTree(files), [files]);
  return (
    <ul className="flex flex-col gap-0.5">
      <FolderItems depth={0} folder={tree} onSelect={onSelect} selected={selected} />
    </ul>
  );
}
