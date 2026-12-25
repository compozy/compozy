/** What hangs from the address field: suggestions, the message for a bad address, blocked pop-ups. */
import { AppWindow, Globe, History, Search, ServerIcon, type LucideIcon } from "@compozy/ui/icons";
import type { ReactNode } from "react";
import { createPortal } from "react-dom";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
  InputGroupAddon,
  InputGroupButton,
  cn,
} from "@compozy/ui";

import type { Page } from "../browser-ux-shared/model";
import { SiteIcon } from "../browser-ux-shared/site-icon";
import type { Box } from "./hooks/use-field-box";

export interface Suggestion {
  id: string;
  kind: "tab" | "server" | "visit" | "open" | "search";
  title: string;
  detail?: string;
  page?: Page;
  url: string;
}

const ICONS: Record<Exclude<Suggestion["kind"], "tab">, LucideIcon> = {
  server: ServerIcon,
  visit: History,
  open: Globe,
  search: Search,
};

/** Past this width, the page title and its action are too far apart. */
const LIST_WIDTH = 760;

/** A short message takes its own width. A list takes the field's width, up to a readable limit. */
export function FieldPanel({
  box,
  fit,
  children,
}: {
  box: Box | null;
  fit?: boolean;
  children: ReactNode;
}) {
  if (!box) return null;
  return (
    <div className="relative z-30 h-0">
      <div
        className="absolute top-1 rounded-lg bg-elevated p-1 shadow-pop"
        style={{
          left: box.left,
          maxWidth: box.width,
          width: fit ? "max-content" : Math.min(box.width, LIST_WIDTH),
        }}
      >
        {children}
      </div>
    </div>
  );
}

export function Suggestions({
  items,
  highlighted,
  onHighlight,
  onChoose,
}: {
  items: readonly Suggestion[];
  highlighted: number;
  onHighlight: (index: number) => void;
  onChoose: (item: Suggestion) => void;
}) {
  return (
    <div id="address-suggestions" role="listbox" aria-label="Suggestions">
      {items.map((item, index) => {
        const Icon = item.kind === "tab" ? null : ICONS[item.kind];
        return (
          <button
            key={item.id}
            id={`suggestion-${index}`}
            type="button"
            role="option"
            tabIndex={-1}
            aria-selected={index === highlighted}
            className={cn(
              "flex h-9 w-full items-center gap-2.5 rounded-md px-2.5 text-left text-small-body",
              index === highlighted && "bg-hover"
            )}
            onMouseDown={event => event.preventDefault()}
            onMouseMove={() => onHighlight(index)}
            onClick={() => onChoose(item)}
          >
            {item.page ? <SiteIcon site={item.page.site} /> : null}
            {Icon ? <Icon aria-hidden="true" className="size-4 shrink-0 text-subtle" /> : null}
            <span className="min-w-0 truncate">{item.title}</span>
            <span className="min-w-0 flex-1 truncate text-meta text-muted-foreground">
              {item.detail}
            </span>
            {item.kind === "tab" ? (
              <span className="shrink-0 text-meta text-muted-foreground">Switch to tab</span>
            ) : null}
          </button>
        );
      })}
    </div>
  );
}

/** The mark at the end of the field. Its menu opens each blocked pop-up as a tab. */
export function BlockedPopups({
  field,
  urls,
  defaultOpen,
  onOpen,
}: {
  field: HTMLElement | null;
  urls: readonly string[];
  defaultOpen: boolean;
  onOpen: (url: string) => void;
}) {
  if (!field || urls.length === 0) return null;
  const label = urls.length === 1 ? "1 pop-up blocked" : `${urls.length} pop-ups blocked`;
  return createPortal(
    <InputGroupAddon align="inline-end">
      <DropdownMenu defaultOpen={defaultOpen}>
        <DropdownMenuTrigger render={<InputGroupButton size="xs" aria-label={label} />}>
          <AppWindow aria-hidden="true" />
          {urls.length > 1 ? <span className="tabular-nums">{urls.length}</span> : null}
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-80">
          <DropdownMenuGroup>
            <DropdownMenuLabel>{label}</DropdownMenuLabel>
            {urls.map(url => (
              <DropdownMenuItem key={url} onClick={() => onOpen(url)}>
                <span className="min-w-0 flex-1 truncate">{url.replace(/^https?:\/\//, "")}</span>
                <span className="text-meta text-muted-foreground">Open</span>
              </DropdownMenuItem>
            ))}
          </DropdownMenuGroup>
        </DropdownMenuContent>
      </DropdownMenu>
    </InputGroupAddon>,
    field
  );
}
