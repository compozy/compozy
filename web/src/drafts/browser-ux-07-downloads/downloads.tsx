/** The downloads of this Browser: a button in the address row and its list. */
import { Download, FolderOpen, X } from "@compozy/ui/icons";
import type { ReactNode } from "react";
import {
  Button,
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
  Progress,
  Spinner,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
} from "@compozy/ui";

export interface DownloadItem {
  id: string;
  name: string;
  size: string;
  status: "progress" | "done" | "failed" | "kept";
  /** Percent, while the file downloads. */
  progress?: number;
  /** Why the file failed, or why it was not saved by itself. */
  note?: string;
}

type Change = (id: string, fields: Partial<DownloadItem> | null) => void;

function detail(item: DownloadItem): string {
  if (item.status === "progress") return `${item.progress}% of ${item.size}`;
  if (item.status === "failed") return item.note ?? "Download failed";
  return [item.size, item.note].filter(Boolean).join(" · ");
}

/** The file type, always readable: a long name loses its extension first. */
function FileTile({ name }: { name: string }) {
  const type = name.includes(".") ? name.split(".").at(-1)! : "file";
  return (
    <span
      aria-hidden="true"
      className="grid size-9 shrink-0 place-items-center overflow-hidden rounded-sm bg-surface-2 text-micro font-medium text-muted-foreground uppercase"
    >
      {type.slice(0, 4)}
    </span>
  );
}

function IconAction({
  label,
  tip,
  onClick,
  children,
}: {
  label: string;
  tip: string;
  onClick?: () => void;
  children: ReactNode;
}) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type="button"
            size="icon-sm"
            variant="quiet"
            aria-label={label}
            onClick={onClick}
          />
        }
      >
        {children}
      </TooltipTrigger>
      <TooltipContent>{tip}</TooltipContent>
    </Tooltip>
  );
}

function RowAction({ item, onChange }: { item: DownloadItem; onChange: Change }) {
  if (item.status === "progress") {
    return (
      <IconAction
        label={`Cancel ${item.name}`}
        tip="Cancel"
        onClick={() => onChange(item.id, null)}
      >
        <X aria-hidden="true" />
      </IconAction>
    );
  }
  if (item.status === "done") {
    return (
      <IconAction label={`Show ${item.name} in its folder`} tip="Show in folder">
        <FolderOpen aria-hidden="true" />
      </IconAction>
    );
  }
  return (
    <Button
      type="button"
      size="sm"
      variant="secondary"
      onClick={() => onChange(item.id, { status: "done", note: undefined })}
    >
      {item.status === "failed" ? "Retry" : "Save"}
    </Button>
  );
}

function DownloadRow({ item, onChange }: { item: DownloadItem; onChange: Change }) {
  return (
    <li className="flex items-center gap-3 px-3.5 py-2.5">
      <FileTile name={item.name} />
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <p className="truncate text-small-body font-medium text-fg" title={item.name}>
          <bdi>{item.name}</bdi>
        </p>
        <p
          className={cn(
            "truncate text-meta tabular-nums",
            item.status === "failed" ? "text-destructive" : "text-muted-foreground"
          )}
        >
          {detail(item)}
        </p>
        {item.status === "progress" ? (
          <Progress
            aria-label={`Downloading ${item.name}`}
            value={item.progress ?? 0}
            className="mt-1 [&_[data-slot=progress-track]]:h-1"
          />
        ) : null}
      </div>
      <span className="flex shrink-0 justify-end">
        <RowAction item={item} onChange={onChange} />
      </span>
    </li>
  );
}

export function Downloads({
  items,
  defaultOpen,
  onChange,
  onClear,
}: {
  items: readonly DownloadItem[];
  defaultOpen?: boolean;
  onChange: Change;
  /** Removes the finished files from the list. A file in progress stays. */
  onClear: () => void;
}) {
  if (items.length === 0) return null;
  const active = items.some(item => item.status === "progress");
  return (
    <Popover defaultOpen={defaultOpen}>
      <PopoverTrigger
        render={
          <Button
            type="button"
            variant="quiet"
            size="sm"
            aria-label={active ? "Downloads, in progress" : `Downloads, ${items.length}`}
          />
        }
      >
        {active ? <Spinner className="size-4" /> : <Download />}
        <span className="tabular-nums">{items.length}</span>
      </PopoverTrigger>
      <PopoverContent
        align="end"
        className="w-90 max-w-[var(--available-width)] gap-0 overflow-hidden p-0"
      >
        <div className="flex h-11 shrink-0 items-center justify-between border-b border-line pr-2 pl-3.5">
          <PopoverTitle className="text-small-body font-medium">Downloads</PopoverTitle>
          {items.some(item => item.status !== "progress") ? (
            <Button type="button" size="sm" variant="quiet" onClick={onClear}>
              Clear list
            </Button>
          ) : null}
        </div>
        <ul className="max-h-80 overflow-y-auto py-1.5">
          {items.map(item => (
            <DownloadRow key={item.id} item={item} onChange={onChange} />
          ))}
        </ul>
      </PopoverContent>
    </Popover>
  );
}
