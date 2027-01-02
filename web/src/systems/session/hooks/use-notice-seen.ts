import { useEffect, useEffectEvent, useState } from "react";

import { useCurrentWindowLiveDataEnabled } from "@/hooks/use-window-live-data";

import {
  awaitsReceipt,
  sendNoticeReceipt,
  sessionNoticeKey,
  type SessionNotice,
} from "../lib/session-notice";
import { watchNoticeSeen } from "../lib/watch-notice-seen";

/** The pause after a failed receipt. Each turn of the wheel is an input, and must not send one. */
const RETRY_PAUSE_MS = 10_000;

/** Tells the computer when the person saw this notice. The result is the ref of what shows it. */
export function useNoticeSeen(
  notice: SessionNotice | undefined,
  onSent?: (notice: SessionNotice) => void
) {
  // State, because what shows the notice can mount after the component that watches it.
  const [node, setNode] = useState<HTMLDivElement | null>(null);
  const live = useCurrentWindowLiveDataEnabled();
  const key = notice ? sessionNoticeKey(notice) : "";
  const fresh = Boolean(notice?.newItemsOf);
  const awaits = useEffectEvent(() => Boolean(notice && awaitsReceipt(notice, Date.now())));
  const send = useEffectEvent(async (): Promise<boolean> => {
    if (!notice) return false;
    const result = await sendNoticeReceipt(notice, Date.now());
    if (result === "sent") onSent?.(notice);
    return result === "failed" && Boolean(notice.newItemsOf);
  });
  useEffect(() => {
    if (!live || !key || !node || !awaits()) return;
    let pause: ReturnType<typeof setTimeout> | undefined;
    let stop: () => void;
    let left = false;
    const watch = () => {
      stop = watchNoticeSeen(node, () => {
        void send().then(again => {
          if (again && !left) pause = setTimeout(watch, RETRY_PAUSE_MS);
        });
      });
    };
    watch();
    return () => {
      left = true;
      clearTimeout(pause);
      stop();
    };
  }, [live, key, fresh, node]);
  return setNode;
}
