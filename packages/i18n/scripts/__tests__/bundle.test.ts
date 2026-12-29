import { gzipSync } from "node:zlib";
import { describe, expect, it } from "vitest";
import { compareShellBudget, measureShell } from "../bundle.ts";

function chunk(name: string, module: string, imports: string[] = []) {
  return { fileName: name, code: name, isEntry: name === "entry", imports, moduleIds: [module] };
}

const bundle = [
  chunk("entry", "/web/src/main.tsx", ["shared"]),
  chunk("route", "/web/src/routes/_app.tsx?tsr-split=component", ["shared", "view"]),
  chunk("shared", "/web/src/shared.ts", ["entry"]),
  chunk("view", "/web/src/view.tsx"),
  chunk("editor", "/node_modules/@tiptap/react/index.js"),
];

describe("Web shell bundle", () => {
  it("Should reject mock modules even in a lazy feature", () => {
    const chunks = [...bundle, chunk("computer", "/web/src/systems/computers/mocks/fixture.ts")];
    expect(() => measureShell(chunks, () => [])).toThrow(/mock module/);
  });

  it("Should count the entry and split route closures once and omit lazy features", () => {
    const { startup, shell, metrics } = measureShell(bundle, () => []);
    expect(startup).toEqual(new Set(["entry", "shared"]));
    expect(shell).toEqual(new Set(["entry", "shared", "route", "view"]));
    expect(metrics.shellFiles).toBe(4);
    expect(metrics.shellBytes).toBe(Buffer.byteLength("entrysharedrouteview"));
    expect(metrics.shellGzipBytes).toBe(
      [...shell].reduce((total, name) => total + gzipSync(name, { level: 1 }).length, 0)
    );
    expect(() => measureShell([bundle[0]!], () => [])).toThrow(/_app/);
  });

  it.each(["@tiptap/react", "@xterm/xterm", "prosemirror-model", "marked"])(
    "Should reject %s only on a shell path",
    name => {
      const feature = chunk("view", "/node_modules/" + name + "/index.js");
      expect(() => measureShell([...bundle.slice(0, 3), feature], () => [])).toThrow(
        /only when a feature/
      );
    }
  );

  it("Should keep the map out of the shell and each map style in its own chunk", () => {
    const fleet = "/web/src/systems/fleet/";
    const inShell = (module: string) => [...bundle.slice(0, 3), chunk("view", fleet + module)];
    expect(() => measureShell(inShell("stage/fleet-stage.tsx"), () => [])).toThrow(
      /only when a feature/
    );
    expect(() => measureShell(inShell("skeleton.ts"), () => [])).not.toThrow();

    const lazy = [
      chunk("map", fleet + "stage/fleet-stage.tsx"),
      chunk("city", fleet + "city/style.ts"),
      chunk("islands", fleet + "islands/style.ts"),
    ];
    expect(() => measureShell([...bundle, ...lazy], () => [])).not.toThrow();
    const joined = {
      ...chunk("styles", fleet + "city/style.ts"),
      moduleIds: [fleet + "city/style.ts", fleet + "islands/style.ts"],
    };
    expect(() => measureShell([...bundle, joined], () => [])).toThrow(/city and islands/);
  });

  it("Should keep the drawings of the agent looks out of the shell", () => {
    const looks = "/packages/ui/src/agent-looks/";
    const inShell = (module: string) => [...bundle.slice(0, 3), chunk("view", looks + module)];
    for (const drawing of ["library/robots/classic.tsx", "bodies/figure.tsx"])
      expect(() => measureShell(inShell(drawing), () => [])).toThrow(/only when a feature/);
    expect(() => measureShell(inShell("entries.ts"), () => [])).not.toThrow();
    const lazy = chunk("heads", looks + "library/robots/classic.tsx");
    expect(() => measureShell([...bundle, lazy], () => [])).not.toThrow();
  });

  it("Should reject dynamic imports of a whole system even in lazy code", () => {
    const modules = [...bundle, chunk("feature", "/web/src/systems/loops/index.ts")];
    expect(() => measureShell(modules, () => ["dialog.tsx"])).toThrow(/dialog.tsx/);
    expect(() => measureShell(modules, () => [])).not.toThrow();
  });

  it("Should fail an increase above three percent or 40 KB, and an absent measurement", () => {
    expect(() => compareShellBudget(100, 103)).not.toThrow();
    expect(() => compareShellBudget(100, 104)).toThrow(/3%/);
    const large = 4_000_000;
    expect(() => compareShellBudget(large, large + 40 * 1024)).not.toThrow();
    expect(() => compareShellBudget(large, large + 40 * 1024 + 1)).toThrow(/40 KB/);
    expect(() => compareShellBudget(0, 103)).toThrow(/both/);
  });
});
