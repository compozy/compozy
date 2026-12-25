import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useId, type ComponentProps, type ReactNode } from "react";
import {
  Command,
  InputGroup,
  InputGroupInput,
  Popover,
  PopoverContent,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
} from "@compozy/ui";
import { useBrowserAddress, type BrowserAddressOptions } from "../hooks/use-browser-address";
import { BrowserAddressError, BrowserAddressSuggestions } from "./browser-address-suggestions";

export interface BrowserAddressComboboxProps
  extends
    BrowserAddressOptions,
    Omit<ComponentProps<typeof InputGroupInput>, "value" | "onChange" | "onKeyDown" | "children"> {
  /** Changes the class of the field's frame. */
  groupClassName?: string;
  /** Addons at the start and the end of the field. */
  leading?: ReactNode;
  trailing?: ReactNode;
  tooltip?: ReactNode;
}

/** One address field for Start and for the toolbar of a page. */
export function BrowserAddressCombobox({
  value,
  onValueChange,
  sources,
  searchUrl,
  onNavigate,
  onOpenTab,
  blurOnDone,
  onEscape,
  groupClassName,
  leading,
  trailing,
  tooltip,
  className,
  onFocus,
  onBlur,
  "aria-describedby": describedBy,
  "aria-invalid": ariaInvalid,
  ...inputProps
}: BrowserAddressComboboxProps) {
  const locale = useLocale();
  const errorId = useId();
  const {
    frame,
    items,
    active,
    listed,
    message,
    invalid,
    choose,
    correct,
    select,
    activeRef,
    listRef,
    input: fieldProps,
    focus,
    blur,
  } = useBrowserAddress(
    { value, onValueChange, sources, searchUrl, onNavigate, onOpenTab, blurOnDone, onEscape },
    !inputProps.readOnly && !inputProps.disabled
  );
  const input = (
    <InputGroupInput
      role="combobox"
      aria-label={m.browser_address({}, { locale })}
      aria-autocomplete="list"
      autoComplete="off"
      autoCorrect="off"
      autoCapitalize="off"
      spellCheck={false}
      placeholder={m.browser_search_or_enter_an_address({}, { locale })}
      {...inputProps}
      {...fieldProps}
      className={cn("text-ellipsis", className)}
      aria-invalid={invalid || ariaInvalid}
      aria-describedby={message ? errorId : describedBy}
      onFocus={event => {
        focus();
        onFocus?.(event);
      }}
      onBlur={event => {
        blur();
        onBlur?.(event);
      }}
    />
  );

  return (
    <Command
      shouldFilter={false}
      vimBindings={false}
      loop
      value={active ?? ""}
      onValueChange={select}
      label={m.browser_address({}, { locale })}
      className="h-auto min-w-0 flex-1 overflow-visible bg-transparent p-0"
    >
      <InputGroup ref={frame} className={cn("bg-sunken", groupClassName)}>
        {leading}
        {tooltip ? (
          <Tooltip disabled={listed || Boolean(message)}>
            <TooltipTrigger render={input} />
            <TooltipContent>{tooltip}</TooltipContent>
          </Tooltip>
        ) : (
          input
        )}
        {trailing}
      </InputGroup>
      <Popover open={listed || Boolean(message)}>
        <PopoverContent
          anchor={frame}
          align="start"
          role="presentation"
          initialFocus={false}
          finalFocus={false}
          className={cn(
            "gap-0 p-1",
            listed ? "w-(--anchor-width) max-w-190" : "w-max max-w-(--anchor-width)"
          )}
          // The field keeps the focus while the pointer uses the panel.
          onMouseDown={event => event.preventDefault()}
        >
          {listed && (
            <BrowserAddressSuggestions
              items={items}
              active={active}
              activeRef={activeRef}
              listRef={listRef}
              onChoose={choose}
            />
          )}
          {!listed && message && (
            <BrowserAddressError id={errorId} message={message} onEdit={correct} />
          )}
        </PopoverContent>
      </Popover>
    </Command>
  );
}
