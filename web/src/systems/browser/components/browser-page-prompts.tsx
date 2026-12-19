import { useBrowserTabs } from "../hooks/use-browser-tabs";
import type { BrowserWindowOptions, BrowserWindowState } from "../hooks/use-browser-window";
import { useRef, useState } from "react";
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
  useMeasure,
} from "@compozy/ui";
import type { BrowserTab, BrowserScope } from "../types";
import { browserFrameRect } from "../lib/browser-input";
import type { BrowserWireEvent, BrowserWireInput } from "../lib/browser-wire-client";
import { browserApi } from "../adapters/browser-api";
import { BrowserApiError } from "../adapters/browser-http";

type SelectMenu = Extract<BrowserWireEvent, { type: "select_menu" }>;
type Send = (input: BrowserWireInput) => boolean;
interface PagePromptsProps {
  tab: BrowserTab;
  scope: BrowserScope;
  menu?: SelectMenu;
  send?: Send;
  onRefresh: () => void;
  onDismissMenu?: () => void;
}
export function BrowserPagePrompts(props: PagePromptsProps) {
  const { tab, menu, send, onDismissMenu } = props;
  const dialog = tab.pending_dialog;
  const chooser = tab.pending_file_choosers?.[0];
  if (dialog || chooser) {
    const key = dialog
      ? ["dialog", dialog.dialog_id, dialog.document_gen, dialog.message]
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
        if (entry && !entry.disabled)
          send({ type: "select_menu", index, value: entry.value, selector: menu.selector });
      }}
    />
  );
}

function PendingPrompt({ scope, tab, onRefresh, send }: PagePromptsProps) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const submitted = useRef(false);
  const dialog = tab.pending_dialog;
  const chooser = tab.pending_file_choosers?.[0];
  const host = URL.canParse(tab.url) ? new URL(tab.url).host : "";
  async function submit(work: () => Promise<void>) {
    if (submitted.current) return;
    submitted.current = true;
    setBusy(true);
    setError(undefined);
    try {
      await work();
      // Keep this prompt locked until its ID leaves the refreshed snapshot.
      onRefresh();
    } catch (cause) {
      if (cause instanceof BrowserApiError && cause.status === 409) {
        onRefresh();
        if (
          ["browser_stale_prompt", "browser_stale_ref", "browser_no_file_chooser"].includes(
            cause.code
          )
        ) {
          setError("The page changed. Refresh to see its current request.");
          return;
        }
      }
      submitted.current = false;
      setBusy(false);
      setError(cause instanceof Error ? cause.message : "The page did not accept the answer.");
    }
  }
  if (dialog) {
    const auth = ["basic", "digest", "http_auth"].includes(dialog.type);
    function answer(form?: FormData) {
      if (!dialog) return;
      void submit(async () => {
        const value = (name: string) => String(form?.get(name) ?? "");
        const fields = { accept: Boolean(form), prompt_text: value("prompt") };
        if (send && (auth || !dialog.dialog_id)) {
          if (
            !send({
              type: "dialog",
              ...fields,
              username: value("username"),
              password: value("password"),
            })
          )
            throw new Error("The page disconnected. Try again.");
          return;
        }
        if (!dialog.dialog_id) throw new Error("Reload this page to answer the request.");
        const result = await browserApi.answerDialog(scope, tab.tab_id, {
          ...fields,
          dialog_id: dialog.dialog_id,
          document_gen: dialog.document_gen,
        });
        if (!result.ok) throw new Error("The page did not accept the answer.");
      });
    }
    return (
      <BrowserPageDialog
        host={host}
        dialog={dialog}
        auth={auth}
        credentialsAvailable={Boolean(send)}
        busy={busy}
        error={error}
        onRefresh={onRefresh}
        answer={answer}
      />
    );
  }
  if (!chooser) return null;
  return (
    <BrowserFileChooser
      host={host}
      chooser={chooser}
      busy={busy}
      error={error}
      onRefresh={onRefresh}
      upload={files =>
        void submit(async () => {
          if (files.length > 1 && !chooser.multiple) throw new Error("Choose one file.");
          const result = await browserApi.uploads(
            scope,
            tab.tab_id,
            chooser.chooser_id,
            files,
            undefined,
            chooser.document_gen
          );
          if (!result.ok) throw new Error("The page did not accept the files.");
        })
      }
    />
  );
}

interface PromptView {
  host: string;
  busy: boolean;
  error?: string;
  onRefresh: () => void;
}

