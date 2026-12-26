import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { afterEach, describe, expect, it } from "vitest";

import { baseLocale, locales } from "../../src/locales.ts";
import { byLocale, readDomain } from "../catalog.ts";
import { partitionMessages } from "../shell-catalogs.ts";
import { generate } from "../generate.ts";
import { wordingProblems } from "../terms.ts";

const roots: string[] = [];
afterEach(() => {
  for (const root of roots.splice(0)) rmSync(root, { recursive: true, force: true });
});

function fixture() {
  const root = mkdtempSync(join(tmpdir(), "compozy-i18n-"));
  roots.push(root);
  const messages = join(root, "messages");
  const out = join(root, "generated");
  function write(domain: string, text: string) {
    mkdirSync(join(messages, domain), { recursive: true });
    const data = JSON.stringify({ [domain + "_label"]: text });
    for (const language of locales) {
      writeFileSync(join(messages, domain, language + ".json"), data);
    }
  }
  write("first", "Count: {count}");
  write("second", "Save");
  return { out, messages, write, run: () => generate(messages, out) };
}

describe("Paraglide domain generation", () => {
  it("Should give the shell only shared messages and keep both languages callable", async () => {
    const { messages, out, run } = fixture();
    for (const locale of locales) {
      writeFileSync(
        join(messages, "first", locale + ".json"),
        JSON.stringify({
          first_shell: locale === baseLocale ? "Open {name}" : "Abrir {name}",
          first_detail: locale === baseLocale ? "Full details" : "Detalhes completos",
        })
      );
    }
    await run();
    const code = readFileSync(join(out, "first.js"), "utf8");
    const split = partitionMessages("first", code, new Set(["first_shell"]));
    expect(split).not.toBeNull();
    if (!split) throw new Error("Missing shell partition.");
    expect(split.shared).not.toContain("first_detail");
    expect(split.feature).not.toContain("function first_shell");
    const core = join(out, "first_core.js");
    // The fixture lives outside the workspace. Both calls select an explicit locale.
    const runtime = "./locale.js";
    writeFileSync(join(out, "locale.js"), 'export const getLocale = () => "en";');
    writeFileSync(core, split.shared.replace("@compozy/i18n", runtime));
    const path = join(out, "first.js");
    writeFileSync(
      path,
      split.feature.replace(split.id, "./first_core.js").replace("@compozy/i18n", runtime)
    );
    const module = await import(/* @vite-ignore */ path);
    expect(module.first_shell({ name: "Alpha" }, { locale: "en" })).toBe("Open Alpha");
    expect(module.first_shell({ name: "Alpha" }, { locale: "pt-BR" })).toBe("Abrir Alpha");
    expect(module.first_detail({}, { locale: "pt-BR" })).toBe("Detalhes completos");
  });

  it.each([
    ["empty translations", '{"first_label": " "}'],
    ["missing messages", '{"first_other": "Valor"}'],
    ["missing inputs", '{"first_label": "Valor"}'],
    ["renamed inputs", '{"first_label": "{total}"}'],
    ["invalid inputs", '{"first_label": "{count} {{total}}"}'],
    ["duplicate keys", '{"first_label": "{count}", "first_label": "{count}"}'],
    ["nested objects", '{"first_label": {"text":"{count}"}}'],
  ])("Should reject %s", (_, source) => {
    expect(() =>
      readDomain(
        "first",
        byLocale(locale => (locale === baseLocale ? '{"first_label":"{count}"}' : source))
      )
    ).toThrow();
  });

  it("Should allow repeated inputs in a different order", () => {
    expect(
      readDomain(
        "first",
        byLocale(locale =>
          locale === baseLocale
            ? '{"first_label":"{one} {two}"}'
            : '{"first_label":"{two} {one} {one}"}'
        )
      )[0]?.names
    ).toEqual(["one", "two"]);
  });

  it("Should reuse a complete domain, repair missing or corrupt output and prune a removed domain", async () => {
    const { out, messages, write, run } = fixture();
    const cold = await run();
    expect(cold.compiled).toEqual(["first", "second"]);
    expect(cold.compiledBytes).toBeGreaterThan(0);
    const warm = await generate(messages, cold.out);
    expect(warm.compiled).toEqual([]);
    expect(warm.catalogBytes).toBe(cold.catalogBytes);
    expect(warm.phases).toMatchObject({ importMs: 0, compileMs: 0, writeMs: 0 });
    expect(warm.compiledBytes).toBe(0);
    write("second", "Change");
    expect((await run()).compiled).toEqual(["second"]);
    rmSync(join(out, "first.d.ts"));
    expect((await run()).compiled).toEqual(["first"]);
    writeFileSync(join(out, "second.js"), "invalid");
    expect((await run()).compiled).toEqual(["second"]);
    rmSync(join(messages, "first"), { recursive: true });
    expect((await run()).domains).toBe(1);
    expect(existsSync(join(out, "first.js"))).toBe(false);
  });

  it("Should preserve the previous catalog when a later domain is invalid", async () => {
    const { out, messages, write, run } = fixture();
    await run();
    const first = join(out, "first.js");
    const original = readFileSync(first, "utf8");
    write("first", "Changed");
    writeFileSync(join(messages, "second", "pt-BR.json"), "{}");
    await expect(run()).rejects.toThrow("second");
    expect(readFileSync(first, "utf8")).toBe(original);
  });

  it("Should report each wrong term in one run before it publishes a domain", async () => {
    const { out, messages, write, run } = fixture();
    await run();
    const original = readFileSync(join(out, "first.js"), "utf8");
    write("first", "Stop the session");
    writeFileSync(join(messages, "first", "pt-BR.json"), '{"first_label":"Interromper a sessão"}');
    write("second", "Goal");
    writeFileSync(join(messages, "second", "pt-BR.json"), '{"second_label":"Objetivo"}');
    await expect(run()).rejects.toThrow(/first_label[\s\S]*second_label/);
    expect(readFileSync(join(out, "first.js"), "utf8")).toBe(original);
  });

  it("Should validate native catalogs without exposing browser modules", async () => {
    const { messages, out, write, run } = fixture();
    write("native_panel", "Count: {count}");
    const cold = await run();
    expect(cold.nativeDomains).toEqual(["native_panel"]);
    expect(cold.compiled).toEqual(["first", "second"]);
    expect(existsSync(join(out, "native_panel.js"))).toBe(false);
    expect(existsSync(join(out, "native_panel.d.ts"))).toBe(false);
    writeFileSync(join(messages, "native_panel", "pt-BR.json"), '{"native_panel_label":"Total"}');
    await expect(run()).rejects.toThrow("native_panel_label");
  });
});

