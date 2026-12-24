import type { Page } from "@playwright/test";

/** What the client of one run has to work with. The daemon and its page stay the same. */
export interface StreamTraceConditions {
  /** The delay of the link in one direction. */
  latencyMs?: number;
  /** The rate of the link from the daemon. */
  megabitsPerSecond?: number;
  /** Extra time for each decode. */
  decodeMs?: number;
}

export interface StreamTraceReport {
  /** Pictures that arrived and that the client drew during the scroll. */
  arrived: number;
  painted: number;
  paintedPerSecond: number;
  receivedBytes: number;
  /** The daemon and the page use the same host clock. */
  startedAtMs: number;
  durationMs: number;
  /** Times relative to scroll start. The simulated link sits between socket and arrival. */
  arrivals: {
    socketMs: number;
    arrivalMs: number;
    width: number | null;
    paintMs: number | null;
  }[];
  /** From the arrival of a picture to the start of its decode. */
  queueMs: TraceSpread;
  /** From a wheel event to the first drawn picture that shows it. */
  inputToPaintMs: TraceSpread;
  /** Width of the drawn pictures, in picture pixels. */
  pictureWidth: { min: number; max: number };
}

/** Count actual Chromium restarts. A JPEG width change alone can also come from the socket writer. */
export function castTrace(log: string, tab: string, report: StreamTraceReport) {
  const event = /browser\.cast\.started tab_id=(\S+) at_ms=(\d+) width=(\d+) restart=(true|false)/g;
  const restarts: { atMs: number; width: number }[] = [];
  let initialWidth: number | null = null;
  for (const [, id, time, width, restart] of log.matchAll(event)) {
    if (id !== tab) continue;
    const atMs = Number(time) - report.startedAtMs;
    if (atMs < 0 || (atMs === 0 && restart === "false")) initialWidth = Number(width);
    else if (atMs <= report.durationMs && restart === "true") {
      restarts.push({ atMs, width: Number(width) });
    }
  }
  // An absent start record cannot prove zero restarts.
  return { initialWidth, castRestarts: initialWidth === null ? null : restarts.length, restarts };
}

export interface TraceSpread {
  p50: number | null;
  p95: number | null;
}

const TRACE = "__browserStreamTrace";
const CONDITIONS = "__browserStreamConditions";
const MARKER_CELLS = 12;
const STEP_PX = 40;
const SCROLL_STEPS = 240;
const SCROLL_MS = 4_000;

/** One drawn picture, in picture pixels. */
export interface PaintedPicture {
  /** The scroll step that the page shows in it. */
  step: number;
  width: number;
  height: number;
}

interface PageTrace {
  scroll(): Promise<StreamTraceReport>;
  watch(url: string): Promise<void>;
  readonly watched: number;
  readonly lastPicture: PaintedPicture | null;
}

/**
 * A long page that shows its scroll step as black and white cells, so a picture names the input
 * that it contains. After the last step, the page reports its state to `/scrolled`.
 */
export function streamTracePage(color: string): string {
  return `<style>
      body { margin: 0; background: ${color}; color: #fff; font: 16px/24px sans-serif }
      p { margin: 0 0 0 48px; height: 24px }
      div { position: fixed; inset: 0 0 auto; display: flex; height: 10vh }
      i { flex: 1; background: #000 }
    </style>
    <main></main><div></div>
    <script>
      document.querySelector("main").innerHTML = Array.from(
        { length: 600 },
        (_, row) => "<p>Row " + row + " of the reference scroll</p>"
      ).join("");
      const marker = document.querySelector("div");
      marker.innerHTML = "<i></i>".repeat(${MARKER_CELLS});
      let distance = 0;
      let report;
      addEventListener("wheel", event => {
        event.preventDefault();
        distance += event.deltaY;
        const step = Math.round(distance / ${STEP_PX});
        scrollTo(0, step * ${STEP_PX});
        [...marker.children].forEach((cell, bit) => {
          cell.style.background = (step >> bit) & 1 ? "#fff" : "#000";
        });
        clearTimeout(report);
        report = setTimeout(() => fetch("/scrolled?step=" + step), 500);
      }, { passive: false });
    </script>`;
}

