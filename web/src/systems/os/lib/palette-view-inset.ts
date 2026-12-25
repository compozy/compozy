/**
 * Palette spatial grammar: one 20px left rail, 32px command rows.
 *
 * Command keeps `p-1` (4px). List `px-1` + item `px-3` lands the group
 * labels and the mark column on the same edge. Footer keys and breadcrumb
 * marks use `px-4` inside that frame. Do not add a second frame pad — that
 * is what used to split the rail into three edges.
 *
 * Each row starts with `OsPaletteRowMark` (20px) and a 12px gap, so every
 * label of a list starts in one column. The row classes set no line height:
 * a truncated label needs its own, or its descenders are cut.
 *
 * Zones stay distinct: a `--line` hairline closes the query head, then
 * the results well uses the same 12px inset as its bottom edge. Row
 * height is compact; the chrome around the list is not.
 */

export const paletteInputRailClass = "[&_[data-slot=command-input-group]]:px-3";

/** Query head: breadcrumb + field, closed by the same hairline as the footer. */
export const paletteHeadClass = "border-b border-line pb-2";

export const paletteListClass = "max-h-[46vh] px-1 pt-3 pb-3";

export const paletteGroupClass =
  "p-0 **:[[cmdk-group-heading]]:px-3 **:[[cmdk-group-heading]]:py-1 **:[[cmdk-group-heading]]:text-faint";

export const paletteGroupFollowClass = "mt-2 border-t border-line pt-2";

/**
 * One plate marks the current row in each palette list. The kit's hover plate is the fill of a key
 * cap, so the cap of a selected row would disappear on it.
 */
const paletteCurrentRowClass = "aria-selected:bg-selected";

/** A row that cannot run keeps its ink: the row states the reason, and a fade makes it hard to read. */
const paletteDisabledRowClass = "data-[disabled=true]:opacity-100";

export const paletteRowClass = `mt-0.5 h-control-compact gap-3 px-3 py-0 first:mt-0 ${paletteDisabledRowClass} ${paletteCurrentRowClass}`;

export const paletteRowTwoLineClass = `mt-0.5 min-h-11 gap-3 px-3 py-1 first:mt-0 ${paletteDisabledRowClass} ${paletteCurrentRowClass}`;

/** Search results: a space separates the groups, not a line. */
export const paletteResultGroupClass =
  "p-0 not-first:mt-4 **:[[cmdk-group-heading]]:px-3 **:[[cmdk-group-heading]]:pt-1 **:[[cmdk-group-heading]]:pb-2 **:[[cmdk-group-heading]]:font-medium **:[[cmdk-group-heading]]:text-subtle";

/** A group of the root that follows another one: results keep a space, the list at rest a line. */
export function paletteRootGroupClass(searching: boolean, follows = true): string {
  if (searching) return paletteResultGroupClass;
  return follows ? `${paletteGroupClass} ${paletteGroupFollowClass}` : paletteGroupClass;
}

/**
 * A result has two lines or more. A row of an earlier answer keeps its ink while the new one comes,
 * so nothing flickers.
 */
export const paletteResultRowClass = `items-start gap-3 rounded-lg px-3 py-2.5 leading-none ${paletteDisabledRowClass} ${paletteCurrentRowClass}`;

/** One line that acts on the search, in the column of the results. */
export const paletteActionRowClass = `h-10 gap-3 rounded-lg px-3 py-0 text-item-title leading-none ${paletteCurrentRowClass}`;

/** Glyphs that sit in the open (back icon, breadcrumb, footer keys). */
export const paletteViewLeadClass = "px-4";

/** Boxed chrome that is not a CommandItem (filter chips). */
export const paletteViewGutterClass = "px-4";

export const paletteViewListClass = paletteListClass;

export function paletteItemClass(twoLine = false): string {
  return twoLine ? paletteRowTwoLineClass : paletteRowClass;
}

export function paletteRowEstimate(twoLine = false): number {
  return twoLine ? 44 : 32;
}

/** The search field in a head of 64 px. */
export const paletteFieldClass =
  "[&_[data-slot=command-input-group]]:h-12 [&_[data-slot=command-input-group]]:gap-3 [&_[data-slot=command-input-group]]:text-prose-h2";

/** Only the results scroll: the head, the note and the footer keep their place in the frame. */
export const paletteFrameListClass = "max-h-none min-h-0 flex-1 scroll-py-3 px-2 py-3";

export const paletteFrameNoteClass = "shrink-0 border-t border-line px-5 py-3";

export const paletteFrameFooterClass = "shrink-0 border-line px-5 py-3";
