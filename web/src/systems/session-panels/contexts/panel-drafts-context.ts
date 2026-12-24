import { createContext } from "react";

import type { PanelDraftsStore } from "../stores/panel-drafts-store";

/** The open panel gives it. Without a panel, as in a story, each text field keeps its own text. */
export const PanelDraftsContext = createContext<PanelDraftsStore | null>(null);

/** The header and the tab that hold a standard composer. See `draftPlace`. */
export const PanelDraftPlaceContext = createContext("");
