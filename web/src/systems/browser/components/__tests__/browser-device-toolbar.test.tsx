import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { BrowserDeviceToolbar } from "../browser-device-toolbar";
import { browserCanvasSize, browserPoint } from "../../lib/browser-input";

const viewport = { mode: "freeform", width: 640, height: 320 };
function toolbar(readOnly = false) {
  const onResize = vi.fn();
  render(
    <BrowserDeviceToolbar
      viewport={viewport}
      readOnly={readOnly}
      onResize={onResize}
      onClose={vi.fn()}
    />
  );
  return onResize;
}
describe("BrowserDeviceToolbar", () => {
  it("uses daemon preset ids and resets to fill", async () => {
    const onResize = toolbar();
    expect(screen.getAllByRole("option")).toHaveLength(19);
    await userEvent.selectOptions(screen.getByLabelText("Device"), "iphone-14-pro-max");
    expect(onResize).toHaveBeenCalledWith({
      mode: "preset",
      preset_id: "iphone-14-pro-max",
      width: 430,
      height: 932,
    });
    await userEvent.click(screen.getByRole("button", { name: "Fill" }));
    expect(onResize).toHaveBeenLastCalledWith({ ...viewport, mode: "fill" });
  });
  it("keeps an invalid size local and discards it on Escape", () => {
    const onResize = toolbar();
    const width = screen.getByLabelText("Viewport width");
    fireEvent.change(width, { target: { value: "4097" } });
    fireEvent.blur(width);
    expect(screen.getByRole("alert")).toHaveTextContent("4,096");
    expect(onResize).not.toHaveBeenCalled();
    fireEvent.keyDown(width, { key: "Escape" });
    expect(width).toHaveValue(640);
  });
  it("preserves the aspect ratio and swaps dimensions on rotation", async () => {
    const onResize = toolbar();
    await userEvent.click(screen.getByRole("button", { name: "Lock aspect ratio" }));
    const height = screen.getByLabelText("Viewport height");
    fireEvent.change(height, { target: { value: "400" } });
    fireEvent.blur(height);
    expect(onResize).toHaveBeenCalledWith({ mode: "freeform", width: 800, height: 400 });
    await userEvent.click(screen.getByRole("button", { name: "Rotate" }));
    expect(onResize).toHaveBeenLastCalledWith({ mode: "freeform", width: 320, height: 640 });
  });
  it("resizes from the keyboard and blocks viewer changes", () => {
    const onResize = toolbar();
    fireEvent.keyDown(screen.getByLabelText("Resize width"), { key: "ArrowRight" });
    expect(onResize).toHaveBeenCalledWith({ ...viewport, width: 641 });
  });
  it("disables the viewer controls", () => {
    toolbar(true);
    expect(screen.getByLabelText("Device")).toBeDisabled();
    expect(screen.getByLabelText("Resize height")).toBeDisabled();
    expect(screen.getByLabelText("Rotate")).toBeDisabled();
  });
  it.each([1, 2, 3])("keeps the frame centered at DPR %i without stretching either axis", dpr => {
    const wide = browserCanvasSize({ width: 900, height: 320 }, viewport, dpr);
    expect(wide.frame).toEqual({ left: 130, top: 0, width: 640, height: 320 });
    expect(wide.width).toBe(640 * dpr);
    expect(wide.height).toBe(320 * dpr);
    const tall = browserCanvasSize({ width: 320.5, height: 480 }, viewport, dpr);
    expect(tall.frame).toEqual({ left: 0, top: 159.875, width: 320.5, height: 160.25 });
    expect(tall.width).toBe(Math.round(320.5 * dpr));
    expect(tall.height).toBe(Math.round(160.25 * dpr));
  });

  it("translates scaled coordinates and clamps input to the viewport", () => {
    const canvas = document.createElement("canvas");
    vi.spyOn(canvas, "getBoundingClientRect").mockReturnValue(new DOMRect(50, 30, 320, 160));
    expect(browserPoint(canvas, { clientX: 210, clientY: 110 }, viewport)).toEqual({
      x: 320,
      y: 160,
    });
    expect(browserPoint(canvas, { clientX: 30, clientY: 201 }, viewport)).toEqual({ x: 0, y: 319 });
  });
});
