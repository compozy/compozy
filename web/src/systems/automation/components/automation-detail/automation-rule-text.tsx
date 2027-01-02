import type { ComponentType, ReactNode } from "react";

/** An icon of the set, or the logo of a service. */
export type RuleIcon = ComponentType<{ className?: string }>;

export function RuleHeadline({ icon: Icon, children }: { icon: RuleIcon; children: ReactNode }) {
  return (
    <span className="flex flex-wrap items-center gap-2">
      <Icon aria-hidden="true" className="size-3.5 text-subtle" />
      <b className="text-form-input font-medium text-fg-strong">{children}</b>
    </span>
  );
}

export function RuleSubLine({ children }: { children: ReactNode }) {
  return <span className="mt-1.5 text-eyebrow leading-normal text-subtle">{children}</span>;
}

export function RuleCode({ children }: { children: ReactNode }) {
  return <code className="font-mono text-mono-id wrap-anywhere text-faint">{children}</code>;
}
