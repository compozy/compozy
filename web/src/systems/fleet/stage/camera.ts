/**
 * The camera of the fleet view. It lives outside React: a move writes one transform on the world
 * layer. React hears about it only through `subscribe`, and reads coarse values from it.
 */
export interface CameraPose {
  /** Screen pixels of the world origin. */
  x: number;
  y: number;
  zoom: number;
}

export interface Rect {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface Insets {
  top: number;
  right: number;
  bottom: number;
  left: number;
}

export const MAX_ZOOM = 2.25;
const MIN_ZOOM_FLOOR = 0.08;
/** "Fit all" of one small place stops here, so a character never fills the screen. */
const FIT_MAX_ZOOM = 1.15;
/** Screen pixels of the world that stay in view at the edge of a drag. */
const KEEP_IN_VIEW = 160;
const FLIGHT_MS = 460;
/** A page in the background gets no frames. After this time the camera lands without them. */
const LAND_MS = FLIGHT_MS + 120;
/** After this pause the layer paints again at full sharpness. */
const SETTLE_MS = 140;

const clamp = (value: number, min: number, max: number) => Math.min(max, Math.max(min, value));
const easeOut = (t: number) => 1 - (1 - t) ** 3;

function prefersStill(): boolean {
  return window.matchMedia("(prefers-reduced-motion: reduce)").matches;
}

export interface FlyOptions {
  /** Moves without a flight. */
  jump?: boolean;
}

export class Camera {
  pose: CameraPose = { x: 0, y: 0, zoom: 1 };
  viewport = { width: 0, height: 0 };
  world = { width: 1, height: 1 };
  /** Where the first place starts. The ground before it is free for that place to grow. */
  private left = 0;
  insets: Insets = { top: 0, right: 0, bottom: 0, left: 0 };
  /** True until the owner moves the camera. A resize then fits the same thing again. */
  untouched = true;

  /** The world that the pose belongs to: the style and the shape of the view. */
  private shownWorld: string | null = null;
  /** The computer that filled the view last, in its world. */
  private shownPlace: string | null = null;
  /** The computer that a phone shows. It stays when the owner looks at one of its sessions. */
  page: string | null = null;
  private layer: HTMLElement | null = null;
  private stage: HTMLElement | null = null;
  private listeners = new Set<() => void>();
  private restListeners = new Set<() => void>();
  private flight = 0;
  private landing = 0;
  private still = false;
  /** Where the current flight ends. */
  private target: CameraPose | null = null;
  private settleTimer = 0;

  attach(stage: HTMLElement, layer: HTMLElement): () => void {
    this.stage = stage;
    this.layer = layer;
    this.write();
    return () => {
      this.land();
      window.clearTimeout(this.settleTimer);
      this.stage = null;
      this.layer = null;
    };
  }

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  /** Calls back when the camera stands still after a move. */
  onRest = (listener: () => void): (() => void) => {
    this.restListeners.add(listener);
    return () => this.restListeners.delete(listener);
  };

  setWorld(width: number, height: number, left = 0): void {
    this.world = { width: Math.max(1, width), height: Math.max(1, height) };
    this.left = Math.min(left, this.world.width - 1);
  }

  setViewport(width: number, height: number): void {
    this.viewport = { width, height };
  }

  /** The part of the screen that the controls use on each side. */
  setInsets(insets: Insets): void {
    this.insets = insets;
  }

  /**
   * True when the camera did not show this world before. A map that opens again with its old camera
   * keeps the pose of the owner.
   */
  enterWorld(key: string): boolean {
    const isNew = this.shownWorld !== key;
    this.shownWorld = key;
    return isNew;
  }

  /**
   * True when the owner chose another computer, or another world shows it. A room that closes gives
   * the map its old camera, and then the pose of the owner stays.
   */
  enterPlace(computerId: string | null, worldKey: string): boolean {
    const key = JSON.stringify([computerId, worldKey]);
    const isNew = this.shownPlace !== key;
    this.shownPlace = key;
    return isNew;
  }

  setPage(computerId: string | null): void {
    this.page = computerId;
  }

  setUntouched(untouched: boolean): void {
    this.untouched = untouched;
  }

  /** With `still` the camera jumps. The reduced motion of the system does the same. */
  setStill(still: boolean): void {
    this.still = still;
  }

  /** World pixels that the screen shows, with a margin in screen pixels. */
  view(margin = 0): Rect {
    const { x, y, zoom } = this.pose;
    return {
      x: (-x - margin) / zoom,
      y: (-y - margin) / zoom,
      width: (this.viewport.width + margin * 2) / zoom,
      height: (this.viewport.height + margin * 2) / zoom,
    };
  }

  /** The pose at the end of the current flight, or the pose now. */
  aim(): CameraPose {
    return this.target ?? this.pose;
  }

  toScreen(point: { x: number; y: number }, pose = this.pose): { x: number; y: number } {
    const { x, y, zoom } = pose;
    return { x: x + point.x * zoom, y: y + point.y * zoom };
  }

  minZoom(): number {
    return Math.max(MIN_ZOOM_FLOOR, Math.min(this.fitPose(this.all()).zoom * 0.7, 0.5));
  }

  /** The drawn part of the world. "Fit all" puts it in the middle. */
  all(): Rect {
    const { width, height } = this.world;
    return { x: this.left, y: 0, width: width - this.left, height };
  }