function PromptError({ error, busy, onRefresh }: Omit<PromptView, "host">) {
  if (!error) return null;
  return (
    <div role="alert" className="flex items-center gap-2 text-small-body text-destructive">
      <span className="flex-1">{error}</span>
      {busy && (
        <Button type="button" variant="secondary" size="sm" onClick={onRefresh}>
          Refresh
        </Button>
      )}
    </div>
  );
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
}: PromptView & {
  dialog: NonNullable<BrowserTab["pending_dialog"]>;
  auth: boolean;
  credentialsAvailable: boolean;
  answer: (form?: FormData) => void;
}) {
  const unavailable = auth && !credentialsAvailable;
  return (
    <Dialog
      open
      onOpenChange={open => {
        if (!open && !busy) answer();
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="wrap-anywhere">
            {host ? host + " says" : "Page message"}
          </DialogTitle>
          <DialogDescription className="max-h-48 overflow-auto wrap-anywhere whitespace-pre-wrap">
            {dialog.message || (auth ? "Sign in to continue." : "This page needs your response.")}
          </DialogDescription>
        </DialogHeader>
        <form
          className="flex flex-col gap-3"
          onSubmit={event => {
            event.preventDefault();
            if (!busy && !unavailable) answer(new FormData(event.currentTarget));
          }}
        >
          {unavailable ? (
            <p role="alert">This browser cannot send credentials to this site.</p>
          ) : (
            auth && (
              <>
                <Input
                  disabled={busy}
                  autoComplete="off"
                  name="username"
                  aria-label="Username"
                  placeholder="Username"
                />
                <Input
                  disabled={busy}
                  type="password"
                  autoComplete="off"
                  name="password"
                  aria-label="Password"
                  placeholder="Password"
                />
              </>
            )
          )}
          {dialog.type === "prompt" && (
            <Input
              disabled={busy}
              name="prompt"
              aria-label="Response"
              defaultValue={dialog.default_prompt}
            />
          )}
          <PromptError {...{ busy, error, onRefresh }} />
          <DialogFooter>
            <Button type="button" variant="ghost" disabled={busy} onClick={() => answer()}>
              Cancel
            </Button>
            {!unavailable && (
              <Button type="submit" disabled={busy}>
                {auth ? "Sign in" : "OK"}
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
  const label = chooser.multiple ? "Choose files" : "Choose a file";
  return (
    <Dialog
      open
      onOpenChange={open => {
        if (!open && !busy) upload([]);
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{label}</DialogTitle>
          <DialogDescription className="wrap-anywhere">
            Only select files you want to share with {host || "this page"}.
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
          {chooser.multiple ? "Drop files here" : "Drop a file here"}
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
        <PromptError {...{ busy, error, onRefresh }} />
        <DialogFooter>
          <Button variant="ghost" disabled={busy} onClick={() => upload([])}>
            Cancel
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
  const [measure, box] = useMeasure<HTMLDivElement>();
  const frame = browserFrameRect(box, viewport);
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
          aria-label="Page options"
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
  const pages = useBrowserTabs(app);
  const profile = tab.browser_profile === "default" ? "Default" : view.chrome.profile;
  const count = pages.tabs.filter(page => page.browser_profile === tab.browser_profile).length;
  const unavailable = pages.isPending || pages.isError || pages.hasNextPage || !count || !profile;
  const action = view.profileAction;
  const disabled = unavailable || pages.isFetching || view.locked || action.isPending;
  const error = action.error
    ? action.error.message + " Some tabs may have changed. Check Browser before you retry."
    : unavailable && !pages.isPending
      ? "Could not verify the profile and its tabs. Close this dialog and try again."
      : undefined;
  return (
    <BrowserProfileConfirm
      profile={profile}
      count={count}
      clear={view.confirm === "clear"}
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
  disabled,
  pending,
  error,
  onClose,
  onConfirm,
}: {
  profile?: string;
  count: number;
  clear: boolean;
  disabled: boolean;
  pending: boolean;
  error?: string;
  onClose: () => void;
  onConfirm: () => void;
}) {
  const affected = count + " " + (count === 1 ? "tab" : "tabs");
  const description = clear
    ? "This closes " +
      affected +
      " in " +
      profile +
      " and removes cookies, site storage and cache. You will need to sign in again."
    : "This reloads " +
      affected +
      " in " +
      profile +
      ". Cookies move with the profile. Local storage and IndexedDB remain separate.";
  return (
    <ConfirmDialog
      open
      onOpenChange={open => {
        if (!open && !pending) onClose();
      }}
      title={clear ? "Clear browser data?" : "Switch all tabs in this browser profile?"}
      description={count && profile ? description : "Checking which tabs use this profile…"}
      note="Save changes on each page before you continue."
      noteTone="warning"
      tone={clear ? "destructive" : "warning"}
      cancelLabel="Cancel"
      confirmLabel={clear ? "Clear data" : "Switch browser"}
      isPending={pending}
      confirmButtonProps={{ disabled }}
      error={error}
      onConfirm={onConfirm}
    />
  );
}
