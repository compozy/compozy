import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useProfileActionScope } from "../hooks/use-browser-window-actions";
import type { BrowserWindowOptions, BrowserWindowState } from "../hooks/use-browser-window";
import {
  useBrowserPagePrompt,
  type BrowserPagePromptOptions,
} from "../hooks/use-browser-page-prompt";
import {
  Button,
  ConfirmDialog,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  toast,
  useMeasure,
} from "@compozy/ui";
import type { BrowserTab } from "../types";
import { browserLocation } from "../lib/browser-address";
import { browserFrameRect } from "../lib/browser-input";
import type { BrowserWireEvent } from "../lib/browser-wire-client";

type SelectMenu = Extract<BrowserWireEvent, { type: "select_menu" }>;
interface PagePromptsProps extends BrowserPagePromptOptions {
  menu?: SelectMenu;
  onDismissMenu?: () => void;
}
export function BrowserPagePrompts(props: PagePromptsProps) {
  const locale = useLocale();

  const { tab, menu, send, onDismissMenu } = props;
  const dialog = tab.pending_dialog;
  const chooser = tab.pending_file_choosers?.[0];
  if (dialog || chooser) {
    const key = dialog
      ? [
          "dialog",
          dialog.dialog_id,
          dialog.document_gen,
          dialog.type,
          dialog.message,
          dialog.default_prompt,
        ]
      : ["chooser", chooser?.chooser_id, chooser?.document_gen];
    return <PendingPrompt key={JSON.stringify([tab.tab_id, tab.url, ...key])} {...props} />;
  }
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

function PendingPrompt(props: PagePromptsProps) {
  const { tab, onRefresh, send } = props;
  const { auth, busy, error, answer, onOpenStreamed, upload } = useBrowserPagePrompt(props);
  const dialog = tab.pending_dialog;
  const chooser = tab.pending_file_choosers?.[0];
  const view = { host: browserLocation(tab.url).host, busy, error, onRefresh };
  if (dialog) {
    return (
      <BrowserPageDialog
        {...view}
        dialog={dialog}
        auth={auth}
        credentialsAvailable={Boolean(send)}
        answer={answer}
        onOpenStreamed={onOpenStreamed}
      />
    );
  }
  return chooser ? <BrowserFileChooser {...view} chooser={chooser} upload={upload} /> : null;
}

interface PromptView {
  host: string;
  busy: boolean;
  error?: string;
  onRefresh: () => void;
}

function PromptError({ error, onRefresh }: Pick<PromptView, "error" | "onRefresh">) {
  const locale = useLocale();

  if (!error) return null;
  return (
    <div role="alert" className="flex items-center gap-2 text-small-body text-destructive">
      <span className="flex-1">{error}</span>
      <Button type="button" variant="secondary" size="sm" onClick={onRefresh}>
        {m.browser_refresh({}, { locale })}
      </Button>
    </div>
  );
}

function promptCopy(
  dialog: NonNullable<BrowserTab["pending_dialog"]>,
  host: string,
  auth: boolean,
  credentialsAvailable: boolean,
  canOpenStreamed: boolean,
  locale: Locale = getLocale()
) {
  if (auth) {
    const challenge = browserLocation(dialog.message).host;
    const title = challenge
      ? m.browser_sign_in_to_host({ host: challenge }, { locale })
      : m.browser_sign_in({}, { locale });
    if (credentialsAvailable)
      return { title, description: m.browser_enter_your_username_and_password({}, { locale }) };
    const description = canOpenStreamed
      ? m.browser_open_a_streamed_incognito_tab_to_sign_in({}, { locale })
      : m.browser_the_sign_in_address_is_unavailable_cancel_and({}, { locale });
    return { title, description };
  }
  if (dialog.type === "beforeunload") {
    return {
      title: m.browser_leave_this_page({}, { locale }),
      description: m.browser_you_may_lose_unsaved_changes({}, { locale }),
    };
  }
  return {
    title: host
      ? m.browser_host_says({ host }, { locale })
      : m.browser_page_message({}, { locale }),
    description: dialog.message || m.browser_this_page_needs_your_response({}, { locale }),
  };
}

export function BrowserPageDialog({
  host,
  dialog,
  auth,
  credentialsAvailable,
  busy,
  error,
  onRefresh,
  answer,
  onOpenStreamed,
}: PromptView & {
  dialog: NonNullable<BrowserTab["pending_dialog"]>;
  auth: boolean;
  credentialsAvailable: boolean;
  answer: (form?: FormData) => void;
  onOpenStreamed?: () => void;
}) {
  const locale = useLocale();

  const unavailable = auth && !credentialsAvailable;
  const leaving = dialog.type === "beforeunload";
  const alertOnly = dialog.type === "alert";
  const { title, description } = promptCopy(
    dialog,
    host,
    auth,
    credentialsAvailable,
    Boolean(onOpenStreamed),
    locale
  );
  return (
    <Dialog
      open
      onOpenChange={open => {
        if (!open && !busy) answer(alertOnly ? new FormData() : undefined);
      }}
    >
      <DialogContent showCloseButton={false}>
        <DialogHeader>
          <DialogTitle className="wrap-anywhere">{title}</DialogTitle>
          <DialogDescription className="max-h-48 overflow-auto wrap-anywhere whitespace-pre-wrap">
            {description}
          </DialogDescription>
        </DialogHeader>
        <form
          className="flex flex-col gap-3"
          onSubmit={event => {
            event.preventDefault();
            if (!busy && !unavailable) answer(new FormData(event.currentTarget));
          }}
        >
          {auth && !unavailable && (
            <>
              <Input
                disabled={busy}
                autoComplete="off"
                name="username"
                aria-label={m.browser_username({}, { locale })}
                placeholder={m.browser_username({}, { locale })}
              />
              <Input
                disabled={busy}
                type="password"
                autoComplete="off"
                name="password"
                aria-label={m.browser_password({}, { locale })}
                placeholder={m.browser_password({}, { locale })}
              />
            </>
          )}
          {dialog.type === "prompt" && (
            <Input
              disabled={busy}
              name="prompt"
              aria-label={m.browser_response({}, { locale })}
              defaultValue={dialog.default_prompt}
            />
          )}
          <PromptError error={error} onRefresh={onRefresh} />
          <DialogFooter>
            {!alertOnly && (
              <Button type="button" variant="ghost" disabled={busy} onClick={() => answer()}>
                {leaving ? m.browser_stay({}, { locale }) : m.browser_cancel({}, { locale })}
              </Button>
            )}
            {unavailable ? (
              onOpenStreamed && (
                <Button type="button" disabled={busy} onClick={onOpenStreamed}>
                  {m.browser_open_streamed({}, { locale })}
                </Button>
              )
            ) : (
              <Button type="submit" disabled={busy}>
                {auth
                  ? m.browser_sign_in({}, { locale })
                  : leaving
                    ? m.browser_leave({}, { locale })
                    : m.browser_ok({}, { locale })}
              </Button>
            )}
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

export function BrowserFileChooser({
  host,
  chooser,
  busy,
  error,
  onRefresh,
  upload,
}: PromptView & {
  chooser: BrowserTab["pending_file_choosers"][number];
  upload: (files: File[]) => void;
}) {
  const locale = useLocale();

  const label = chooser.multiple
    ? m.browser_choose_files({}, { locale })
    : m.browser_choose_a_file({}, { locale });
  return (
    <Dialog
      open
      onOpenChange={open => {
        if (!open && !busy) upload([]);
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="wrap-anywhere">
            {host
              ? m.browser_share_files_with_host({ host }, { locale })
              : m.browser_share_files_with_this_page({}, { locale })}
          </DialogTitle>
          <DialogDescription className="wrap-anywhere">
            {m.browser_only_select_files_you_want_to_share({}, { locale })}
          </DialogDescription>
        </DialogHeader>
        <label
          className="flex flex-col gap-3 rounded-lg border border-dashed border-line-strong bg-sunken p-4 text-small-body"
          onDragOver={event => event.preventDefault()}
          onDrop={event => {
            event.preventDefault();
            const files = Array.from(event.dataTransfer.files);
            if (!busy && files.length) upload(files);
          }}
        >
          {chooser.multiple
            ? m.browser_drop_files_here({}, { locale })
            : m.browser_drop_a_file_here({}, { locale })}
          <Input
            disabled={busy}
            aria-label={label}
            type="file"
            multiple={chooser.multiple}
            accept={chooser.accept?.join(",")}
            onChange={event => {
              const files = Array.from(event.currentTarget.files ?? []);
              event.currentTarget.value = "";
              if (files.length) upload(files);
            }}
          />
        </label>
        <PromptError error={error} onRefresh={onRefresh} />
        <DialogFooter>
          <Button variant="ghost" disabled={busy} onClick={() => upload([])}>
            {m.browser_cancel({}, { locale })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function BrowserPageOptions({
  menu,
  viewport,
  onSelect,
  onDismiss,
}: {
  menu: SelectMenu;
  viewport: BrowserTab["viewport"];
  onSelect: (index: number) => void;
  onDismiss: () => void;
}) {
  const locale = useLocale();

  const [measure, box] = useMeasure<HTMLDivElement>();
  const frame = browserFrameRect(box, viewport, 1);
  const selected = menu.options.findIndex(entry => entry.selected);
  return (
    <Select
      open
      value={selected < 0 ? null : String(selected)}
      onOpenChange={open => {
        if (!open) onDismiss();
      }}
      onValueChange={index => {
        if (index !== null) onSelect(Number(index));
      }}
    >
      <div ref={measure} className="pointer-events-none absolute inset-0">
        <SelectTrigger
          aria-label={m.browser_page_options({}, { locale })}
          className="absolute size-px min-w-0 border-0 p-0 opacity-0 data-[size=default]:h-px"
          style={{
            left: frame.left + ((menu.x ?? 0) * frame.width) / Math.max(1, viewport.width),
            top: frame.top + ((menu.y ?? 0) * frame.height) / Math.max(1, viewport.height),
          }}
        />
      </div>
      <SelectContent align="start" alignItemWithTrigger={false} className="min-w-40">
        {menu.options.map((entry, index) => (
          <SelectItem
            key={index + "-" + entry.label}
            value={String(index)}
            disabled={entry.disabled}
          >
            {entry.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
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

export function BrowserProfileConfirm({
  profile,
  count,
  clear,
  desktop,
  disabled,
  pending,
  error,
  onClose,
  onConfirm,
}: {
  profile?: string;
  count: number | undefined;
  clear: boolean;
  desktop?: boolean;
  disabled: boolean;
  pending: boolean;
  error?: string;
  onClose: () => void;
  onConfirm: () => void;
}) {
  const locale = useLocale();

  const affected =
    count === 1
      ? m.browser_count_tab({ count }, { locale })
      : m.browser_count_tabs({ count: count ?? 0 }, { locale });
  const description = clear
    ? m.browser_this_closes_tabs_in_profile_and_removes_cookies(
        { tabs: affected, profile: profile ?? "" },
        { locale }
      )
    : m.browser_this_reloads_tabs_in_profile_cookies_move_with(
        { tabs: affected, profile: profile ?? "" },
        { locale }
      );
  return (
    <ConfirmDialog
      open
      onOpenChange={open => {
        if (!open && !pending) onClose();
      }}
      title={
        clear
          ? m.browser_clear_browser_data({}, { locale })
          : m.browser_switch_all_tabs_in_this_browser_profile({}, { locale })
      }
      description={
        count != null && profile
          ? description
          : error
            ? undefined
            : m.browser_checking_which_tabs_use_this_profile({}, { locale })
      }
      note={m.browser_save_changes_on_each_page_before_you_continue({}, { locale })}
      noteTone="warning"
      tone={clear ? "destructive" : "warning"}
      cancelLabel={m.browser_cancel({}, { locale })}
      confirmLabel={
        clear
          ? m.browser_clear_data({}, { locale })
          : desktop
            ? m.browser_move_tabs_to_streamed({ tabs: affected }, { locale })
            : m.browser_move_tabs_to_this_computer({ tabs: affected }, { locale })
      }
      isPending={pending}
      confirmButtonProps={{ disabled }}
      error={error}
      onConfirm={onConfirm}
    />
  );
}
