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
            <DialogTitle>{auth ? "Sign in to the site" : "Page message"}</DialogTitle>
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
                  aria-label="Username"
                  placeholder="Username"
                />
                <Input
                  type="password"
                  autoComplete="off"
                  name="password"
                  aria-label="Password"
                  placeholder="Password"
                />
              </>
            )}
            {dialog.type === "prompt" && (
              <Input name="prompt" aria-label="Response" defaultValue={dialog.default_prompt} />
            )}
            <div className="flex justify-end gap-2">
              <Button type="button" variant="ghost" onClick={() => answer()}>
                Cancel
              </Button>
              <Button type="submit">{auth ? "Sign in" : "OK"}</Button>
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
        toast.error(error instanceof Error ? error.message : "Upload failed.");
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
            <DialogTitle>Choose files for this page</DialogTitle>
          </DialogHeader>
          <span className="truncate text-meta">{tab.url}</span>
          <Input
            disabled={busy}
            aria-label="Choose files"
            type="file"
            multiple={chooser.multiple}
            accept={chooser.accept?.join(",")}
            onChange={e => {
              if (e.target.files?.length) void upload(Array.from(e.target.files));
            }}
          />
          <Button disabled={busy} variant="ghost" onClick={() => void upload([])}>
            Cancel
          </Button>
        </DialogContent>
      </Dialog>
    );
  }
  if (!menu?.options?.length) return null;
  const choose = (indices?: number[]) => {
    if (send({ type: "select_menu", indices: indices ?? [], cancel: !indices })) onDismissMenu();
  };
  return (
    <Popover
      open
      onOpenChange={open => {
        if (!open) choose();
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
        Page options
      </PopoverTrigger>
      <PopoverContent>
        <form
          className="flex flex-wrap items-center gap-2"
          onSubmit={event => {
            event.preventDefault();
            choose(new FormData(event.currentTarget).getAll("selection").map(Number));
          }}
        >
          <NativeSelect
            name="selection"
            aria-label="Page options"
            multiple={menu.multiple}
            defaultValue={
              menu.multiple
                ? menu.options.flatMap((entry, i) => (entry.selected ? [String(i)] : []))
                : String(
                    Math.max(
                      0,
                      menu.options.findIndex(entry => entry.selected)
                    )
                  )
            }
          >
            {menu.options.map((entry, i) => (
              <option key={i + "-" + entry.label} value={i} disabled={entry.disabled}>
                {entry.label}
              </option>
            ))}
          </NativeSelect>
          <Button size="sm" variant="ghost" type="button" onClick={() => choose()}>
            Cancel
          </Button>
          <Button size="sm" type="submit">
            Select
          </Button>
        </form>
      </PopoverContent>
    </Popover>
  );
}
