// The border reports validity while the outer ring independently reports focus.
export const inputStyles = [
  "w-full min-w-0 rounded-md border border-line bg-canvas text-fg outline-none selection:bg-brand-tint-strong selection:text-fg placeholder:text-subtle",
  "transition-colors duration-fast ease-out hover:border-line-strong focus-visible:border-line-strong focus-visible:shadow-focus-ring",
  "disabled:cursor-not-allowed disabled:border-line-soft disabled:bg-sunken disabled:text-disabled disabled:opacity-100 disabled:placeholder:text-disabled",
  "aria-invalid:border-destructive aria-invalid:hover:border-destructive aria-invalid:focus-visible:border-destructive",
];

// Checkbox and radio share the same Base UI state attributes and hit area.
export const choiceStyles = [
  "peer relative flex size-4 shrink-0 items-center justify-center border border-line-strong bg-canvas outline-none after:absolute after:-inset-x-3 after:-inset-y-2",
  "transition-[background-color,border-color,scale] duration-fast ease-out focus-visible:shadow-focus-ring",
  "data-disabled:cursor-not-allowed data-disabled:opacity-50 data-checked:border-primary data-checked:bg-primary",
  "data-unchecked:not-data-disabled:not-data-readonly:hover:bg-surface-2 motion-safe:[html:not([data-reduce-motion=true])_&]:active:not-data-disabled:not-data-readonly:scale-95",
  "aria-invalid:border-destructive aria-invalid:data-checked:border-destructive data-invalid:border-destructive data-invalid:data-checked:border-destructive",
];

export const choiceIndicatorStyles =
  "motion-safe:transition-[opacity,scale] duration-fast ease-out motion-safe:[html:not([data-reduce-motion=true])_&]:data-starting-style:scale-75 motion-safe:data-starting-style:opacity-0 motion-safe:[html:not([data-reduce-motion=true])_&]:data-ending-style:scale-75 motion-safe:data-ending-style:opacity-0";