/** Records the stream of the pages that load after this call. Production code has no part in it. */
export async function installStreamTrace(page: Page): Promise<void> {
  await page.addInitScript(recordStream, {
    trace: TRACE,
    conditions: CONDITIONS,
    cells: MARKER_CELLS,
    stepPx: STEP_PX,
    steps: SCROLL_STEPS,
    durationMs: SCROLL_MS,
  });
}

/** The next load of the page uses these conditions. */
export async function setStreamConditions(
  page: Page,
  conditions: StreamTraceConditions
): Promise<void> {
  await page.evaluate(([key, value]) => sessionStorage.setItem(key, value), [
    CONDITIONS,
    JSON.stringify(conditions),
  ] as const);
}

/** Does the reference scroll on the Browser page and returns the numbers of that time. */
export async function traceReferenceScroll(page: Page): Promise<StreamTraceReport> {
  return page.evaluate(key => (Reflect.get(window, key) as PageTrace).scroll(), TRACE);
}

/** The last picture that the client drew. */
export async function lastPaintedPicture(page: Page): Promise<PaintedPicture | null> {
  return page.evaluate(key => (Reflect.get(window, key) as PageTrace).lastPicture, TRACE);
}

/** Connects a second viewer that only acknowledges. It ends with the document of `page`. */
export async function watchStream(page: Page, url: string): Promise<void> {
  await page.evaluate(([key, path]) => (Reflect.get(window, key) as PageTrace).watch(path), [
    TRACE,
    url,
  ] as const);
}

export async function watchedPictures(page: Page): Promise<number> {
  return page.evaluate(key => (Reflect.get(window, key) as PageTrace).watched, TRACE);
}

interface TraceSettings {
  trace: string;
  conditions: string;
  cells: number;
  stepPx: number;
  steps: number;
  durationMs: number;
}

