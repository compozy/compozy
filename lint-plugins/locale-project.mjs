// Resolve source symbols without loading third-party declarations or running diagnostics.
import { execFileSync } from "node:child_process";
import { dirname, join, resolve, relative } from "node:path";
import ts from "typescript";

import { i18nImports, nonProduct, scopes, visit } from "./locale-source.mjs";

// The folder that "@/" means in each application.
function sourceRoot(file) {
  if (file.includes("/packages/site/")) return "packages/site";
  return file.includes("/mobile/src/") ? "mobile/src" : "web/src";
}

export function project(inputs, { indexMessages = false } = {}) {
  const paths = inputs
    ? [...inputs.keys()]
    : execFileSync("git", ["ls-files", "-z", "--", ...scopes], {
        encoding: "utf8",
        maxBuffer: 16 * 1024 * 1024,
      })
        .split("\0")
        .filter(file => /\.[tj]sx?$/.test(file) && !nonProduct.test(file));
  const files = new Set(paths.map(path => resolve(path)));
  const host = {
    ...ts.sys,
    getCompilationSettings: () => ({
      allowJs: true,
      noLib: true,
      types: [],
      jsx: ts.JsxEmit.Preserve,
      target: ts.ScriptTarget.Latest,
      module: ts.ModuleKind.ESNext,
      moduleResolution: ts.ModuleResolutionKind.Bundler,
    }),
    getScriptFileNames: () => [...files],
    getScriptVersion: () => "0",
    getScriptSnapshot(path) {
      const text = inputs ? inputs.get(relative(process.cwd(), path)) : ts.sys.readFile(path);
      return text === undefined ? undefined : ts.ScriptSnapshot.fromString(text);
    },
    getDefaultLibFileName: () => "",
    useCaseSensitiveFileNames: () => ts.sys.useCaseSensitiveFileNames,
    resolveModuleNames(names, file) {
      return names.map(name => {
        const path = name.startsWith("@/")
          ? join(sourceRoot(file), name.slice(2))
          : name === "@compozy/ui"
            ? "packages/ui/src/index"
            : name.startsWith(".")
              ? join(dirname(file), name)
              : undefined;
        if (!path) return;
        const base = resolve(path).replace(/\.[jt]sx?$/, "");
        for (const suffix of [".ts", ".tsx", "/index.ts", "/index.tsx", ".js", ".jsx"]) {
          if (files.has(base + suffix)) return { resolvedFileName: base + suffix };
        }
      });
    },
  };
  const service = ts.createLanguageService(host);
  const program = service.getProgram();
  const checker = program.getTypeChecker();
  const sources = [...files].map(file => program.getSourceFile(file));
  const refs = new Map();
  function symbol(node) {
    let value = ts.isShorthandPropertyAssignment(node.parent)
      ? checker.getShorthandAssignmentValueSymbol(node.parent)
      : checker.getSymbolAtLocation(node);
    if (value?.flags & ts.SymbolFlags.Alias) {
      const target = checker.getAliasedSymbol(value);
      // External modules have no declarations in this project. Keep their import symbols distinct.
      if (target.declarations?.length) value = target;
    }
    return value;
  }
  // Index references once. A separate language-service search for each helper revisits the entire graph.
  const defaults = new Map();
  for (const source of sources) {
    const imports = i18nImports(source);
    visit(source, fn => {
      if (!ts.isFunctionLike(fn) || !fn.body) return;
      const last = fn.parameters.at(-1);
      if (
        last?.name.text !== "locale" ||
        !last.initializer ||
        !ts.isCallExpression(last.initializer) ||
        !imports.isGetter(last.initializer.expression)
      )
        return;
      const name = ts.isVariableDeclaration(fn.parent) ? fn.parent.name : fn.name;
      if (!name || !ts.isIdentifier(name)) return;
      const key = symbol(name);
      if (key) {
        refs.set(key, []);
        defaults.set(key, fn.parameters.length - 1);
      }
    });
    for (const stmt of source.statements) {
      if (ts.isImportDeclaration(stmt) || ts.isExportDeclaration(stmt)) continue;
      const declarations = ts.isVariableStatement(stmt)
        ? stmt.declarationList.declarations
        : [stmt];
      for (const decl of declarations) {
        if (decl.name && ts.isIdentifier(decl.name)) {
          const key = symbol(decl.name);
          if (key) refs.set(key, []);
        }
      }
    }
  }
  for (const source of sources) {
    visit(source, node => {
      if (
        ts.isImportDeclaration(node) ||
        ts.isExportDeclaration(node) ||
        (!indexMessages && ts.isTypeNode(node))
      )
        return false;
      if (!ts.isIdentifier(node)) return;
      const parent = node.parent;
      if (
        parent.name === node &&
        !ts.isShorthandPropertyAssignment(parent) &&
        !ts.isPropertyAccessExpression(parent)
      )
        return;
      if (
        ts.isPropertyAccessExpression(parent) &&
        parent.name === node &&
        !ts.isIdentifier(parent.expression)
      )
        return;
      const key = symbol(node);
      if (
        indexMessages &&
        key &&
        !refs.has(key) &&
        (parent.name !== node || ts.isShorthandPropertyAssignment(parent))
      )
        refs.set(key, []);
      const list = refs.get(key);
      if (list)
        list.push(ts.isPropertyAccessExpression(parent) && parent.name === node ? parent : node);
    });
  }
  const omitted = new Map();
  for (const [key, index] of defaults) {
    for (const ref of refs.get(key)) {
      const call = ref.parent;
      if (
        !ts.isCallExpression(call) ||
        call.expression !== ref ||
        call.arguments.some(ts.isSpreadElement)
      )
        continue;
      const argument = call.arguments[index];
      if (!argument || (ts.isIdentifier(argument) && argument.text === "undefined"))
        omitted.set(call, index);
    }
  }
  return { sources, omitted, symbol, references: name => refs.get(symbol(name)) ?? [] };
}

export const pathOf = node => relative(process.cwd(), node.getSourceFile().fileName);
