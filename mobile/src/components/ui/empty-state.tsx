import type { ReactNode } from "react";
import { View } from "react-native";

import { cn } from "@/lib/cn";

import { Icon, type IconComponent } from "./icon";
import { Text } from "./text";

export interface EmptyStateProps {
  title: string;
  description?: string;
  icon?: IconComponent;
  /** Buttons under the text. */
  actions?: ReactNode;
  className?: string;
}

/** A centered message for an empty or blocked screen, with optional actions. */
export function EmptyState({ title, description, icon, actions, className }: EmptyStateProps) {
  return (
    <View className={cn("items-center justify-center gap-5 px-6 py-12", className)}>
      {icon && <Icon icon={icon} size={36} color="subtle" />}
      <View className="max-w-80 items-center gap-2">
        <Text variant="heading" accessibilityRole="header" className="text-center">
          {title}
        </Text>
        {description && (
          <Text variant="callout" tone="muted" className="text-center">
            {description}
          </Text>
        )}
      </View>
      {actions && <View className="w-full max-w-80 gap-3">{actions}</View>}
    </View>
  );
}
