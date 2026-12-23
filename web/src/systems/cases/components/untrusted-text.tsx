/**
 * Text from a signal, an agent or a provider. It renders as plain text, and `bdi` keeps a change of
 * direction inside it from reordering the words around it (US-018).
 */
import type { ComponentProps } from "react";

import { cn } from "@compozy/ui";

export function UntrustedText({ className, ...props }: ComponentProps<"bdi">) {
  return <bdi className={cn("wrap-anywhere", className)} dir="auto" {...props} />;
}
