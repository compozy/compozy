import { toast } from "@compozy/ui";

export type UserFeedbackTone = "error" | "info" | "success" | "warning";

export interface UserFeedbackAction {
  label: string;
  onClick: () => void;
}

export interface UserFeedback {
  message: string;
  tone: UserFeedbackTone;
  /**
   * One recovery the operator can take from the toast itself. Offer it only
   * where re-running is genuinely safe — a button that repeats a non-idempotent
   * operation is worse than no button at all.
   */
  action?: UserFeedbackAction;
  /** How long the toast stays, for a recovery that expires (Undo); the toaster default otherwise. */
  durationMs?: number;
}

/** Delivers operation feedback independently of the component that started it; returns its id. */
export function notifyUser({ message, tone, action, durationMs }: UserFeedback): string | number {
  // A toast without a recovery is called exactly as it always was — handing
  // sonner an explicit `undefined` would be a second, noisier way to say the
  // same thing.
  if (action === undefined && durationMs === undefined) {
    return toast[tone](message);
  }
  return toast[tone](message, {
    ...(action === undefined ? {} : { action }),
    ...(durationMs === undefined ? {} : { duration: durationMs }),
  });
}

/** Removes a notice whose action no longer does anything, such as an expired Undo. */
export function dismissNotice(id: string | number): void {
  toast.dismiss(id);
}
