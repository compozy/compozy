import { createContext, useContext } from "react";

/** A view outside the retained desktop is live by default. */
export const WindowLiveDataContext = createContext(true);

export function useCurrentWindowLiveDataEnabled() {
  return useContext(WindowLiveDataContext);
}
