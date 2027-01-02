import { useEffect, useEffectEvent, useRef } from "react";

import { useCurrentWindowLiveDataEnabled } from "@/hooks/use-window-live-data";

import {
  awaitsReceipt,
  sendNoticeReceipt,
  sessionNoticeKey,
  type SessionNotice,
} from "../lib/session-notice";
import { watchNoticeSeen } from "../lib/watch-notice-seen";

/** Tells the computer when the person saw this notice. Attach the ref to what shows the notice. */
export function useNoticeSeen(notice: SessionNotice | undefined) {
  const ref = useRef<HTMLDivElement>(null);
  const live = useCurrentWindowLiveDataEnabled();
  const key = notice ? sessionNoticeKey(notice) : "";
  const awaits = useEffectEvent(() => Boolean(notice && awaitsReceipt(notice, Date.now())));
  const send = useEffectEvent(() => {
    if (notice) void sendNoticeReceipt(notice, Date.now());
  });
  useEffect(() => {
    const node = ref.current;
    if (!live || !key || !node || !awaits()) return;
    return watchNoticeSeen(node, () => send());
  }, [live, key]);
  return ref;
}
