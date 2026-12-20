import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useEffect, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { browserApi } from "../adapters/browser-api";
import { BrowserApiError } from "../adapters/browser-http";
import { browserLocation } from "../lib/browser-address";
import type { BrowserWireInput } from "../lib/browser-wire-client";
import { browserKeys } from "../lib/query-keys";
import type { BrowserScope, BrowserTab } from "../types";
import { useBrowserTabs } from "./use-browser-tabs";

export interface BrowserPagePromptOptions {
  tab: BrowserTab;
  scope: BrowserScope;
  send?: (input: BrowserWireInput) => boolean;
  onFirstPress?: () => Promise<boolean>;
  onOpenTab?: (tabId: string) => void;
  onRefresh: () => void;
}

const failureMessages = {
  refused: m.browser_the_page_did_not_accept_the_answer_try,
  stale: m.browser_the_page_changed_refresh_to_see_its_current,
  takeover: m.browser_could_not_take_control_of_this_tab_try,
  controlChanged: m.browser_control_changed,
  uploadFailed: m.browser_the_page_did_not_accept_the_files_try,
  disconnected: m.browser_the_page_disconnected_try_again,
  openFailed: m.browser_could_not_open_a_streamed_tab_try_again,
  installing: m.browser_the_streamed_browser_is_installing_try_again_when,
  multipleFiles: m.browser_choose_one_file,
  filesRefused: m.browser_the_page_did_not_accept_the_files,
};
type PromptFailure = keyof typeof failureMessages;
const staleCodes = new Set([
  "browser_stale_prompt",
  "browser_stale_ref",
  "browser_no_file_chooser",
]);

type PageDialog = NonNullable<BrowserTab["pending_dialog"]>;

function dialogIdentity({ dialog_id, document_gen }: PageDialog) {
  if (
    !dialog_id?.trim() ||
    document_gen === undefined ||
    !Number.isSafeInteger(document_gen) ||
    document_gen < 1
  )
    return;
  return { dialog_id, document_gen };
}

function sameDialog(dialog: PageDialog, next: PageDialog | null | undefined) {
  return Boolean(
    next &&
    next.dialog_id === dialog.dialog_id &&
    next.document_gen === dialog.document_gen &&
    next.type === dialog.type &&
    next.message === dialog.message &&
    next.default_prompt === dialog.default_prompt
  );
}

function useDialogTimeout() {
  const cancel = useRef<() => void>(undefined);
  // A dialog event refreshes the tab and unmounts the keyed prompt when it changes.
  useEffect(() => () => cancel.current?.(), []);
  return () =>
    new Promise<boolean>(resolve => {
      const timer = window.setTimeout(() => {
        cancel.current = undefined;
        resolve(true);
      }, 500);
      cancel.current = () => {
        window.clearTimeout(timer);
        resolve(false);
      };
    });
}

export function useBrowserPagePrompt({
  scope,
  tab,
  send,
  onFirstPress,
  onOpenTab,
  onRefresh,
}: BrowserPagePromptOptions) {
  const locale = useLocale();

  const client = useQueryClient();
  const { open } = useBrowserTabs(scope, false);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<PromptFailure>();
  const submitted = useRef(false);
  const waitForTimeout = useDialogTimeout();
  const dialog = tab.pending_dialog;
  const identity = dialog && dialogIdentity(dialog);
  const visibleFailure = dialog && !identity ? "stale" : failure;
  const chooser = tab.pending_file_choosers?.[0];
  const auth = Boolean(dialog && ["basic", "digest", "http_auth"].includes(dialog.type));
  const sendDialog = auth ? send : undefined;
  const challenge = auth && dialog ? browserLocation(dialog.message).href : "";
  const queryKey = browserKeys.tab(scope, tab.tab_id);

  async function submit(work: () => Promise<PromptFailure | undefined>) {
    if (submitted.current) return;
    submitted.current = true;
    setBusy(true);
    setFailure(undefined);
    try {
      if (!tab.control.owner.startsWith("human:") && !(await onFirstPress?.())) {
        setFailure("takeover");
        onRefresh();
        return;
      }
      const problem = await work();
      if (problem) {
        setFailure(problem);
        return;
      }
      // A socket write only queues an answer. Give the dialog event priority over a fallback GET.
      if (sendDialog && !(await waitForTimeout())) return;
      await client.invalidateQueries(
        { queryKey, exact: true },
        { throwOnError: true, cancelRefetch: !sendDialog }
      );
      const next = client.getQueryData<BrowserTab>(queryKey)?.pending_dialog;
      if (dialog && sameDialog(dialog, next)) setFailure("refused");
    } catch (cause) {
      if (cause instanceof BrowserApiError && cause.status === 409) {
        onRefresh();
        setFailure(staleCodes.has(cause.code) ? "stale" : "controlChanged");
      } else {
        setFailure(dialog ? "refused" : "uploadFailed");
      }
    } finally {
      submitted.current = false;
      setBusy(false);
    }
  }

  async function respond(form?: FormData): Promise<PromptFailure | undefined> {
    if (!dialog || !identity) return "stale";
    const value = (name: string) => String(form?.get(name) ?? "");
    const fields = { ...identity, accept: Boolean(form), prompt_text: value("prompt") };
    if (sendDialog) {
      const current = client.getQueryData<BrowserTab>(queryKey);
      if (current && !sameDialog(dialog, current.pending_dialog)) return "stale";
      const sent = sendDialog({
        type: "dialog",
        ...fields,
        username: value("username"),
        password: value("password"),
      });
      return sent ? undefined : "disconnected";
    }
    const result = await browserApi.answerDialog(scope, tab.tab_id, fields);
    return result.ok ? undefined : "refused";
  }

  async function openStreamed(): Promise<PromptFailure | undefined> {
    if (!onOpenTab || !challenge) return "stale";
    // The current profile holds a desktop lease. Leave its tabs and storage in place.
    const result = await open
      .mutateAsync({
        url: challenge,
        browser_profile: "incognito",
        ephemeral: true,
        reuse_existing: false,
        reveal: true,
        runtime: "headless",
        viewport: tab.viewport,
      })
      .catch(() => undefined);
    if (!result) return "openFailed";
    if (!("tab_id" in result)) return "installing";
    onOpenTab(result.tab_id);
    return respond();
  }

  async function upload(files: File[]): Promise<PromptFailure | undefined> {
    if (!chooser) return "stale";
    if (files.length > 1 && !chooser.multiple) return "multipleFiles";
    const result = await browserApi.uploads(
      scope,
      tab.tab_id,
      chooser.chooser_id,
      files,
      undefined,
      chooser.document_gen
    );
    return result.ok ? undefined : "filesRefused";
  }

  return {
    auth,
    busy: busy || visibleFailure === "stale",
    error: visibleFailure ? failureMessages[visibleFailure]({}, { locale }) : undefined,
    answer: (form?: FormData) => void submit(() => respond(form)),
    onOpenStreamed: onOpenTab && challenge && !send ? () => void submit(openStreamed) : undefined,
    upload: (files: File[]) => void submit(() => upload(files)),
  };
}
