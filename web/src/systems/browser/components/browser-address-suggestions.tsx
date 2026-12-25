import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import type { Ref } from "react";
import { Button, CommandItem, CommandList, cn } from "@compozy/ui";
import { Globe, History, Search, ServerIcon } from "@compozy/ui/icons";
import type { AddressSuggestion } from "../lib/browser-address-suggestions";
import { BrowserSiteIcon } from "./browser-site-icon";

const icons = {
  host: Globe,
  server: ServerIcon,
  visit: History,
  open: Globe,
  search: Search,
};

function SuggestionIcon({ item }: { item: AddressSuggestion }) {
  if (item.kind === "tab")
    return (
      <span className={cn("shrink-0", item.asleep && "opacity-45 grayscale")}>
        <BrowserSiteIcon src={item.icon} />
      </span>
    );
  const Icon = icons[item.kind];
  return <Icon aria-hidden="true" className="size-4 text-subtle" />;
}

export function BrowserAddressSuggestions({
  items,
  active,
  activeRef,
  listRef,
  onChoose,
}: {
  items: readonly AddressSuggestion[];
  active?: string;
  /** Receives the mounted option of `active`, to connect it to the field. */
  activeRef?: Ref<HTMLDivElement>;
  listRef?: Ref<HTMLDivElement>;
  onChoose: (item: AddressSuggestion) => void;
}) {
  const locale = useLocale();
  return (
    <CommandList ref={listRef} label={m.browser_suggestions({}, { locale })} className="max-h-90">
      {items.map(item => (
        <CommandItem
          key={item.id}
          ref={item.id === active ? activeRef : undefined}
          value={item.id}
          className="h-9 gap-2.5"
          onSelect={() => onChoose(item)}
        >
          <SuggestionIcon item={item} />
          {/* The spaces separate the parts in the accessible name. A flex row does not draw them. */}
          <span className="min-w-0 truncate">{item.title}</span>{" "}
          <span className="min-w-0 flex-1 truncate text-meta text-muted-foreground">
            {item.detail}
          </span>{" "}
          {item.kind === "tab" && (
            <span className="shrink-0 text-meta text-muted-foreground">
              {m.browser_switch_to_tab({}, { locale })}
            </span>
          )}
        </CommandItem>
      ))}
    </CommandList>
  );
}

/** The message for an address that cannot open. */
export function BrowserAddressError({
  id,
  message,
  onEdit,
}: {
  id?: string;
  message: string;
  onEdit: () => void;
}) {
  const locale = useLocale();
  return (
    <div className="flex items-center gap-3 py-0.5 pr-0.5 pl-2.5 text-small-body">
      <p role="alert" id={id} className="min-w-0 flex-1 text-destructive">
        {message}
      </p>
      <Button size="sm" variant="ghost" tabIndex={-1} onClick={onEdit}>
        {m.browser_edit({}, { locale })}
      </Button>
    </div>
  );
}
