import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
  InputGroupAddon,
  InputGroupButton,
} from "@compozy/ui";
import { AppWindow } from "@compozy/ui/icons";

export interface BlockedPopup {
  id: string;
  url: string;
}

/** The quiet mark at the end of the address field. Its menu opens each blocked pop-up. */
export function BrowserBlockedPopups({
  items,
  disabled,
  onOpen,
}: {
  items: readonly BlockedPopup[];
  disabled?: boolean;
  onOpen: (popup: BlockedPopup) => void;
}) {
  const locale = useLocale();
  if (!items.length) return null;
  const label =
    items.length === 1
      ? m.browser_one_pop_up_blocked({}, { locale })
      : m.browser_count_pop_ups_blocked({ count: items.length.toLocaleString(locale) }, { locale });
  return (
    <InputGroupAddon align="inline-end">
      <DropdownMenu>
        <DropdownMenuTrigger render={<InputGroupButton size="xs" aria-label={label} />}>
          <AppWindow aria-hidden="true" />
          {items.length > 1 && (
            <span className="tabular-nums">{items.length.toLocaleString(locale)}</span>
          )}
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-80">
          <DropdownMenuGroup>
            <DropdownMenuLabel>{label}</DropdownMenuLabel>
            {items.map(item => (
              <DropdownMenuItem key={item.id} disabled={disabled} onClick={() => onOpen(item)}>
                <span className="min-w-0 flex-1 truncate">
                  <bdi>{item.url.replace(/^https?:\/\//i, "")}</bdi>
                </span>
                <span className="text-meta text-muted-foreground">
                  {m.browser_open({}, { locale })}
                </span>
              </DropdownMenuItem>
            ))}
          </DropdownMenuGroup>
        </DropdownMenuContent>
      </DropdownMenu>
    </InputGroupAddon>
  );
}
