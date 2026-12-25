"use client";

import type * as React from "react";

import { TriangleAlertIcon } from "../../icons";
import { cn } from "../../lib/utils";
import { Alert, AlertDescription } from "../alert";

interface ConfirmDialogErrorProps {
  error: React.ReactNode;
  errorProps?: React.ComponentProps<"div">;
  /** True below a note, a body or a typing field. That block already pads the space above. */
  stacked: boolean;
}

/** The failure of the last attempt, directly above the footer. Renders nothing without an error. */
function ConfirmDialogError({ error, errorProps, stacked }: ConfirmDialogErrorProps) {
  if (!error) return null;
  const { className, ...restErrorProps } = errorProps ?? {};
  return (
    <div className={cn("px-5 pb-5", !stacked && "pt-4")}>
      <Alert
        variant="destructive"
        {...restErrorProps}
        className={cn("text-form-hint leading-normal", className)}
      >
        <TriangleAlertIcon aria-hidden="true" />
        <AlertDescription>{error}</AlertDescription>
      </Alert>
    </div>
  );
}

export { ConfirmDialogError };
