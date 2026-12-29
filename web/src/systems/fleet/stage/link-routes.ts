/** All lines from one place to another place become one line with a number, so the map stays calm. */
import type { PlaceLink } from "../layout/links";

export function mergeRoutes(links: readonly PlaceLink[]): readonly PlaceLink[] {
  const routes = new Map<string, PlaceLink>();
  // A message is news. A parent line only shows where no message runs.
  const order = [...links].sort(
    (a, b) =>
      Number(a.type === "parent") - Number(b.type === "parent") ||
      (a.ageSeconds ?? 0) - (b.ageSeconds ?? 0)
  );
  for (const link of order) {
    const key = `${link.fromComputerId}>${link.toComputerId}`;
    const route = routes.get(key);
    if (!route) routes.set(key, link);
    else if (link.type === "message") {
      routes.set(key, {
        ...route,
        count: route.count + link.count,
        bothWays: route.bothWays || link.bothWays,
      });
    }
  }
  return [...routes.values()];
}