/** Runs in the page, so it can use its argument only. */
function recordStream({ trace, conditions, cells, stepPx, steps, durationMs }: TraceSettings) {
  const {
    latencyMs = 0,
    megabitsPerSecond = 0,
    decodeMs = 0,
  } = JSON.parse(sessionStorage.getItem(conditions) ?? "{}") as StreamTraceConditions;
  type Picture = {
    socket: number;
    arrived: number;
    width: number | null;
    bytes: number;
    decoding?: number;
    painted?: number;
  };
  // A replaced picture never reaches createImageBitmap. Read its JPEG header without a decode.
  function jpegWidth(data: ArrayBuffer) {
    const view = new DataView(data);
    for (let offset = 2; offset + 9 <= view.byteLength && view.getUint8(offset) === 0xff;) {
      const marker = view.getUint8(offset + 1);
      if (marker === 0xc0 || marker === 0xc2) return view.getUint16(offset + 7);
      if (marker === 0xda || marker === 0xd9) break;
      offset += 2 + view.getUint16(offset + 2);
    }
    return null;
  }
  type Paint = PaintedPicture & { at: number };
  const pictures: Picture[] = [];
  const paints: Paint[] = [];
  // The same picture is a buffer, then a blob, then a bitmap.
  const origins = new WeakMap<object, Picture>();

  /** One direction of the link. It delivers in order. */
  function link(bitsPerMs: number) {
    const waiting: { at: number; deliver: () => void }[] = [];
    let free = 0;
    const arm = () => {
      const [next] = waiting;
      if (next) setTimeout(drain, Math.max(0, next.at - performance.now()));
    };
    const drain = () => {
      while (waiting[0] && waiting[0].at <= performance.now()) waiting.shift()?.deliver();
      arm();
    };
    return (bytes: number, deliver: () => void) => {
      if (!latencyMs && !bitsPerMs) {
        deliver();
        return;
      }
      free = Math.max(performance.now(), free) + (bitsPerMs ? (bytes * 8) / bitsPerMs : 0);
      waiting.push({ at: free + latencyMs, deliver });
      if (waiting.length === 1) arm();
    };
  }

  const NativeSocket = window.WebSocket;
  window.WebSocket = new Proxy(NativeSocket, {
    construct(target, args: ConstructorParameters<typeof WebSocket>) {
      const socket = new target(...args);
      if (!/\/browsers\/[^/]+\/stream\?/.test(String(args[0]))) return socket;
      const down = link(megabitsPerSecond * 1_000);
      const up = link(0);
      const send = socket.send.bind(socket);
      let handler: WebSocket["onmessage"] = null;
      socket.addEventListener("message", event => {
        const data: unknown = event.data;
        const bytes = data instanceof ArrayBuffer ? data.byteLength : String(data).length;
        const socketAt = performance.now();
        down(bytes, () => {
          if (data instanceof ArrayBuffer && bytes) {
            const picture = {
              socket: socketAt,
              arrived: performance.now(),
              bytes,
              width: jpegWidth(data),
            };
            pictures.push(picture);
            origins.set(data, picture);
          }
          handler?.call(socket, event);
        });
      });
      Object.defineProperties(socket, {
        onmessage: {
          get: () => handler,
          set: (next: WebSocket["onmessage"]) => {
            handler = next;
          },
        },
        send: {
          value: (data: string) =>
            up(data.length, () => {
              if (socket.readyState === NativeSocket.OPEN) send(data);
            }),
        },
      });
      return socket;
    },
  });

  window.Blob = new Proxy(window.Blob, {
    construct(target, args: ConstructorParameters<typeof Blob>) {
      const blob = new target(...args);
      const [part] = args[0] ?? [];
      const picture = part instanceof ArrayBuffer ? origins.get(part) : undefined;
      if (picture) origins.set(blob, picture);
      return blob;
    },
  });

  const decode = window.createImageBitmap.bind(window) as (
    ...args: unknown[]
  ) => Promise<ImageBitmap>;
  window.createImageBitmap = (async (...args: unknown[]) => {
    const picture = origins.get(args[0] as object);
    if (!picture) return decode(...args);
    picture.decoding = performance.now();
    const bitmap = await decode(...args);
    if (decodeMs) await new Promise(resolve => setTimeout(resolve, decodeMs));
    origins.set(bitmap, picture);
    return bitmap;
  }) as typeof createImageBitmap;

  const probe = new OffscreenCanvas(cells, 1).getContext("2d", { willReadFrequently: true });
  /** Reads the cells that the page shows in the top tenth of the picture. */
  function pictureStep(bitmap: ImageBitmap): number {
    if (!probe) throw new Error("The stream trace cannot read a picture.");
    for (let cell = 0; cell < cells; cell++) {
      const x = Math.floor(((cell + 0.5) * bitmap.width) / cells);
      probe.drawImage(bitmap, x, Math.floor(bitmap.height / 20), 1, 1, cell, 0, 1, 1);
    }
    const { data } = probe.getImageData(0, 0, cells, 1);
    let step = 0;
    for (let cell = 0; cell < cells; cell++) if ((data[cell * 4] ?? 0) > 127) step |= 1 << cell;
    return step;
  }

  const draw = CanvasRenderingContext2D.prototype.drawImage as (...args: unknown[]) => void;
  CanvasRenderingContext2D.prototype.drawImage = function (
    this: CanvasRenderingContext2D,
    ...args: unknown[]
  ) {
    Reflect.apply(draw, this, args);
    const [image] = args;
    if (!(image instanceof ImageBitmap)) return;
    const picture = origins.get(image);
    if (!picture) return;
    const { width, height } = image;
    picture.painted = performance.now();
    paints.push({ at: picture.painted, step: pictureStep(image), width, height });
  };

  const spread = (values: number[]) => {
    const sorted = [...values].sort((a, b) => a - b);
    const at = (share: number) => {
      const value = sorted[Math.ceil(sorted.length * share) - 1];
      return value === undefined ? null : Math.round(value * 10) / 10;
    };
    return { p50: at(0.5), p95: at(0.95) };
  };

  async function scroll(): Promise<StreamTraceReport> {
    const page = document.querySelector('canvas[aria-label="Browser page"]');
    if (!page) throw new Error("The Browser shows no page.");
    const bounds = page.getBoundingClientRect();
    const inputs: { at: number; step: number }[] = [];
    const start = performance.now();
    let step = 0;
    while (step < steps) {
      await new Promise(resolve => requestAnimationFrame(resolve));
      const at = performance.now();
      const next = Math.min(steps, Math.floor(((at - start) * steps) / durationMs));
      if (next === step) continue;
      inputs.push({ at, step: next });
      page.dispatchEvent(
        new WheelEvent("wheel", {
          bubbles: true,
          cancelable: true,
          clientX: bounds.left + bounds.width / 2,
          clientY: bounds.top + bounds.height / 2,
          deltaY: (next - step) * stepPx,
        })
      );
      step = next;
    }
    const end = performance.now();
    // The last inputs also need their picture. A run that never shows them fails in its test.
    const deadline = end + 5_000;
    while ((paints.at(-1)?.step ?? 0) < steps && performance.now() < deadline)
      await new Promise(resolve => setTimeout(resolve, 20));
    const during = ({ at }: { at: number }) => at >= start && at <= end;
    const drawn = paints.filter(during);
    const received = pictures.filter(({ arrived }) => during({ at: arrived }));
    const widths = drawn.map(({ width }) => width);
    const relative = (at: number) => Math.round((at - start) * 10) / 10;
    return {
      startedAtMs: Math.round(performance.timeOrigin + start),
      durationMs: relative(end),
      arrivals: received.map(({ socket, arrived, width, painted }) => ({
        socketMs: relative(socket),
        arrivalMs: relative(arrived),
        width,
        paintMs: painted === undefined ? null : relative(painted),
      })),
      arrived: received.length,
      painted: drawn.length,
      paintedPerSecond: Math.round((drawn.length * 10_000) / (end - start)) / 10,
      receivedBytes: received.reduce((total, { bytes }) => total + bytes, 0),
      queueMs: spread(
        received.flatMap(({ arrived, decoding }) =>
          decoding === undefined ? [] : [decoding - arrived]
        )
      ),
      inputToPaintMs: spread(
        inputs.flatMap(input => {
          const paint = paints.find(({ at, step: shown }) => at >= input.at && shown >= input.step);
          return paint ? [paint.at - input.at] : [];
        })
      ),
      pictureWidth: { min: Math.min(...widths), max: Math.max(...widths) },
    };
  }

  let watched = 0;
  function watch(path: string) {
    const url = new URL(path, location.href);
    url.protocol = url.protocol.replace("http", "ws");
    const socket = new NativeSocket(url);
    socket.binaryType = "arraybuffer";
    socket.addEventListener("message", ({ data }: MessageEvent<unknown>) => {
      if (!(data instanceof ArrayBuffer)) return;
      if (data.byteLength) watched++;
      socket.send(JSON.stringify({ type: "ack" }));
    });
    return new Promise<void>((resolve, reject) => {
      socket.addEventListener("open", () => resolve());
      socket.addEventListener("error", () => reject(new Error("The second viewer has no stream.")));
    });
  }

  Reflect.set(window, trace, {
    scroll,
    watch,
    get watched() {
      return watched;
    },
    get lastPicture() {
      return paints.at(-1) ?? null;
    },
  } satisfies PageTrace);
}
