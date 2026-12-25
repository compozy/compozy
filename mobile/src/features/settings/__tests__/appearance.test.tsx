import { fireEvent, render, screen } from "@testing-library/react-native";
import { Uniwind } from "uniwind";

import type { CompozyDataSource } from "@/data/data-source";
import { DataSourceProvider } from "@/data/data-source-context";
import { createFixtureDataSource } from "@/data/fixture-data-source";
import { createMemoryStore } from "@/data/key-value-store";

import { applySavedAppearance, useAppearance } from "../appearance";
import { AppearanceRow } from "../appearance-row";

jest.mock("@/lib/haptics", () => ({ haptic: jest.fn() }));

const setTheme = jest.mocked(Uniwind.setTheme);

function Row() {
  const { mode, change } = useAppearance();
  return <AppearanceRow mode={mode} onChange={change} />;
}

const renderRow = (source: CompozyDataSource) =>
  render(
    <DataSourceProvider value={source}>
      <Row />
    </DataSourceProvider>
  );

const option = (name: string) => screen.getByRole("radio", { name });

beforeEach(() => setTheme.mockClear());

describe("appearance", () => {
  it("Should change the theme at once and use it again at the next launch", async () => {
    const source = createFixtureDataSource({ latencyMs: 0 });
    await renderRow(source);
    expect(option("System")).toBeChecked();

    await fireEvent.press(option("Dark"));
    expect(option("Dark")).toBeChecked();
    expect(setTheme).toHaveBeenLastCalledWith("dark");

    setTheme.mockClear();
    applySavedAppearance(source.preferences);
    expect(setTheme).toHaveBeenCalledWith("dark");
  });

  it("Should follow the phone when the saved value is unknown", () => {
    const preferences = createMemoryStore();
    preferences.set("appearance", "sepia");
    applySavedAppearance(preferences);
    expect(setTheme).not.toHaveBeenCalled();
  });
});
