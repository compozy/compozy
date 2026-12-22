import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useId, useState } from "react";
import {
  Button,
  Command,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
  Kbd,
  Spinner,
  cn,
} from "@compozy/ui";
import { Check, ChevronDown, Globe } from "@compozy/ui/icons";
import { useAddressFocus } from "../hooks/use-address-focus";
import { addressLinkKey, useAddressSelection } from "../hooks/use-address-selection";
import { BrowserSiteIcon } from "./browser-site-icon";
import { browserAddress, browserLocation, directAddress } from "../lib/browser-address";
import type { StartProps } from "./browser-start-page";

export function AddressField(
  props: StartProps & { input: string; onInput: (value: string) => void }
) {
  const locale = useLocale();

  const { input, onInput, readOnly } = props;
  const [show, setShow] = useState(false);
  const [rejected, setRejected] = useState<string>();
  const invalid = rejected === input || Boolean(props.openError);
  const field = useAddressFocus(!readOnly && props.focused !== false);
  const errorId = useId();
  const text = input.trim();
  const suggest = show && Boolean(text) && !readOnly;
  function submit(value: string, owner?: string) {
    const url = browserAddress(value, props.searchUrl);
    setShow(false);
    setRejected(url ? undefined : value);
    if (!url) return;
    if (owner) props.onOpen(url, owner);
    else props.onOpen(url);
  }
  const direct = Boolean(directAddress(text));
  const selection = useAddressSelection(props, direct);
  return (
    <Command
      shouldFilter={false}
      value={selection.value}
      onValueChange={selection.setValue}
      label={m.browser_address({}, { locale })}
      className="relative h-auto overflow-visible bg-transparent p-0"
      loop
    >
      <InputGroup className="h-11 rounded-lg bg-elevated">
        <AddressProfile {...props} />
        <div className="min-w-0 flex-1">
          <CommandInput
            asChild
            variant="quiet"
            value={input}
            onValueChange={value => {
              onInput(value);
              selection.setValue("");
              setShow(true);
              setRejected(undefined);
            }}
          >
            <InputGroupInput
              ref={field}
              aria-label={m.browser_address({}, { locale })}
              aria-expanded={suggest}
              aria-activedescendant={suggest ? selection.activeId : undefined}
              aria-invalid={invalid}
              aria-describedby={invalid ? errorId : undefined}
              placeholder={m.browser_search_or_enter_an_address({}, { locale })}
              disabled={readOnly}
              onBlur={() => setShow(false)}
              onFocus={() => setShow(true)}
              onKeyDown={event => {
                if (event.nativeEvent.isComposing) return;
                if (event.key === "Escape" && show) {
                  event.stopPropagation();
                  setShow(false);
                }
                if (event.key === "Enter" && !suggest) {
                  event.preventDefault();
                  event.stopPropagation();
                  submit(input);
                }
              }}
            />
          </CommandInput>
        </div>
        <InputGroupAddon align="inline-end">
          {props.opening ? (
            <Spinner aria-label={m.browser_opening_tab({}, { locale })} />
          ) : (
            <Kbd>↵</Kbd>
          )}
        </InputGroupAddon>
      </InputGroup>
      {invalid && (
        <p role="alert" id={errorId} className="mt-2 text-small-body text-destructive">
          {props.openError ?? m.browser_enter_an_http_or_https_address({}, { locale })}
        </p>
      )}
      {suggest && (
        <AddressSuggestions
          tabs={props.tabs}
          servers={props.servers}
          recent={props.recent}
          direct={direct}
          input={input}
          selection={selection}
          submit={submit}
          onOpenTab={id => {
            setShow(false);
            props.onOpenTab(id);
          }}
        />
      )}
    </Command>
  );
}

function AddressProfile(
  props: Pick<StartProps, "profiles" | "profile" | "readOnly" | "onProfile" | "onSettings">
) {
  const locale = useLocale();

  return (
    <InputGroupAddon>
      {props.profiles.length > 1 && (
        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <Button
                variant="ghost"
                size="sm"
                aria-label={m.browser_browser_profile({}, { locale })}
                disabled={props.readOnly}
              >
                {props.profiles.find(p => p.id === props.profile)?.name ??
                  m.browser_default({}, { locale })}
                <ChevronDown />
              </Button>
            }
          />
          <DropdownMenuContent>
            {props.profiles.map(p => (
              <DropdownMenuItem key={p.id} onClick={() => props.onProfile(p.id)}>
                {props.profile === p.id && <Check />} {p.name}
              </DropdownMenuItem>
            ))}
            <DropdownMenuSeparator />
            <DropdownMenuItem onClick={props.onSettings}>
              {m.browser_manage_profiles({}, { locale })}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </InputGroupAddon>
  );
}

function AddressSuggestions({
  tabs,
  servers,
  recent,
  direct,
  input,
  selection,
  submit,
  onOpenTab,
}: Pick<StartProps, "tabs" | "servers" | "recent" | "onOpenTab"> & {
  direct: boolean;
  input: string;
  selection: ReturnType<typeof useAddressSelection>;
  submit: (value: string, owner?: string) => void;
}) {
  const locale = useLocale();

  const text = input.trim();
  const addressOption = (
    <CommandItem {...selection.option("address")} onSelect={() => submit(input)}>
      <Globe />
      <span className="truncate">
        {direct
          ? m.browser_open_text({ text }, { locale })
          : m.browser_search_for_text({ text }, { locale })}
      </span>
    </CommandItem>
  );
  return (
    <CommandList
      className="absolute inset-x-0 top-full z-20 mt-1 rounded-lg border border-line bg-elevated p-1 shadow-pop"
      onMouseDown={event => event.preventDefault()}
    >
      {direct && addressOption}
      {tabs.length > 0 && (
        <CommandGroup heading={m.browser_open_tabs({}, { locale })}>
          {tabs.slice(0, 5).map(tab => (
            <CommandItem
              key={tab.id}
              {...selection.option("tab:" + tab.id)}
              onSelect={() => onOpenTab(tab.id)}
            >
              <BrowserSiteIcon src={tab.icon} />
              <span className={cn("truncate", tab.asleep && "text-muted-foreground")}>
                {tab.title}
              </span>
              {tab.project && <span className="truncate text-meta">{tab.project}</span>}
              {tab.asleep && (
                <span className="shrink-0 text-meta text-muted-foreground">
                  {m.browser_asleep({}, { locale })}
                </span>
              )}
              <span className="ms-auto truncate text-meta text-subtle">
                {browserLocation(tab.url).host}
              </span>
            </CommandItem>
          ))}
        </CommandGroup>
      )}
      {[
        { name: m.browser_dev_servers_2({}, { locale }), items: servers },
        { name: m.browser_recent({}, { locale }), items: recent },
      ].map(
        ({ name, items }) =>
          items.length > 0 && (
            <CommandGroup key={name} heading={name}>
              {items.slice(0, 4).map(item => (
                <CommandItem
                  {...selection.option(addressLinkKey(item))}
                  key={addressLinkKey(item)}
                  onSelect={() => submit(item.url, item.owner)}
                >
                  <span className="truncate">{item.title}</span>
                  {item.project && <span className="truncate text-meta">{item.project}</span>}
                  <span className="ms-auto truncate text-meta text-subtle">
                    {browserLocation(item.url).host}
                  </span>
                </CommandItem>
              ))}
            </CommandGroup>
          )
      )}
      {!direct && addressOption}
    </CommandList>
  );
}
