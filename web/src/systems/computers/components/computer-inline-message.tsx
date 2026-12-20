import type { ReactNode } from "react";

/** Keep the element in the position that the translated sentence specifies. */
export function computerInlineMessage(message: (slot: string) => string, element: ReactNode) {
  const slot = "\uFFFC";
  const [before, after] = message(slot).split(slot);
  return (
    <>
      {before}
      {element}
      {after}
    </>
  );
}
