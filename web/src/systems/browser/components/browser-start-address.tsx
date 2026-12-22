import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useId } from "react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  InputGroupAddon,
  Kbd,
  Spinner,
} from "@compozy/ui";
import { Check, ChevronDown, Search } from "@compozy/ui/icons";
import { useAddressFocus } from "../hooks/use-address-focus";
import { BrowserAddressCombobox } from "./browser-address-combobox";
import type { StartProps } from "./browser-start-page";

/** The address field of Start. An open request that fails keeps its message under the field. */
export function AddressField(
  props: StartProps & { input: string; onInput: (value: string) => void }
) {
  const locale = useLocale();

  const { input, onInput, readOnly, openError } = props;
  const field = useAddressFocus(!readOnly && props.focused !== false);
  const errorId = useId();
  return (
    <div className="flex flex-col gap-2">
      <BrowserAddressCombobox
        ref={field}
        value={input}
        onValueChange={onInput}
        sources={{
          tabs: props.tabs.map(tab => ({ ...tab, asleep: tab.group === "Dormant" })),
          servers: props.servers,
          recent: props.recent,
        }}
        searchUrl={props.searchUrl}
        groupClassName="h-11 rounded-lg bg-elevated"
        disabled={readOnly}
        aria-invalid={Boolean(openError)}
        aria-describedby={openError ? errorId : undefined}
        onNavigate={(url, owner) => {
          if (owner) props.onOpen(url, owner);
          else props.onOpen(url);
        }}
        onOpenTab={props.onOpenTab}
        leading={<AddressProfile {...props} />}
        trailing={
          <InputGroupAddon align="inline-end">
            {props.opening ? (
              <Spinner aria-label={m.browser_opening_tab({}, { locale })} />
            ) : (
              <Kbd>↵</Kbd>
            )}
          </InputGroupAddon>
        }
      />
      {openError && (
        <p role="alert" id={errorId} className="text-small-body text-destructive">
          {openError}
        </p>
      )}
    </div>
  );
}

function AddressProfile(
  props: Pick<StartProps, "profiles" | "profile" | "readOnly" | "onProfile" | "onSettings">
) {
  const locale = useLocale();

  return (
    <InputGroupAddon>
      {props.profiles.length > 1 ? (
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
      ) : null}
      <Search aria-hidden="true" className="text-subtle" />
    </InputGroupAddon>
  );
}
