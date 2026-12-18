import { createContext } from "react";

/**
 * The occurrence key of the label section that renders a row. A Multiple label group shows
 * one root in each section of its labels. Rows read this key to select and range in their
 * own section. `null` outside such a section: the row keeps its real row key.
 */
export const SessionListRowOccurrenceContext = createContext<string | null>(null);
