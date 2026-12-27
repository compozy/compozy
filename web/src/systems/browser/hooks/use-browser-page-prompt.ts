import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { browserApi } from "../adapters/browser-api";
import { BrowserApiError } from "../adapters/browser-http";
import type { BrowserWireInput } from "../lib/browser-wire-client";
import { browserKeys } from "../lib/query-keys";
import { answerWindowClose, recoverWindowLeave } from "./use-browser-tab-commands";
import type { BrowserScope, BrowserTab } from "../types";

export interface BrowserPagePromptOptions {
  tab: BrowserTab;
  scope: BrowserScope;
  send?: (input: BrowserWireInput) => boolean;
  onFirstPress?: () => Promise<boolean>;
  /** The page permits one exit, and the operator must repeat the action that started it. */
  onRepeatAction?: (tab: BrowserTab) => void;
  onShowPrompt?: (tabId: string) => void;
  onRefresh: () => void;
}

const failureMessages = {
  refused: m.browser_the_page_did_not_accept_the_answer_try,
  stale: m.browser_the_page_changed_refresh_to_see_its_current,
  takeover: m.browser_could_not_take_control_of_this_tab_try,
  controlChanged: m.browser_control_changed,
  uploadFailed: m.browser_the_page_did_not_accept_the_files_try,
  disconnected: m.browser_the_page_disconnected_try_again,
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

/** Names the request that a page waits for. Another request gives another key and a new prompt. */
export function browserPromptKey(tab: BrowserTab) {
  const dialog = tab.pending_dialog;
  const chooser = tab.pending_file_choosers?.[0];
  if (!dialog && !chooser) return;
  const request = dialog
    ? [
        "dialog",
        dialog.dialog_id,
        dialog.document_gen,
        dialog.type,
        dialog.message,
        dialog.default_prompt,
      ]
    : ["chooser", chooser?.chooser_id, chooser?.document_gen];
  return JSON.stringify([tab.tab_id, tab.url, ...request]);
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

/**
 * Holds the control that had the focus before the first prompt of a series. A prompt cannot find it
 * after a replacement, because the previous prompt had the focus and is gone.
 */
export function useBrowserPromptOpener(open: boolean) {
  const opener = useRef<HTMLElement>(null);
  // The dialog mounts its popup in a later commit, so the opener still has the focus here.
  useLayoutEffect(() => {
    const active = open ? document.activeElement : null;
    opener.current = active instanceof HTMLElement && active !== document.body ? active : null;
  }, [open]);
  return opener;
}

export function useBrowserPagePrompt(
  {
    scope,
    tab,
    send,
    onFirstPress,
    onRepeatAction,
    onShowPrompt,
    onRefresh,
  }: BrowserPagePromptOptions,
  opener: RefObject<HTMLElement | null>
) {
  const locale = useLocale();

  const client = useQueryClient();
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<PromptFailure>();
  const submitted = useRef(false);
  const repeats = useRef(false);
  const waitForTimeout = useDialogTimeout();
  const dialog = tab.pending_dialog;
  const identity = dialog && dialogIdentity(dialog);
  const visibleFailure = dialog && !identity ? "stale" : failure;
  const chooser = tab.pending_file_choosers?.[0];
  const auth = Boolean(dialog && ["basic", "digest", "http_auth"].includes(dialog.type));
  const sendDialog = auth ? send : undefined;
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
      const next = client.getQueryData<BrowserTab>(queryKey);
      if (dialog && sameDialog(dialog, next?.pending_dialog)) setFailure("refused");
      else if (next && repeats.current) onRepeatAction?.(next);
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
    const credentials =
      auth && form ? { username: value("username"), password: value("password") } : undefined;
    if (auth) {
      const current = client.getQueryData<BrowserTab>(queryKey);
      if (current && !sameDialog(dialog, current.pending_dialog)) return "stale";
    }
    if (sendDialog) {
      const sent = sendDialog({
        type: "dialog",
        ...fields,
        username: "",
        password: "",
        ...credentials,
      });
      return sent ? undefined : "disconnected";
    }
    // A native page has no stream, so its credentials go with the answer.
    let result;
    try {
      result = await browserApi.answerDialog(scope, tab.tab_id, { ...fields, ...credentials });
    } catch (error) {
      if (
        dialog.type === "beforeunload" &&
        fields.accept &&
        (!(error instanceof BrowserApiError) ||
          error.status >= 500 ||
          error.code === "invalid_response") &&
        (await recoverWindowLeave(scope, tab))
      ) {
        onRefresh();
        return undefined;
      }
      throw error;
    }
    if (result.ok && dialog.type === "beforeunload") {
      answerWindowClose(
        client,
        scope,
        tab,
        fields.accept && result.leave === "continued",
        onShowPrompt
      );
    }
    repeats.current = result.leave === "repeat_action";
    return result.ok ? undefined : "refused";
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

  /**
   * The next prompt opens in the same commit that removes this one, and the return of the focus
   * runs after it. The focus would then leave the form that the operator must complete.
   */
  function returnFocus(popup: HTMLElement | null) {
    const current = client.getQueryData<BrowserTab>(queryKey);
    const next = current && browserPromptKey(current);
    if (next !== undefined && next !== browserPromptKey(tab)) return false;
    const active = document.activeElement;
    if (popup && active && active !== document.body && !popup.contains(active)) return false;
    return opener.current?.isConnected ? opener.current : true;
  }

  return {
    auth,
    returnFocus,
    busy: busy || visibleFailure === "stale",
    error: visibleFailure ? failureMessages[visibleFailure]({}, { locale }) : undefined,
    answer: (form?: FormData) => void submit(() => respond(form)),
    upload: (files: File[]) => void submit(() => upload(files)),
  };
}

/** How long a page permits the exit that the operator accepted. */
const LEAVE_PERMISSION_MS = 30_000;

const visitOf = (tab: BrowserTab) => JSON.stringify([tab.tab_id, tab.navigation_id]);

/** Tells the operator to repeat an action. It ends with the navigation or with the permission. */
export function useBrowserLeaveNotice(tab: BrowserTab) {
  const locale = useLocale();

  const [permission, setPermission] = useState<{ visit: string }>();
  useEffect(() => {
    if (!permission) return;
    const timer = window.setTimeout(() => setPermission(undefined), LEAVE_PERMISSION_MS);
    return () => window.clearTimeout(timer);
  }, [permission]);
  return {
    onRepeatAction: (current: BrowserTab) => setPermission({ visit: visitOf(current) }),
    notice:
      permission?.visit === visitOf(tab)
        ? {
            text: m.browser_you_can_leave_now_repeat_your_last_action({}, { locale }),
            dismiss: () => setPermission(undefined),
          }
        : undefined,
  };
}
