/** The cell of a pick in the look chooser. The ring is neutral: color is only in the faces. */
export const CELL =
  "relative grid min-w-0 cursor-pointer place-items-center rounded-md outline-none transition-[background-color,translate,box-shadow] duration-base hover:bg-hover focus-visible:shadow-focus-ring motion-reduce:transition-none";

export const CELL_ON = "bg-selected ring-2 ring-fg-strong ring-inset";

/** One cell of a group takes Tab. The arrows go to the others. */
export const tabStop = (isStop: boolean) => (isStop ? 0 : -1);
