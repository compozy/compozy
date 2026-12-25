// Base UI marks a popup whose trigger left the view, such as a menu of a message that scrolled away.
// Hide the popup and keep it mounted, so its focus and its state are there when the trigger returns.
// Do not use it with an explicit anchor. A point at the edge of the screen and an element that a list
// replaced also count as hidden, and the popup must stay on screen for them.
export const HIDE_WITH_TRIGGER =
  "data-anchor-hidden:pointer-events-none data-anchor-hidden:opacity-0";
