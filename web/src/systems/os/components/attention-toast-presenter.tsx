import { toast } from "@compozy/ui";

import type { AttentionToastRequest } from "../lib/attention-toast-request";
import { LayoutUpgradeMark } from "./attention-bell-row";
import { AttentionToast } from "./attention-toast";
import { ToastFrame } from "./attention-toast-frame";

const ATTENTION_TOAST_DURATION_MS = 5_500;

/**
 * The one entry that turns an attention toast request into a toast. Delivery toasts stay up after a
 * jump; the layout-upgrade notice only points at the bell, so activating it dismisses it first.
 */
export function presentAttentionToast(request: AttentionToastRequest): void {
  switch (request.kind) {
    case "delivery":
      toast.custom(
        () => <AttentionToast delivery={request.delivery} onActivate={request.onActivate} />,
        { id: request.delivery.key, duration: ATTENTION_TOAST_DURATION_MS }
      );
      return;
    case "layout-upgrade":
      toast.custom(
        id => (
          <ToastFrame
            testId="os-attention-toast-layout-upgrade"
            mark={<LayoutUpgradeMark />}
            title={request.title}
            body={request.body}
            meta={request.meta}
            onActivate={() => {
              toast.dismiss(id);
              request.onActivate();
            }}
          />
        ),
        { id: request.id, duration: ATTENTION_TOAST_DURATION_MS }
      );
  }
}
