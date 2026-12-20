import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "@compozy/ui";
import { browserApi } from "../adapters/browser-api";
import type { BrowserDesktopBridge } from "../lib/browser-desktop";
import { browserKeys } from "../lib/query-keys";
import type {
  BrowserAnnotationSession,
  BrowserWindowAppProps,
  BrowserTab,
  PendingBrowserAnnotation,
} from "../types";
import type { BrowserPoint } from "../lib/browser-wire-client";
import {
  browserMarks,
  mergeBrowserTargets,
  type BrowserMark,
  type BrowserTarget,
  type BrowserAnnotationTool,
  type browserRegion,
} from "../lib/browser-annotations";
import { pendingBrowserAnnotationsStore } from "../stores/pending-browser-annotations-store";
import { useDesktopPickCancellation } from "./use-desktop-page";

const onError = (error: Error) => toast.error(error.message);
export type BrowserAnnotationEditor = ReturnType<typeof useBrowserAnnotations>;
export function useBrowserAnnotations(
  props: BrowserWindowAppProps,
  tab: BrowserTab,
  viewportScope: { id: string },
  desktopBridge?: BrowserDesktopBridge
) {
  const locale = useLocale();

  const {
    workspaceId,
    computerId,
    profile,
    readOnly,
    onSendAnnotation,
    onStartSession,
    onOpenSession,
  } = props;
  const scope = { workspaceId, computerId, profile };
  const tabId = tab.tab_id;
  const client = useQueryClient();
  const live = useRef<BrowserAnnotationSession | null>(null);
  const mounted = useRef(true);
  const [session, setSession] = useState<BrowserAnnotationSession>();
  const [targets, setTargets] = useState<BrowserTarget[]>([]);
  const [marks, setMarks] = useState<BrowserMark[]>([]);
  const [tool, setTool] = useState<BrowserAnnotationTool>("select");
  const [comment, setComment] = useState("");
  const { target, setTarget, sessions } = useAnnotationDestination(props);
  const [confirmed, setConfirmed] = useState(false);
  const [styles, setStyles] = useState<Record<string, string>>({});
  const incognito = tab.browser_profile === "incognito";
  const refresh = () => void client.invalidateQueries({ queryKey: browserKeys.tab(scope, tabId) });
  const reset = () => {
    live.current = null;
    setSession(undefined);
    setComment("");
    setMarks([]);
    setTargets([]);
    setStyles({});
    setTool("select");
    setConfirmed(false);
    refresh();
  };
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      const current = live.current;
      live.current = null;
      if (current)
        void browserApi
          .cancelAnnotation(
            { workspaceId, computerId, profile },
            tabId,
            current.annotation_session_id
          )
          .catch(() =>
            toast.error(m.browser_could_not_restore_the_page_styles({}, { locale: getLocale() }))
          );
    };
  }, [workspaceId, computerId, profile, tabId]);

  const start = useMutation({
    scope: viewportScope,
    mutationFn: () => browserApi.startAnnotation(scope, tabId),
    onSuccess: next => {
      if (!mounted.current) {
        void browserApi.cancelAnnotation(scope, tabId, next.annotation_session_id).catch(onError);
        return;
      }
      live.current = next;
      setSession(next);
      refresh();
    },
    onError,
  });
  function current() {
    if (!live.current || readOnly)
      throw new Error(m.browser_start_a_new_annotation({}, { locale }));
    return live.current;
  }
  const cancel = useMutation({
    mutationFn: () => browserApi.cancelAnnotation(scope, tabId, current().annotation_session_id),
    onSuccess: reset,
    onError,
  });
  // react-doctor-disable-next-line react-doctor/query-mutation-missing-invalidation -- A pick belongs to the active annotation session. No query caches its targets.
  const select = useMutation({
    mutationFn: async ({
      point,
      region,
      append,
    }: {
      point?: BrowserPoint;
      region?: ReturnType<typeof browserRegion>;
      append?: boolean;
    }) => {
      const { annotation_session_id, document_seq } = current();
      const response = await browserApi.pick(scope, tabId, {
        annotation_session_id,
        document_seq,
        ...point,
        region,
      });
      const elements = response.element ? [response.element] : (response.elements ?? []);
      const next = elements.map((element, i) => ({ element, quad: response.quads?.[i] ?? [] }));
      if (live.current?.annotation_session_id === annotation_session_id)
        setTargets(prev => mergeBrowserTargets(prev, next, Boolean(append)));
    },
    onError,
  });
  const preview = useMutation({
    mutationFn: async ({
      targetId,
      property,
      value,
    }: {
      targetId: string;
      property: string;
      value: string;
    }) => {
      const { annotation_session_id, document_seq } = current();
      await browserApi.previewStyle(scope, tabId, annotation_session_id, {
        document_seq,
        target_id: targetId,
        property,
        value,
      });
      if (live.current?.annotation_session_id === annotation_session_id)
        setStyles(prev => ({ ...prev, [targetId + "-" + property]: value }));
    },
    onError,
  });
  const submit = useMutation({
    mutationFn: async (send: boolean) => {
      if (!target || (incognito && !confirmed) || (send && !onSendAnnotation))
        throw new Error(m.browser_select_a_session_and_confirm_the_attachment({}, { locale }));
      const targetSessionId = target === "__new__" ? await onStartSession?.() : target;
      if (!targetSessionId) throw new Error(m.browser_select_a_session({}, { locale }));
      const { annotation_session_id, document_seq } = current();
      const annotation = await browserApi.commitAnnotation(scope, tabId, annotation_session_id, {
        document_seq,
        session_id: targetSessionId,
        target_ids: targets.map(t => t.element.target_id),
        marks: browserMarks(marks),
        comment: comment.trim(),
        confirm_incognito: incognito && confirmed,
      });
      const item: PendingBrowserAnnotation = { ...scope, targetSessionId, annotation };
      reset();
      pendingBrowserAnnotationsStore.add(item);
      if (annotation.screenshot_failed)
        toast.info(m.browser_annotation_attached_without_an_image({}, { locale }));
      if (send && onSendAnnotation) {
        try {
          // The session removes the chip when its prompt or steer request is accepted.
          await onSendAnnotation(item);
          return;
        } catch {
          toast.error(m.browser_send_failed_the_annotation_remains_in_the_composer({}, { locale }));
        }
      }
      onOpenSession(targetSessionId);
    },
    onError,
  });
  useDesktopPickCancellation(
    desktopBridge,
    tabId,
    tool === "select" ? session?.annotation_session_id : undefined,
    () => {
      if (session === live.current && !cancel.isPending && !submit.isPending) cancel.mutate();
    }
  );
  const busy =
    start.isPending ||
    cancel.isPending ||
    submit.isPending ||
    select.isPending ||
    preview.isPending;
  return {
    scope,
    session,
    marks,
    setMarks,
    targets,
    setTargets,
    styles,
    comment,
    setComment,
    tool,
    setTool,
    target,
    setTarget,
    sessions,
    incognito,
    confirmed,
    setConfirmed,
    canSend: Boolean(onSendAnnotation),
    busy,
    canCommit:
      !readOnly &&
      !busy &&
      (!incognito || confirmed) &&
      sessions.some(s => s.id === target) &&
      Boolean(targets.length || marks.length),
    start: () => {
      if (!busy && !session && !readOnly) start.mutate();
    },
    cancel: () => {
      if (session && !busy) cancel.mutate();
    },
    select: select.mutate,
    preview: preview.mutate,
    submit: submit.mutate,
  };
}

function useAnnotationDestination(props: BrowserWindowAppProps) {
  const locale = useLocale();

  const { targetSessionId, onStartSession } = props;
  const [selectedSession, setTarget] = useState<string>();
  const target =
    selectedSession ??
    (targetSessionId || props.sessions?.[0]?.id || (onStartSession ? "__new__" : ""));
  const sessions = [...(props.sessions ?? [])];
  if (targetSessionId && !sessions.some(s => s.id === targetSessionId))
    sessions.unshift({ id: targetSessionId, title: m.browser_current_session({}, { locale }) });
  if (onStartSession)
    sessions.push({ id: "__new__", title: m.browser_new_session({}, { locale }) });
  return { target, setTarget, sessions };
}
