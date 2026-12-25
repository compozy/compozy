import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { Suspense, type ReactNode } from "react";

import { ConfirmDialog } from "@compozy/ui";

import { OsWindowErrorBoundary } from "./os-window-error-boundary";

interface ShellOverlayBoundaryProps {
  children: ReactNode;
  /** False while the host keeps a closed overlay mounted: its failure then shows nothing. */
  open?: boolean;
  /** What could not open. */
  title?: string;
  onClose: () => void;
}

/**
 * Contains the failure of one shell dialog or overlay, its code load included: the desktop stays,
 * and a dialog offers Close and Reload in the overlay's place.
 */
export function ShellOverlayBoundary({
  children,
  open = true,
  title,
  onClose,
}: ShellOverlayBoundaryProps) {
  const locale = useLocale();
  const heading = title ?? m.shell_this_dialog_couldnt_open({}, { locale });
  return (
    <OsWindowErrorBoundary
      title={heading}
      fallback={retry => (
        <ConfirmDialog
          open={open}
          title={heading}
          description={m.shell_reload_compozy_os_to_try_again({}, { locale })}
          cancelLabel={m.shell_close_2({}, { locale })}
          confirmLabel={m.shell_reload({}, { locale })}
          onConfirm={() => window.location.reload()}
          onOpenChange={nextOpen => {
            if (nextOpen) return;
            // The next open starts from the overlay again, not from this failure.
            retry();
            onClose();
          }}
        />
      )}
    >
      <Suspense fallback={null}>{children}</Suspense>
    </OsWindowErrorBoundary>
  );
}
