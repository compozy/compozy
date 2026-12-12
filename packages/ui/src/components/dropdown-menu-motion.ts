// Base UI owns placement and mount timing. Scale from the resolved anchor so
// collisions, RTL and submenus all use the same transition without sliding.
export const MENU_POPUP_MOTION =
  "origin-(--transform-origin) transition-[opacity,scale] duration-base ease-out data-starting-style:opacity-0 app-motion-safe:data-starting-style:scale-98 data-ending-style:opacity-0 data-ending-style:duration-fast data-instant:transition-none motion-reduce:transition-none";
