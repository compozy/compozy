// Invariant: waiting items apply one time, in order, at the next paint. The fallback applies them
// only when nothing paints. Owning layer: the paint batch of the phone.
import { PaintBatch } from "../paint-batch";

const callbacks = new Map<unknown, (time: number) => void>();

/** Draws one frame. */
function paint() {
  const due = [...callbacks.values()];
  callbacks.clear();
  for (const callback of due) callback(0);
}

function setup() {
  const apply = jest.fn();
  return { apply, batch: new PaintBatch<string>(apply) };
}

beforeEach(() => {
  jest.useFakeTimers();
  callbacks.clear();
  let id = 0;
  jest.spyOn(globalThis, "requestAnimationFrame").mockImplementation(callback => {
    id += 1;
    callbacks.set(id, callback);
    return id;
  });
  jest.spyOn(globalThis, "cancelAnimationFrame").mockImplementation(handle => {
    callbacks.delete(handle);
  });
});

afterEach(() => {
  jest.restoreAllMocks();
  jest.useRealTimers();
});

describe("PaintBatch", () => {
  it("Should apply the waiting items at the next paint, without the fallback", () => {
    const { apply, batch } = setup();
    batch.push("one");
    batch.push("two");
    expect(apply).not.toHaveBeenCalled();

    paint();
    expect(apply.mock.calls).toEqual([[["one", "two"]]]);
    jest.advanceTimersByTime(1_000);
    expect(apply).toHaveBeenCalledTimes(1);

    batch.push("three");
    paint();
    expect(apply).toHaveBeenLastCalledWith(["three"]);
  });

  it("Should apply the waiting items after 100 ms when nothing paints", () => {
    const { apply, batch } = setup();
    batch.push("one");
    jest.advanceTimersByTime(99);
    expect(apply).not.toHaveBeenCalled();

    jest.advanceTimersByTime(1);
    expect(apply.mock.calls).toEqual([[["one"]]]);
    paint();
    expect(apply).toHaveBeenCalledTimes(1);
  });

  it("Should run no later call after the items are applied early or dropped", () => {
    const { apply, batch } = setup();
    batch.push("one");
    batch.drain();
    expect(apply.mock.calls).toEqual([[["one"]]]);

    batch.push("two");
    batch.clear();
    paint();
    jest.advanceTimersByTime(1_000);
    expect(apply).toHaveBeenCalledTimes(1);
  });
});
