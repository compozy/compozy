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
import { BrowserBlockedPopups, type BlockedPopup } from "./browser-blocked-popups";
import type { BrowserChromeBarProps } from "./browser-chrome-bar";
import { BrowserSiteIcon } from "./browser-site-icon";

const ignore = () => undefined;
const noPopups: readonly BlockedPopup[] = [];

/** The address of the open page. A draft lives only while the field has the focus. */
export function BrowserChromeAddress({
  url,
  locked,
  passive,
  zoom,
  viewer,
  incognito,
  favicon,
  addressRef,
  onAddressFocusChange,
  places = emptyAddressSources,
  searchUrl,
  popups = noPopups,
  shortcuts = fixedBrowserShortcuts,
  navigate,
  setZoom,
  onOpenTab = ignore,
  onOpenPopup,
}: BrowserChromeBarProps) {
  const locale = useLocale();

  const [draft, setDraft] = useState<string>();
  return (
    <BrowserAddressCombobox
      ref={addressRef}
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
      sources={places}
      searchUrl={searchUrl}
      readOnly={locked}
      groupClassName={incognito ? "bg-info-tint" : undefined}
      onFocus={event => {
        onAddressFocusChange?.(true);
        setDraft(event.target.value);
        event.target.select();
      }}
      onBlur={() => {
        onAddressFocusChange?.(false);
        setDraft(undefined);
      }}
      onEscape={() => setDraft(url)}
      onNavigate={navigate}
      onOpenTab={onOpenTab}
      leading={
        <InputGroupAddon>
          {incognito ? <ShieldCheck /> : <BrowserSiteIcon src={favicon} />}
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
                      disabled={locked && !passive}
                      onClick={() => setZoom(100)}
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
          {onOpenPopup && (
            <BrowserBlockedPopups items={popups} disabled={viewer} onOpen={onOpenPopup} />
          )}
        </>
      }
    />
  );
}
