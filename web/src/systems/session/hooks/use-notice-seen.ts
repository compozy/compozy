import { useEffect, useEffectEvent, useState } from "react";

import { useCurrentWindowLiveDataEnabled } from "@/hooks/use-window-live-data";

import {
  awaitsReceipt,
  sendNoticeReceipt,
  sessionNoticeKey,
  type SessionNotice,
} from "../lib/session-notice";
import { watchNoticeSeen } from "../lib/watch-notice-seen";

/** Tells the computer when the person saw this notice. The result is the ref of what shows it. */
export function useNoticeSeen(notice: SessionNotice | undefined) {
  // State, because what shows the notice can mount after the component that watches it.
  const [node, setNode] = useState<HTMLDivElement | null>(null);
  const live = useCurrentWindowLiveDataEnabled();
  const key = notice ? sessionNoticeKey(notice) : "";
  const awaits = useEffectEvent(() => Boolean(notice && awaitsReceipt(notice, Date.now())));
  const send = useEffectEvent(() => {
    if (notice) void sendNoticeReceipt(notice, Date.now());
  });
  useEffect(() => {
    if (!live || !key || !node || !awaits()) return;
    return watchNoticeSeen(node, () => send());
  }, [live, key, node]);
  return setNode;
}
