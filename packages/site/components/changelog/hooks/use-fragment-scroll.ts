"use client";

import { useEffect } from "react";

import { fragmentId } from "@/lib/url-fragment";

/**
 * Scrolls to the release of the fragment on the first load. The stored HTML has only the default
 * list, so the browser cannot find a beta or an older release before the list reads the URL.
 */
export function useFragmentScroll() {
  useEffect(() => {
    // The browser or the router already moved the page: that position wins.
    if (window.scrollY !== 0) return;
    const id = fragmentId(window.location.hash);
    if (id) document.getElementById(id)?.scrollIntoView();
  }, []);
}
