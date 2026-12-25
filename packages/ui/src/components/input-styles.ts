// The border reports validity while the outer ring independently reports focus.
export const inputStyles = [
  "w-full min-w-0 rounded-md border border-line bg-canvas text-fg outline-none selection:bg-brand-tint-strong selection:text-fg placeholder:text-subtle",
  "transition-colors duration-fast ease-out hover:border-line-strong focus-visible:border-line-strong focus-visible:shadow-focus-ring",
  "disabled:cursor-not-allowed disabled:border-line-soft disabled:bg-sunken disabled:text-disabled disabled:opacity-100 disabled:placeholder:text-disabled",
  "aria-invalid:border-destructive aria-invalid:hover:border-destructive aria-invalid:focus-visible:border-destructive",
];

// Checkbox and radio share the same Base UI state attributes and hit area. An empty box is only its
// outline, so the outline takes the 3:1 indicator ink and not a decorative hairline.
export const choiceStyles = [
  "peer relative flex size-4 shrink-0 items-center justify-center border border-indicator bg-canvas outline-none after:absolute after:-inset-x-3 after:-inset-y-2",
  "focus-visible:shadow-focus-ring",
  "data-disabled:cursor-not-allowed data-disabled:opacity-50 data-checked:border-primary data-checked:bg-primary",
  "data-unchecked:not-data-disabled:not-data-readonly:hover:bg-surface-2",
  "aria-invalid:border-destructive aria-invalid:data-checked:border-destructive data-invalid:border-destructive data-invalid:data-checked:border-destructive",
];

export const choiceMotion =
  "transition-[background-color,border-color,scale] duration-fast ease-out app-motion-safe:active:not-data-disabled:not-data-readonly:scale-95";

export const choiceIndicatorMotion =
  "app-motion-safe:transition-[opacity,scale] app-motion-safe:duration-fast ease-out app-motion-safe:data-starting-style:scale-75 app-motion-safe:data-starting-style:opacity-0 app-motion-safe:data-ending-style:scale-75 app-motion-safe:data-ending-style:opacity-0";

// Preset pills of the day and schedule pickers, on the outline button: quiet at rest, and the
// `selected` plate of the day buttons when pressed.
export const presetPillStyles =
  "bg-canvas text-muted-foreground hover:text-fg aria-pressed:border-line-strong aria-pressed:bg-selected aria-pressed:text-fg-strong aria-pressed:disabled:text-subtle";
