import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@compozy/ui";
import { FolderGit2, GitBranch } from "@compozy/ui/icons";

import type { WorkspacePayload } from "@/systems/workspace";

import type { FilesAppRootOption } from "../lib/files-app-roots";

const CHECKOUT_VALUE = "__checkout__";

/** The Files window's project switcher (US-002.AC-3): live projects only. */
export function FilesProjectSwitcher({
  workspaceId,
  workspaceName,
  projects,
  onSwitch,
}: {
  workspaceId: string;
  /** Shown when the current project left the list (archived). */
  workspaceName: string;
  projects: readonly WorkspacePayload[];
  onSwitch: (workspaceId: string) => void;
}) {
  const locale = useLocale();

  return (
    <Select
      value={workspaceId}
      onValueChange={next => {
        if (typeof next === "string" && next !== "" && next !== workspaceId) onSwitch(next);
      }}
    >
      <SelectTrigger
        size="sm"
        variant="quiet"
        aria-label={m.files_project({}, { locale })}
        className="min-w-0 shrink"
        data-testid="files-project-switcher"
      >
        <FolderGit2 aria-hidden className="size-3.5 text-subtle" />
        <SelectValue className="min-w-0">
          <span dir="auto" className="min-w-0 truncate">
            {workspaceName}
          </span>
        </SelectValue>
      </SelectTrigger>
      <SelectContent align="start" alignItemWithTrigger={false}>
        {projects.map(project => (
          <SelectItem
            key={project.id}
            value={project.id}
            data-testid={`files-project-option-${project.id}`}
          >
            {project.name}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

/**
 * The root picker: the project checkout plus every ready worktree, with its branch. A worktree has a
 * name of its own; the checkout has none, so its branch also shows in the closed picker, where the
 * window head has room for it.
 */
export function FilesRootPicker({
  options,
  worktreeId,
  onSelect,
}: {
  options: readonly FilesAppRootOption[];
  worktreeId: string | null;
  onSelect: (worktreeId: string | null) => void;
}) {
  const locale = useLocale();

  const value = worktreeId ?? CHECKOUT_VALUE;
  const current = options.find(option => (option.worktreeId ?? CHECKOUT_VALUE) === value);
  return (
    <Select
      value={value}
      onValueChange={next => {
        if (typeof next !== "string" || next === value) return;
        onSelect(next === CHECKOUT_VALUE ? null : next);
      }}
    >
      <SelectTrigger
        size="sm"
        variant="quiet"
        aria-label={m.files_root({}, { locale })}
        className="min-w-0 shrink-[2]"
        data-testid="files-root-picker"
      >
        <GitBranch aria-hidden className="size-3.5 text-subtle" />
        <SelectValue className="min-w-0">
          <span className="flex min-w-0 items-baseline gap-1.5">
            <span dir="auto" className="min-w-0 truncate">
              {current?.label ?? m.files_worktree_unavailable({}, { locale })}
            </span>
            {current?.worktreeId === null && current.branch ? (
              <span
                dir="ltr"
                title={current.branch}
                className="hidden min-w-0 truncate font-mono text-xs text-subtle @lg/topbar:inline"
              >
                {current.branch}
              </span>
            ) : null}
          </span>
        </SelectValue>
      </SelectTrigger>
      <SelectContent
        align="start"
        alignItemWithTrigger={false}
        className="min-w-[min(16rem,var(--available-width))] max-w-[min(24rem,var(--available-width))]"
      >
        {options.map(option => {
          const optionValue = option.worktreeId ?? CHECKOUT_VALUE;
          return (
            <SelectItem
              key={optionValue}
              value={optionValue}
              data-testid={`files-root-option-${optionValue}`}
            >
              <span className="flex min-w-0 flex-col gap-0.5 whitespace-normal wrap-anywhere">
                <bdi>{option.label}</bdi>
                {option.branch && option.branch !== option.label ? (
                  <span dir="ltr" className="font-mono text-xs text-muted-foreground">
                    {option.branch}
                  </span>
                ) : null}
              </span>
            </SelectItem>
          );
        })}
      </SelectContent>
    </Select>
  );
}
