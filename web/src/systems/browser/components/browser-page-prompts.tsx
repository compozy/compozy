import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useProfileActionScope } from "../hooks/use-browser-window-actions";
import type { BrowserWindowOptions, BrowserWindowState } from "../hooks/use-browser-window";
import {
  browserPromptKey,
  useBrowserPagePrompt,
  useBrowserPromptOpener,
  type BrowserPagePromptOptions,
} from "../hooks/use-browser-page-prompt";
import { toast } from "@compozy/ui";
import type { RefObject } from "react";
import type { BrowserTab } from "../types";
import { browserLocation } from "../lib/browser-address";
import type { SelectMenu } from "./browser-page-prompt-views";
import {
  BrowserPageDialog,
  BrowserFileChooser,
  BrowserPageOptions,
  BrowserProfileConfirm,
} from "./browser-page-prompt-views";

interface PagePromptsProps extends BrowserPagePromptOptions {
  menu?: SelectMenu;
  onDismissMenu?: () => void;
}
export function BrowserPagePrompts(props: PagePromptsProps) {
  const locale = useLocale();

  const { tab, menu, send, onDismissMenu } = props;
  const key = browserPromptKey(tab);
  const opener = useBrowserPromptOpener(key !== undefined);
  if (key) return <PendingPrompt key={key} {...props} opener={opener} />;
  if (!menu?.options.length || !send || !onDismissMenu) return null;
  return (
    <BrowserPageOptions
      menu={menu}
      viewport={tab.viewport}
      onDismiss={onDismissMenu}
      onSelect={index => {
        const entry = menu.options[index];
        if (!entry || entry.disabled) return;
        const sent = send({
          type: "select_menu",
          index,
          value: entry.value,
          selector: menu.selector,
        });
        if (!sent) toast.error(m.browser_the_page_disconnected_try_again({}, { locale }));
      }}
    />
  );
}

function PendingPrompt({
  opener,
  ...props
}: PagePromptsProps & { opener: RefObject<HTMLElement | null> }) {
  const { tab, onRefresh } = props;
  const { auth, busy, error, returnFocus, answer, upload } = useBrowserPagePrompt(props, opener);
  const dialog = tab.pending_dialog;
  const chooser = tab.pending_file_choosers?.[0];
  const view = { host: browserLocation(tab.url).host, busy, error, returnFocus, onRefresh };
  if (dialog) {
    return <BrowserPageDialog {...view} dialog={dialog} auth={auth} answer={answer} />;
  }
  return chooser ? <BrowserFileChooser {...view} chooser={chooser} upload={upload} /> : null;
}

export function ProfileActionDialog({
  app,
  tab,
  view,
}: {
  app: BrowserWindowOptions;
  tab: BrowserTab;
  view: BrowserWindowState;
}) {
  const locale = useLocale();

  const clear = view.confirm === "clear";
  const preview = useProfileActionScope(app, tab.browser_profile, clear);
  const profile =
    tab.browser_profile === "default" ? m.browser_default({}, { locale }) : view.chrome.profile;
  const action = view.profileAction;
  const disabled =
    !preview.count || !profile || Boolean(preview.error) || view.locked || action.isPending;
  const error = action.error
    ? m.browser_error_some_tabs_may_have_changed_check_browser(
        { error: action.error.message },
        { locale }
      )
    : preview.error;
  return (
    <BrowserProfileConfirm
      profile={profile}
      count={preview.count}
      clear={clear}
      desktop={view.desktop}
      disabled={disabled}
      pending={action.isPending}
      error={error}
      onClose={() => view.setConfirm(undefined)}
      onConfirm={() => {
        if (view.confirm && !disabled) action.mutate(view.confirm);
      }}
    />
  );
}
