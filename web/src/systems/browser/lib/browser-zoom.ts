const zoomSteps = [25, 33, 50, 67, 75, 80, 90, 100, 110, 125, 150, 175, 200, 250, 300, 400, 500];

/** Returns the next page zoom step, 100 for a reset, or undefined at either end. */
export function nextBrowserZoom(zoom: number, direction: number) {
  if (direction === 0) return 100;
  return direction > 0
    ? zoomSteps.find(step => step > zoom)
    : zoomSteps.filter(step => step < zoom).at(-1);
}
