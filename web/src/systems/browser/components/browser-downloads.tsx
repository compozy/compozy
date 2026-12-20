import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import {
  Button,
  Popover,
  PopoverContent,
  PopoverHeader,
  PopoverTitle,
  PopoverTrigger,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { Download, FileText } from "@compozy/ui/icons";
export interface BrowserDownloadRow {
  id: string;
  name: string;
  size?: number;
}
export function BrowserDownloads({
  items,
  onSave,
  onClear,
  busy,
  error,
}: {
  items: readonly BrowserDownloadRow[];
  onSave: (item: BrowserDownloadRow) => void;
  onClear?: () => void;
  busy?: boolean;
  error?: string;
}) {
  const locale = useLocale();

  if (!items.length) return null;
  return (
    <Popover>
      <Tooltip>
        <TooltipTrigger
          render={
            <PopoverTrigger
              render={
                <Button
                  variant="quiet"
                  size="sm"
                  aria-label={m.browser_downloads_count({ count: items.length }, { locale })}
                />
              }
            />
          }
        >
          <Download />
          <span
            key={items[0]?.id}
            className="tabular-nums motion-safe:animate-pulse motion-safe:[animation-iteration-count:1]"
          >
            {items.length}
          </span>
        </TooltipTrigger>
        <TooltipContent>{m.browser_downloads({}, { locale })}</TooltipContent>
      </Tooltip>
      <PopoverContent align="end" className="w-80 max-w-[var(--available-width)]">
        <PopoverHeader className="flex-row items-center justify-between">
          <PopoverTitle>{m.browser_downloads({}, { locale })}</PopoverTitle>
          {onClear && (
            <Button size="sm" variant="ghost" disabled={busy} onClick={onClear}>
              {m.browser_clear({}, { locale })}
            </Button>
          )}
        </PopoverHeader>
        {error && (
          <p role="alert" className="text-small-body text-destructive">
            {error}
          </p>
        )}
        <ul className="max-h-72 divide-y divide-line overflow-y-auto">
          {items.map(item => (
            <li key={item.id} className="flex items-center gap-2 py-2">
              <FileText className="size-4 shrink-0 text-subtle" />
              <div className="min-w-0 flex-1">
                <p className="truncate text-small-body">
                  <bdi>{item.name}</bdi>
                </p>
                {item.size !== undefined && (
                  <p className="text-meta text-muted-foreground">
                    {m.browser_size_bytes({ size: item.size.toLocaleString(locale) }, { locale })}
                  </p>
                )}
              </div>
              <Button
                size="sm"
                variant="secondary"
                disabled={busy}
                aria-label={m.browser_save_name({ name: item.name }, { locale })}
                onClick={() => onSave(item)}
              >
                {m.browser_save({}, { locale })}
              </Button>
            </li>
          ))}
        </ul>
      </PopoverContent>
    </Popover>
  );
}