  /** The pose that shows a rectangle in the free part of the screen. */
  fitPose(rect: Rect, maxZoom = FIT_MAX_ZOOM): CameraPose {
    const { top, right, bottom, left } = this.insets;
    const width = Math.max(80, this.viewport.width - left - right);
    const height = Math.max(80, this.viewport.height - top - bottom);
    const zoom = clamp(
      Math.min(width / Math.max(1, rect.width), height / Math.max(1, rect.height)),
      MIN_ZOOM_FLOOR,
      maxZoom
    );
    return {
      zoom,
      x: left + (width - rect.width * zoom) / 2 - rect.x * zoom,
      y: top + (height - rect.height * zoom) / 2 - rect.y * zoom,
    };
  }

  fit(rect: Rect = this.all(), options: FlyOptions & { maxZoom?: number } = {}): void {
    this.go(this.fitPose(rect, options.maxZoom), options);
  }

  /** Puts a world point in the middle of the free part of the screen. */
  center(point: { x: number; y: number }, zoom = this.aim().zoom, options: FlyOptions = {}): void {
    const { top, right, bottom, left } = this.insets;
    const next = clamp(zoom, this.minZoom(), MAX_ZOOM);
    this.go(
      {
        zoom: next,
        x: left + (this.viewport.width - left - right) / 2 - point.x * next,
        y: top + (this.viewport.height - top - bottom) / 2 - point.y * next,
      },
      options
    );
  }

  pan(dx: number, dy: number): void {
    this.stop();
    this.untouched = false;
    this.set(this.bound({ ...this.pose, x: this.pose.x + dx, y: this.pose.y + dy }));
  }

  /** Zooms and keeps the world point under `at` (screen pixels) in place. */
  zoomAt(at: { x: number; y: number }, factor: number): void {
    this.stop();
    this.untouched = false;
    this.set(this.bound(this.zoomed(at, factor)));
  }

  /** One step of the zoom buttons and keys, around the middle of the free part. */
  zoomStep(factor: number): void {
    const { top, right, bottom, left } = this.insets;
    const at = {
      x: left + (this.viewport.width - left - right) / 2,
      y: top + (this.viewport.height - top - bottom) / 2,
    };
    this.untouched = false;
    this.go(this.bound(this.zoomed(at, factor)));
  }

  go(target: CameraPose, options: FlyOptions = {}): void {
    this.stop();
    if (options.jump || this.still || prefersStill() || this.viewport.width === 0) {
      this.set(target);
      this.rest();
      return;
    }
    const start = { ...this.pose };
    const began = performance.now();
    const step = (now: number) => {
      const t = Math.min(1, (now - began) / FLIGHT_MS);
      const k = easeOut(t);
      this.set({
        zoom: start.zoom * (target.zoom / start.zoom) ** k,
        x: start.x + (target.x - start.x) * k,
        y: start.y + (target.y - start.y) * k,
      });
      if (t < 1) this.flight = requestAnimationFrame(step);
      else this.stop();
    };
    this.target = target;
    this.flight = requestAnimationFrame(step);
    this.landing = window.setTimeout(() => {
      this.stop();
      this.set(target);
    }, LAND_MS);
  }

  /** Ends a flight where it goes. A map that goes away then keeps the view that it promised. */
  land(): void {
    const { target } = this;
    this.stop();
    if (target) this.set(target);
  }

  stop(): void {
    if (this.flight) cancelAnimationFrame(this.flight);
    window.clearTimeout(this.landing);
    this.flight = 0;
    this.target = null;
  }

  private zoomed(at: { x: number; y: number }, factor: number): CameraPose {
    const zoom = clamp(this.pose.zoom * factor, this.minZoom(), MAX_ZOOM);
    const k = zoom / this.pose.zoom;
    return { zoom, x: at.x - (at.x - this.pose.x) * k, y: at.y - (at.y - this.pose.y) * k };
  }

  private bound(pose: CameraPose): CameraPose {
    const { width, height } = this.viewport;
    return {
      zoom: pose.zoom,
      x: clamp(pose.x, KEEP_IN_VIEW - this.world.width * pose.zoom, width - KEEP_IN_VIEW),
      y: clamp(pose.y, KEEP_IN_VIEW - this.world.height * pose.zoom, height - KEEP_IN_VIEW),
    };
  }

  private set(pose: CameraPose): void {
    this.pose = pose;
    this.write();
    for (const listener of this.listeners) listener();
  }

  private write(): void {
    if (!this.layer || !this.stage) return;
    const { x, y, zoom } = this.pose;
    this.layer.style.transform = `translate3d(${x}px, ${y}px, 0) scale(${zoom})`;
    const inverse = String(Math.round(10_000 / zoom) / 10_000);
    if (this.layer.style.getPropertyValue("--fv-inv") !== inverse) {
      this.layer.style.setProperty("--fv-inv", inverse);
    }
    if (!this.stage.hasAttribute("data-fv-moving")) this.stage.setAttribute("data-fv-moving", "");
    window.clearTimeout(this.settleTimer);
    this.settleTimer = window.setTimeout(this.rest, SETTLE_MS);
  }

  private rest = (): void => {
    window.clearTimeout(this.settleTimer);
    this.stage?.removeAttribute("data-fv-moving");
    for (const listener of this.restListeners) listener();
  };
}