describe("Message wording", () => {
  function problems(key: string, english: string, translation: string) {
    const messages = byLocale(locale => (locale === baseLocale ? english : translation));
    return wordingProblems([{ key, messages }]);
  }

  it.each([
    ["a word that names a different concept", "Stop the turn", "Interromper o turno"],
    ["a different name for a state", "Needs you", "Requer atenção"],
    ["an internal word", "Open the project", "Abrir o workspace"],
    ["an internal word in English", "Open the workspace", "Abrir o projeto"],
    ["the wrong gender", "Remove the worktree", "Remover o worktree"],
    ["a space before a punctuation mark", "Ready.", "Pronto ."],
  ])("Should report %s", (_, english, translation) => {
    expect(problems("panel_label", english, translation)).toEqual([
      expect.stringContaining("panel_label"),
    ]);
  });

  it.each([
    ["the terms of the list", "Stop the Goal", "Parar a meta"],
    ["a word that belongs to a second concept", "Interrupt or stop", "Interromper ou parar"],
    ["the name of an input", "Open {workspace}", "Abrir {workspace}"],
    ["a word that contains an avoided word", "Steer", "Redirecionar"],
  ])("Should accept %s", (_, english, translation) => {
    expect(problems("panel_label", english, translation)).toEqual([]);
  });

  it("Should accept an avoided word only in a listed key", () => {
    const text = ["Workspace root", "Raiz do projeto"] as const;
    expect(problems("session_status_workspace_root", ...text)).toEqual([]);
    expect(problems("session_status_workspace_label", ...text)).toHaveLength(1);
  });
});
