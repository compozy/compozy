import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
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
import { Download, FolderOpen, X, type LucideIcon } from "@compozy/ui/icons";
import { formatFileSize } from "@/lib/format-file-size";
import type { BrowserDownloadRow } from "../lib/browser-download";

type RowCallback = (item: BrowserDownloadRow) => void;

export interface BrowserDownloadsProps {
  items: readonly BrowserDownloadRow[];
  onSave: RowCallback;
  onCancel?: RowCallback;
  onRetry?: RowCallback;
  onShow?: RowCallback;
  /** Removes the files that are not in progress from the list. */
  onClear?: () => void;
  busy?: boolean;
  error?: string;
  defaultOpen?: boolean;
}

/** Null while the part that arrived is not known. */
function percentOf({ received, size }: BrowserDownloadRow) {
  return size && received !== undefined ? Math.min(99, Math.floor((received / size) * 100)) : null;
}

function rowDetail(item: BrowserDownloadRow, locale: Locale) {
  const { status = "kept", size, received, transfer, agent, error } = item;
  if (status === "failed") {
    if (item.reason === "expired") return m.browser_download_expired({}, { locale });
    return error || m.browser_download_failed({}, { locale });
  }
  if (status === "progress" && transfer && received === undefined)
    return [
      size !== undefined && formatFileSize(size, locale),
      m.browser_waiting_to_download({}, { locale }),
    ]
      .filter(Boolean)
      .join(" · ");
  if (status === "progress") {
    const percent = percentOf(item);
    return percent === null || size === undefined
      ? formatFileSize(received ?? size ?? 0, locale)
      : m.browser_percent_of_size(
          { percent: percent.toLocaleString(locale), size: formatFileSize(size, locale) },
          { locale }
        );
  }
  const note = agent
    ? m.browser_from_agent({ agent }, { locale })
    : status === "kept" && m.browser_not_saved_yet({}, { locale });
  return [size !== undefined && formatFileSize(size, locale), note].filter(Boolean).join(" · ");
}

/** The file type stays readable when a long name loses its end. */
function FileTile({ name }: { name: string }) {
  const locale = useLocale();
  const dot = name.lastIndexOf(".");
  const type = dot > 0 ? name.slice(dot + 1, dot + 5) : m.browser_file({}, { locale });
  return (
    <span
      aria-hidden="true"
      className="grid size-9 shrink-0 place-items-center overflow-hidden rounded-sm bg-surface-2 text-micro font-medium text-muted-foreground uppercase"
    >
      {type}
    </span>
  );
}

function IconAction({
  icon: Icon,
  label,
  tip,
  disabled,
  onClick,
}: {
  icon: LucideIcon;
  label: string;
  tip: string;
  disabled?: boolean;
  onClick: () => void;
}) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            size="icon-sm"
            variant="quiet"
            aria-label={label}
            disabled={disabled}
            onClick={onClick}
          />
        }
      >
        <Icon aria-hidden="true" />
      </TooltipTrigger>
      <TooltipContent>{tip}</TooltipContent>
    </Tooltip>
  );
}

type RowProps = Pick<
  BrowserDownloadsProps,
  "onSave" | "onCancel" | "onRetry" | "onShow" | "busy"
> & { item: BrowserDownloadRow };

function RowAction({ item, busy, onSave, onCancel, onRetry, onShow }: RowProps) {
  const locale = useLocale();
  const { name, status = "kept", received } = item;
  if (status === "progress")
    return onCancel && received !== undefined ? (
      <IconAction
        icon={X}
        label={m.browser_cancel_the_download_of_name({ name }, { locale })}
        tip={m.browser_cancel({}, { locale })}
        onClick={() => onCancel(item)}
      />
    ) : null;
  if (status === "done")
    return onShow ? (
      <IconAction
        icon={FolderOpen}
        label={m.browser_show_name_in_its_folder({ name }, { locale })}
        tip={m.browser_show_in_folder({}, { locale })}
        onClick={() => onShow(item)}
      />
    ) : null;
  const run = item.transfer ? undefined : status === "failed" ? onRetry : onSave;
  if (!run) return null;
  return (
    <Button
      size="sm"
      variant="secondary"
      disabled={busy}
      aria-label={
        status === "failed"
          ? m.browser_retry_the_download_of_name({ name }, { locale })
          : m.browser_save_name({ name }, { locale })
      }
      onClick={() => run(item)}
    >
      {status === "failed" ? m.browser_retry({}, { locale }) : m.browser_save({}, { locale })}
    </Button>
  );
}

function DownloadRow(props: RowProps) {
  const locale = useLocale();
  const { item } = props;
  return (
    <li className="flex items-center gap-3 px-3.5 py-2.5">
      <FileTile name={item.name} />
      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <p className="truncate text-small-body font-medium text-fg" title={item.name}>
          <bdi>{item.name}</bdi>
        </p>
        <p
          className={cn(
            "text-meta tabular-nums",
            item.status === "failed"
              ? "wrap-anywhere text-destructive"
              : "truncate text-muted-foreground"
          )}
        >
          {rowDetail(item, locale)}
        </p>
        {item.status === "progress" && (
          <Progress
            aria-label={m.browser_downloading_filename({ filename: item.name }, { locale })}
            value={percentOf(item)}
            className="mt-1"
          />
        )}
      </div>
      <RowAction {...props} />
    </li>
  );
}

/** The downloads of this page: a button in the toolbar and its list. */
export function BrowserDownloads({
  items,
  onClear,
  error,
  defaultOpen,
  ...actions
}: BrowserDownloadsProps) {
  const locale = useLocale();

  if (!items.length) return null;
  const active = items.some(item => item.status === "progress");
  const finished = items.some(item => item.status !== "progress");
  const count = items.length.toLocaleString(locale);
  return (
    <Popover defaultOpen={defaultOpen}>
      <Tooltip>
        <TooltipTrigger
          render={
            <PopoverTrigger
              render={
                <Button
                  variant="quiet"
                  size="sm"
                  aria-label={
                    active
                      ? m.browser_downloads_in_progress({}, { locale })
                      : m.browser_downloads_count({ count }, { locale })
                  }
                />
              }
            />
          }
        >
          {active ? <Spinner className="size-4" /> : <Download />}
          <span
            key={items[0]?.id}
            className="tabular-nums motion-safe:animate-pulse motion-safe:[animation-iteration-count:1]"
          >
            {count}
          </span>
        </TooltipTrigger>
        <TooltipContent>{m.browser_downloads({}, { locale })}</TooltipContent>
      </Tooltip>
      <PopoverContent
        align="end"
        className="w-90 max-w-[var(--available-width)] gap-0 overflow-hidden p-0"
      >
        <div className="flex h-11 shrink-0 items-center justify-between border-b border-line pr-2 pl-3.5">
          <PopoverTitle className="text-small-body font-medium">
            {m.browser_downloads({}, { locale })}
          </PopoverTitle>
          {onClear && finished && (
            <Button size="sm" variant="quiet" disabled={actions.busy} onClick={onClear}>
              {m.browser_clear_list({}, { locale })}
            </Button>
          )}
        </div>
        {error && (
          <p role="alert" className="px-3.5 pt-2.5 text-small-body text-destructive">
            {error}
          </p>
        )}
        <ul className="max-h-80 overflow-y-auto py-1.5">
          {items.map(item => (
            <DownloadRow key={item.id} item={item} {...actions} />
          ))}
        </ul>
      </PopoverContent>
    </Popover>
  );
}
