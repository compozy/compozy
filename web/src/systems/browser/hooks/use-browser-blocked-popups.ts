import { useState } from "react";
import type { BlockedPopup } from "../components/browser-blocked-popups";
import { browserLocation } from "../lib/browser-address";

const maxPopups = 20;
const noPopups: readonly BlockedPopup[] = [];
const documentOf = (url: string) => url.split("#", 1)[0] ?? "";

/** The pages that the document on screen tried to open. A navigation clears them. */
export function useBrowserBlockedPopups(url: string) {
  const page = documentOf(url);
  const [list, setList] = useState({ page, items: noPopups });
  if (list.page !== page) setList({ page, items: noPopups });
  return {
    popups: list.page === page ? list.items : noPopups,
    addPopup(address: string) {
      const { href } = browserLocation(address);
      // A blank window has no address that the operator can open.
      if (!href) return;
      setList(previous =>
        previous.items.length >= maxPopups || previous.items.some(item => item.url === href)
          ? previous
          : { ...previous, items: [...previous.items, { id: href, url: href }] }
      );
    },
    removePopup: ({ id }: BlockedPopup) =>
      setList(previous => ({ ...previous, items: previous.items.filter(item => item.id !== id) })),
  };
}
