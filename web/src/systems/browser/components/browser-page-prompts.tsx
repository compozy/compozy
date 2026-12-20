import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import {
  Button,
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  Input,
  NativeSelect,
  Popover,
  PopoverTrigger,
  PopoverContent,
  toast,
} from "@compozy/ui";
import type { BrowserTab, BrowserScope } from "../types";
import type { BrowserWireEvent, BrowserWireInput } from "../lib/browser-wire-client";
import { browserApi } from "../adapters/browser-api";

type SelectMenu = Extract<BrowserWireEvent, { type: "select_menu" }>;
type Send = (input: BrowserWireInput) => boolean;
interface PagePromptsProps {
  tab: BrowserTab;
  scope: BrowserScope;
  menu?: SelectMenu;
  send: Send;
  onRefresh: () => void;
  onDismissMenu: () => void;
}
export function BrowserPagePrompts({
  tab,
  scope,
  menu,
  onDismissMenu,
  onRefresh,
  send,
}: PagePromptsProps) {
  const locale = useLocale();

  const dialog = tab.pending_dialog;
  const chooser = tab.pending_file_choosers?.[0];
  const [busy, setBusy] = useState(false);
  if (dialog) {
    const auth = ["basic", "digest", "http_auth"].includes(dialog.type);
    const answer = (form?: FormData) => {
      const value = (key: string) => String(form?.get(key) ?? "");
      if (
        send({
          type: "dialog",
          accept: Boolean(form),
          prompt_text: value("prompt"),
          username: value("username"),
          password: value("password"),
        })
      )
        onRefresh();
    };
    return (
      <Dialog
        open
        onOpenChange={open => {
          if (!open) answer();
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>
              {auth
                ? m.browser_sign_in_to_the_site({}, { locale })
                : m.browser_page_message({}, { locale })}
            </DialogTitle>
          </DialogHeader>
          <form
            className="flex flex-col gap-3"
            onSubmit={event => {
              event.preventDefault();
              answer(new FormData(event.currentTarget));
            }}
          >
            <span className="truncate text-meta text-muted-foreground">{tab.url}</span>
            <p className="max-h-48 overflow-auto break-words">{dialog.message}</p>
            {auth && (
              <>
                <Input
                  autoComplete="off"
                  name="username"
                  aria-label={m.browser_username({}, { locale })}
                  placeholder={m.browser_username({}, { locale })}
                />
                <Input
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
                name="prompt"
                aria-label={m.browser_response({}, { locale })}
                defaultValue={dialog.default_prompt}
              />
            )}
            <div className="flex justify-end gap-2">
              <Button type="button" variant="ghost" onClick={() => answer()}>
                {m.browser_cancel({}, { locale })}
              </Button>
              <Button type="submit">{auth ? m.browser_sign_in({}, { locale }) : "OK"}</Button>
            </div>
          </form>
        </DialogContent>
      </Dialog>
    );
  }
  if (chooser) {
    const upload = async (files: File[]) => {
      setBusy(true);
      try {
        await browserApi.uploads(scope, tab.tab_id, chooser.chooser_id, files);
        onRefresh();
      } catch (error) {
        toast.error(
          error instanceof Error ? error.message : m.browser_upload_failed({}, { locale })
        );
      } finally {
        setBusy(false);
      }
    };
    return (
      <Dialog
        open
        onOpenChange={open => {
          if (!open && !busy) void upload([]);
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{m.browser_choose_files_for_this_page({}, { locale })}</DialogTitle>
          </DialogHeader>
          <span className="truncate text-meta">{tab.url}</span>
          <Input
            disabled={busy}
            aria-label={m.browser_choose_files({}, { locale })}
            type="file"
            multiple={chooser.multiple}
            accept={chooser.accept?.join(",")}
            onChange={e => {
              if (e.target.files?.length) void upload(Array.from(e.target.files));
            }}
          />
          <Button disabled={busy} variant="ghost" onClick={() => void upload([])}>
            {m.browser_cancel({}, { locale })}
          </Button>
        </DialogContent>
      </Dialog>
    );
  }
  if (!menu?.options?.length) return null;
  return (
    <Popover
      open
      onOpenChange={open => {
        if (!open) onDismissMenu();
      }}
    >
      <PopoverTrigger
        render={
          <Button
            className="absolute"
            size="sm"
            variant="secondary"
            style={{
              left: (100 * (menu.x ?? 0)) / Math.max(tab.viewport.width, 1) + "%",
              top: (100 * (menu.y ?? 0)) / Math.max(tab.viewport.height, 1) + "%",
            }}
          />
        }
      >
        {m.browser_page_options({}, { locale })}
      </PopoverTrigger>
      <PopoverContent>
        <form
          className="flex flex-wrap items-center gap-2"
          onSubmit={event => {
            event.preventDefault();
            const choice = new FormData(event.currentTarget).get("selection");
            if (typeof choice !== "string") return;
            const index = Number(choice);
            const option = menu.options[index];
            if (!option || option.disabled) return;
            if (send({ type: "select_menu", index, value: option.value, selector: menu.selector }))
              onDismissMenu();
          }}
        >
          <NativeSelect
            name="selection"
            aria-label={m.browser_page_options({}, { locale })}
            defaultValue={String(
              Math.max(
                0,
                menu.options.findIndex(entry => entry.selected)
              )
            )}
          >
            {menu.options.map((entry, i) => (
              <option key={i + "-" + entry.label} value={i} disabled={entry.disabled}>
                {entry.label}
              </option>
            ))}
          </NativeSelect>
          <Button size="sm" variant="ghost" type="button" onClick={onDismissMenu}>
            {m.browser_cancel({}, { locale })}
          </Button>
          <Button size="sm" type="submit">
            {m.browser_select({}, { locale })}
          </Button>
        </form>
      </PopoverContent>
    </Popover>
  );
}
