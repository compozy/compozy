import { useEffect, useId, useRef, useState } from "react";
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
} from "@compozy/ui";
import { Check, ChevronDown, Globe } from "@compozy/ui/icons";
import { BrowserSiteIcon } from "./browser-site-icon";
import { browserAddress, browserLocation, directAddress } from "../lib/browser-address";
import type { StartProps } from "./browser-start-page";

function useAddressFocus(active: boolean) {
  const field = useRef<HTMLInputElement>(null);
  const initialized = useRef(false);
  useEffect(() => {
    const node = field.current;
    if (!node || node.disabled || !active) return;
    if (!initialized.current) {
      node.focus();
      initialized.current = true;
    }
    function focus(event: KeyboardEvent) {
      if (
        (event.metaKey || event.ctrlKey) &&
        event.key.toLowerCase() === "l" &&
        node &&
        !node.closest("[inert]")
      ) {
        event.preventDefault();
        node.focus();
        node.select();
      }
    }
    window.addEventListener("keydown", focus);
    return () => window.removeEventListener("keydown", focus);
  }, [active]);
  return field;
}

// A typed URL moves ahead of matching tabs. Track the mounted option because
// cmdk can retain the previous option ID when the first result changes.
function useAddressSelection({ tabs, servers, recent }: StartProps, direct: boolean) {
  const [selected, setValue] = useState("");
  const first = tabs[0] ? "tab:" + tabs[0].id : (servers[0]?.url ?? recent[0]?.url);
  const value = selected || (direct ? "address" : (first ?? "address"));
  const [activeId, setActiveId] = useState<string>();
  function activeOption(node: HTMLDivElement | null) {
    if (node) setActiveId(node.id);
  }
  function option(candidate: string) {
    return { value: candidate, ref: candidate === value ? activeOption : undefined };
  }
  return { value, setValue, activeId, option };
}

export function AddressField(
  props: StartProps & { input: string; onInput: (value: string) => void }
) {
  const { input, onInput, readOnly } = props;
  const [show, setShow] = useState(false);
  const [rejected, setRejected] = useState<string>();
  const invalid = rejected === input || Boolean(props.openError);
  const field = useAddressFocus(!readOnly && props.focused !== false);
  const errorId = useId();
  const text = input.trim();
  const suggest = show && Boolean(text) && !readOnly;
  function submit(value: string) {
    const url = browserAddress(value, props.searchUrl);
    setShow(false);
    setRejected(url ? undefined : value);
    if (url) props.onOpen(url);
  }
  const direct = Boolean(directAddress(text));
  const selection = useAddressSelection(props, direct);
  const addressOption = (
    <CommandItem {...selection.option("address")} onSelect={() => submit(input)}>
      <Globe />
      <span className="truncate">{direct ? "Open " + text : "Search for “" + text + "”"}</span>
    </CommandItem>
  );
  return (
    <Command
      shouldFilter={false}
      value={selection.value}
      onValueChange={selection.setValue}
      label="Address"
      className="relative h-auto overflow-visible bg-transparent p-0"
      loop
    >
      <InputGroup className="h-11 rounded-lg bg-elevated">
        <InputGroupAddon>
          {props.profiles.length > 1 && (
            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <Button
                    variant="ghost"
                    size="sm"
                    aria-label="Browser profile"
                    disabled={readOnly}
                  >
                    {props.profiles.find(p => p.id === props.profile)?.name ?? "Default"}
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
                <DropdownMenuItem onClick={props.onSettings}>Manage profiles…</DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          )}
        </InputGroupAddon>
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
              aria-label="Address"
              aria-expanded={suggest}
              aria-activedescendant={suggest ? selection.activeId : undefined}
              aria-invalid={invalid}
              aria-describedby={invalid ? errorId : undefined}
              placeholder="Search or enter an address"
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
          {props.opening ? <Spinner aria-label="Opening tab" /> : <Kbd>↵</Kbd>}
        </InputGroupAddon>
      </InputGroup>
      {invalid && (
        <p role="alert" id={errorId} className="mt-2 text-small-body text-destructive">
          {props.openError ?? "Enter an HTTP or HTTPS address."}
        </p>
      )}
      {suggest && (
        <CommandList
          className="absolute inset-x-0 top-full z-20 mt-1 rounded-lg border border-line bg-elevated p-1 shadow-pop"
          onMouseDown={event => event.preventDefault()}
        >
          {direct && addressOption}
          {props.tabs.length > 0 && (
            <CommandGroup heading="Open tabs">
              {props.tabs.slice(0, 5).map(tab => (
                <CommandItem
                  key={tab.id}
                  {...selection.option("tab:" + tab.id)}
                  onSelect={() => {
                    setShow(false);
                    props.onOpenTab(tab.id);
                  }}
                >
                  <BrowserSiteIcon src={tab.icon} />
                  <span className="truncate">{tab.title}</span>
                  <span className="ms-auto truncate text-meta text-subtle">
                    {browserLocation(tab.url).host}
                  </span>
                </CommandItem>
              ))}
            </CommandGroup>
          )}
          {[
            { name: "Dev servers", items: props.servers },
            { name: "Recent", items: props.recent },
          ].map(
            ({ name, items }) =>
              items.length > 0 && (
                <CommandGroup key={name} heading={name}>
                  {items.slice(0, 4).map(item => (
                    <CommandItem
                      {...selection.option(item.url)}
                      key={item.url}
                      onSelect={() => submit(item.url)}
                    >
                      <span className="truncate">{item.title}</span>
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
      )}
    </Command>
  );
}
