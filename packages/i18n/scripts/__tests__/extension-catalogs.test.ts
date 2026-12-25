import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { expect, it } from "vitest";

import { validateExtensionCatalogs } from "../extension-catalogs.ts";

it("Should validate each extension's own languages, keys and interpolation inputs", () => {
  const root = mkdtempSync(join(tmpdir(), "compozy-extensions-"));
  try {
    for (const name of ["first", "second"]) {
      const path = join(root, name, "messages", "panel");
      mkdirSync(path, { recursive: true });
      writeFileSync(join(path, "en.json"), '{"panel_name":"Name: {name}"}');
      writeFileSync(join(path, "pt-BR.json"), '{"panel_name":"Nome: {name}"}');
    }
    expect(validateExtensionCatalogs(root)).toBe(2);
    const target = join(root, "second", "messages", "panel", "pt-BR.json");
    writeFileSync(target, '{"panel_name":"Nome"}');
    expect(() => validateExtensionCatalogs(root)).toThrow("second");
    writeFileSync(target, '{"panel_title":"Nome: {name}"}');
    expect(() => validateExtensionCatalogs(root)).toThrow("second");
    writeFileSync(target, '{"panel_name":"O daemon de {name}"}');
    expect(() => validateExtensionCatalogs(root)).toThrow(/second: panel_name \(pt-BR\)/);
    rmSync(target);
    expect(() => validateExtensionCatalogs(root)).toThrow("pt-BR.json");
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});
