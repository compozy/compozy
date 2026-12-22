import { View, type ViewProps } from "react-native";

import { cn } from "@/lib/cn";

export type SurfaceVariant = "card" | "sunken" | "elevated";

const VARIANT_CLASS: Record<SurfaceVariant, string> = {
  card: "bg-card border border-line",
  sunken: "bg-surface-2",
  elevated: "bg-elevated border border-line-soft shadow-card",
};

export interface SurfaceProps extends ViewProps {
  variant?: SurfaceVariant;
  /** Adds the standard inner padding. Lists that own their row padding turn it off. */
  padded?: boolean;
  className?: string;
}

/** A content container: card background, token radius, and hairline border. */
export function Surface({ variant = "card", padded = true, className, ...props }: SurfaceProps) {
  return (
    <View
      className={cn(
        "overflow-hidden rounded-xl",
        VARIANT_CLASS[variant],
        padded && "p-4",
        className
      )}
      {...props}
    />
  );
}
