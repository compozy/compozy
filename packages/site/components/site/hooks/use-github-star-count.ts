"use client";

import { useEffect, useState } from "react";

import { loadGithubStars } from "@/components/site/github-stars-api";

/** One request per page load, shared by every component that shows the count. */
let pending: Promise<number | null> | null = null;

/** A request without a count is forgotten, so the next component that mounts asks again. */
async function requestStarCount(): Promise<number | null> {
  try {
    const stars = await loadGithubStars();
    if (stars === null) pending = null;
    return stars;
  } catch (error) {
    console.warn("GitHub star count unavailable", error);
    pending = null;
    return null;
  }
}

function starCount(): Promise<number | null> {
  pending ??= requestStarCount();
  return pending;
}

/** The live stargazer count of compozy/compozy, or `null` until it loads or when GitHub is unavailable. */
export function useGithubStarCount(): number | null {
  const [stars, setStars] = useState<number | null>(null);
  useEffect(() => {
    let active = true;
    void starCount().then(count => {
      if (active) setStars(count);
    });
    return () => {
      active = false;
    };
  }, []);
  return stars;
}

/** Test seam: forget the shared request. */
export function resetGithubStarCount() {
  pending = null;
}
