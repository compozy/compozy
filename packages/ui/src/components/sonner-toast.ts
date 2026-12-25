import type { ReactElement, ReactNode } from "react";
import { toast as sonnerToast } from "sonner";

export type ToastId = string | number;

export interface ToastAction {
  label: ReactNode;
  onClick: () => void;
}

export interface ToastOptions {
  id?: ToastId;
  description?: ReactNode;
  /** Milliseconds on screen. Without it, see `LONG_TOAST_MS` for the kinds that stay longer. */
  duration?: number;
  action?: ToastAction;
  /** Sonner reports close, swipe and programmatic dismissals, including delayed ones. */
  onDismiss?: () => void;
  /** false keeps the attention overflow toast without a close button. */
  closeButton?: boolean;
  /** false keeps the attention overflow toast from swipe dismissal. */
  dismissible?: boolean;
}

/** A plain object: every method is a property, so tests can `vi.spyOn(toast, "error")`. */
export interface Toast {
  /** The neutral toast, sonner's bare `toast(message)`. */
  message(message: ReactNode, options?: ToastOptions): ToastId;
  success(message: ReactNode, options?: ToastOptions): ToastId;
  error(message: ReactNode, options?: ToastOptions): ToastId;
  info(message: ReactNode, options?: ToastOptions): ToastId;
  warning(message: ReactNode, options?: ToastOptions): ToastId;
  custom(render: (id: ToastId) => ReactNode, options?: ToastOptions): ToastId;
  dismiss(id?: ToastId): void;
  /** Ids of toasts on screen; the attention notifier dismisses its notices when the bell opens. */
  activeIds(): ToastId[];
}

// sonner stores the rendered value as a ReactNode, but its `custom` signature only admits elements.
type SonnerCustomRender = (id: ToastId) => ReactElement;

/**
 * How long a toast stays when the person must read a failure or can press a button in it. The
 * default of sonner is 4 seconds, which is enough only for a short confirmation.
 */
const LONG_TOAST_MS = 10_000;

function withLongDuration(options?: ToastOptions): ToastOptions {
  return { ...options, duration: options?.duration ?? LONG_TOAST_MS };
}

type ToastArgs = [message: ReactNode, options?: ToastOptions];

/** A confirmation keeps the default time, unless it offers an action such as Undo. */
function confirmationArgs(args: ToastArgs): ToastArgs {
  const [message, options] = args;
  return options?.action ? [message, withLongDuration(options)] : args;
}

export const toast: Toast = {
  message: (...args) => sonnerToast(...confirmationArgs(args)),
  success: (...args) => sonnerToast.success(...confirmationArgs(args)),
  error: (message, options) => sonnerToast.error(message, withLongDuration(options)),
  info: (...args) => sonnerToast.info(...confirmationArgs(args)),
  warning: (message, options) => sonnerToast.warning(message, withLongDuration(options)),
  custom: (render, ...rest) => sonnerToast.custom(render as SonnerCustomRender, ...rest),
  dismiss: (...args) => {
    sonnerToast.dismiss(...args);
  },
  activeIds: () => sonnerToast.getToasts().map(({ id }) => id),
};
