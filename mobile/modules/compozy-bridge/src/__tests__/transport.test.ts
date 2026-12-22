import { waitFor } from "@testing-library/react-native";

import NativeBridge from "../CompozyBridgeModule";
import { openBridgeStream } from "../transport";

type Listener = (payload: { streamId: number; code?: string; message?: string }) => void;

const mockListeners = new Map<string, Set<Listener>>();

jest.mock("../CompozyBridgeModule", () => ({
  __esModule: true,
  default: {
    addListener: (event: string, listener: Listener) => {
      const group = mockListeners.get(event) ?? new Set<Listener>();
      mockListeners.set(event, group.add(listener));
      return { remove: () => group.delete(listener) };
    },
    openStream: jest.fn(async () => undefined),
    closeStream: jest.fn(),
  },
}));

const native = jest.mocked(NativeBridge);

function openStream() {
  const handlers = { onError: jest.fn(), onClose: jest.fn() };
  const stream = openBridgeStream("cmp_01", "/api/stream", null, jest.fn(), handlers);
  const streamId = native.openStream.mock.lastCall?.[0] ?? 0;
  const emit = (event: string, payload: object = {}) => {
    for (const listener of mockListeners.get(event) ?? []) listener({ streamId, ...payload });
  };
  return { stream, streamId, emit, handlers };
}

describe("openBridgeStream", () => {
  it("Should report the end of a stream once, when the stream stops by itself", () => {
    const { emit, handlers } = openStream();
    emit("streamClose");
    emit("streamClose");
    expect(handlers.onClose).toHaveBeenCalledTimes(1);
  });

  it("Should stay silent after the caller closes the stream, and close it in native code", async () => {
    const { stream, streamId, emit, handlers } = openStream();
    stream.close();
    emit("streamError", { code: "suspended", message: "The app moved to the background." });
    emit("streamClose");
    await waitFor(() => expect(native.closeStream).toHaveBeenCalledWith(streamId));

    expect(handlers.onError).not.toHaveBeenCalled();
    expect(handlers.onClose).not.toHaveBeenCalled();
  });
});
