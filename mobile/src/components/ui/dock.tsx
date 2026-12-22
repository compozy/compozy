import { Children, type ReactNode } from "react";
import { View } from "react-native";

import { cn } from "@/lib/cn";

import { type IconComponent } from "./icon";
import { IconWell } from "./icon-well";
import { Text } from "./text";

export interface DockProps {
  children: ReactNode;
  /** `false` for the same card inside a list: it lies flat and drops its shadow. */
  floating?: boolean;
  testID?: string;
}

/**
 * The card of one request that waits for the user, above the composer or in the "Needs you" list.
 * Build it from `Dock.Head`, `Dock.Body`, `Dock.Code`, `Dock.Meta`, and `Dock.Actions`.
 */
function DockRoot({ children, floating = true, testID }: DockProps) {
  return (
    <View
      testID={testID}
      className={cn("rounded-xl border border-line bg-card p-3.75", floating && "shadow-dock")}
    >
      {children}
    </View>
  );
}

export interface DockHeadProps {
  /** What the agent asks for, such as "Run command". */
  title: string;
  icon?: IconComponent;
  /** A face or a mark. It takes the place of `icon`. */
  leading?: ReactNode;
  /** The position in the stack, such as "1 of 3". */
  count?: string;
  /** A control at the end, after the count. */
  trailing?: ReactNode;
}

function DockHead({ title, icon, leading, count, trailing }: DockHeadProps) {
  return (
    <View className="flex-row items-center gap-2.75">
      {leading ?? (icon && <IconWell icon={icon} />)}
      <Text
        variant="item"
        weight="semibold"
        tone="strong"
        accessibilityRole="header"
        numberOfLines={2}
        className="flex-1"
      >
        {title}
      </Text>
      {count !== undefined && (
        <Text variant="mono" tone="muted">
          {count}
        </Text>
      )}
      {trailing}
    </View>
  );
}

function DockBody({ children, className }: { children: ReactNode; className?: string }) {
  return <View className={cn("mt-3", className)}>{children}</View>;
}

export interface DockCodeProps {
  children: string;
  /** Cuts a long command after this many lines. The caller owns the way to read the rest. */
  numberOfLines?: number;
}

/** The exact command or path. It wraps, so the user reads all of it before the answer. */
function DockCode({ children, numberOfLines }: DockCodeProps) {
  return (
    <View className="mb-2.25 mt-3 rounded-field bg-code-bg px-3.25 py-3 dark:bg-sunken">
      <Text variant="code" selectable numberOfLines={numberOfLines}>
        {children}
      </Text>
    </View>
  );
}

/** Where the request runs: the directory, the branch, the computer. */
function DockMeta({ children }: { children: ReactNode }) {
  return (
    <Text variant="mono" tone="muted" numberOfLines={1} ellipsizeMode="middle">
      {children}
    </Text>
  );
}

/** The answers, side by side and equally wide. Put the primary answer last. */
function DockActions({ children }: { children: ReactNode }) {
  return (
    <View className="mt-2.75 flex-row items-stretch gap-1.75 border-t border-line-soft pt-3">
      {Children.map(children, child => child && <View className="flex-1">{child}</View>)}
    </View>
  );
}

export const Dock = Object.assign(DockRoot, {
  Head: DockHead,
  Body: DockBody,
  Code: DockCode,
  Meta: DockMeta,
  Actions: DockActions,
});
