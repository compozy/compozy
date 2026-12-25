import { createContext } from "react";

/**
 * Whether the session window around this subtree is in phone layout. The sessions split
 * measures the window and provides it, so the rail can carry the view controls.
 */
export const SessionWindowPhoneContext = createContext(false);
