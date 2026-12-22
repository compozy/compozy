import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useState } from "react";
import {
  InputGroupAddon,
  InputGroupButton,
  Kbd,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";
import { ShieldCheck } from "@compozy/ui/icons";
import { emptyAddressSources } from "../lib/browser-address-suggestions";
import { fixedBrowserShortcuts } from "../lib/browser-shortcut-labels";
import { BrowserAddressCombobox } from "./browser-address-combobox";
import { BrowserBlockedPopups } from "./browser-blocked-popups";
import type { BrowserChromeBarProps } from "./browser-chrome-bar";
import { BrowserSiteIcon } from "./browser-site-icon";

const ignore = () => undefined;

/** The address of the open page. A draft lives only while the field has the focus. */
export function BrowserChromeAddress(props: BrowserChromeBarProps) {
  const locale = useLocale();

  const { url, locked, zoom, shortcuts = fixedBrowserShortcuts } = props;
  const [draft, setDraft] = useState<string>();
  return (
    <BrowserAddressCombobox
      ref={props.addressRef}
      data-browser-address=""
      aria-keyshortcuts="Meta+L Control+L"
      blurOnDone
      tooltip={
        <>
          {m.browser_address({}, { locale })}
          {shortcuts.address && <Kbd>{shortcuts.address}</Kbd>}
        </>
      }
      value={draft ?? url}
      onValueChange={setDraft}
      sources={props.places ?? emptyAddressSources}
      searchUrl={props.searchUrl}
      readOnly={locked}
      groupClassName={props.incognito ? "bg-info-tint" : undefined}
      onFocus={event => {
        setDraft(event.target.value);
        event.target.select();
      }}
      onBlur={() => setDraft(undefined)}
      onEscape={() => setDraft(url)}
      onNavigate={props.navigate}
      onOpenTab={props.onOpenTab ?? ignore}
      leading={
        <InputGroupAddon>
          {props.incognito ? <ShieldCheck /> : <BrowserSiteIcon src={props.favicon} />}
        </InputGroupAddon>
      }
      trailing={
        <>
          {zoom !== 100 && (
            <InputGroupAddon align="inline-end">
              <Tooltip>
                <TooltipTrigger
                  render={
                    <InputGroupButton
                      size="xs"
                      aria-label={m.browser_reset_zoom({}, { locale })}
                      disabled={locked}
                      onClick={() => props.setZoom(100)}
                    />
                  }
                >
                  {zoom}%
                </TooltipTrigger>
                <TooltipContent>
                  {m.browser_reset_zoom({}, { locale })}
                  {shortcuts.zoomReset && <Kbd>{shortcuts.zoomReset}</Kbd>}
                </TooltipContent>
              </Tooltip>
            </InputGroupAddon>
          )}
          {props.onOpenPopup && (
            <BrowserBlockedPopups
              items={props.popups ?? []}
              disabled={props.viewer}
              onOpen={props.onOpenPopup}
            />
          )}
        </>
      }
    />
  );
}
