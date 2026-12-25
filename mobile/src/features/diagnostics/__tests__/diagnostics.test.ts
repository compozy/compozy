import * as Clipboard from "expo-clipboard";
import { Alert } from "react-native";

import { createMemoryStore } from "@/data/key-value-store";

import { copyDiagnostics } from "../copy-diagnostics";
import { diagnosticsText, recordError } from "../last-error";

const setString = jest.mocked(Clipboard.setStringAsync);

describe("diagnostics for support", () => {
  afterEach(() => {
    jest.restoreAllMocks();
    setString.mockClear();
  });

  it("Should name the last error without the text that it quotes", () => {
    const store = createMemoryStore();
    const quote = 'Unexpected token in "Pay the invoice\nat the bank"';

    recordError(store, "screen", new SyntaxError(quote));

    expect(diagnosticsText(store)).toContain("Part: screen\nSyntaxError\nat ");
    expect(diagnosticsText(store)).not.toMatch(/invoice|bank/);
  });

  it("Should copy the text, and say so when the phone refuses it", async () => {
    const alert = jest.spyOn(Alert, "alert").mockImplementation(() => undefined);
    const store = createMemoryStore();
    recordError(store, "app", new TypeError("undefined is not a function"));

    await copyDiagnostics(store);
    expect(setString).toHaveBeenLastCalledWith(diagnosticsText(store));
    expect(setString.mock.lastCall?.[0]).toContain("TypeError: undefined is not a function");
    expect(alert).toHaveBeenLastCalledWith("Diagnostics copied", expect.any(String));

    setString.mockResolvedValueOnce(false);
    await copyDiagnostics(store);
    expect(alert).toHaveBeenLastCalledWith("Can't copy the diagnostics", expect.any(String));
  });
});
