// Resolve source symbols without loading third-party declarations or running diagnostics.
import { execFileSync } from "node:child_process";
import { dirname, join, resolve, relative } from "node:path";
import ts from "typescript";

import { nonProduct, scopes, visit } from "../../lint-plugins/locale-source.mjs";

export function project() {
  const paths = execFileSync("git", ["ls-files", "-z", "--", ...scopes], {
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
      const text = ts.sys.readFile(path);
      return text === undefined ? undefined : ts.ScriptSnapshot.fromString(text);
    },
    getDefaultLibFileName: () => "",
    useCaseSensitiveFileNames: () => ts.sys.useCaseSensitiveFileNames,
    resolveModuleNames(names, file) {
      return names.map(name => {
        const path = name.startsWith("@/")
          ? join(file.includes("/packages/site/") ? "packages/site" : "web/src", name.slice(2))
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
    if (value?.flags & ts.SymbolFlags.Alias) value = checker.getAliasedSymbol(value);
    return value;
  }
  // Index references once. A separate language-service search for each helper revisits the entire graph.
  for (const source of sources) {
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
      if (ts.isImportDeclaration(node) || ts.isExportDeclaration(node) || ts.isTypeNode(node))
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
      const list = refs.get(symbol(node));
      if (list)
        list.push(ts.isPropertyAccessExpression(parent) && parent.name === node ? parent : node);
    });
  }
  return { sources, references: name => refs.get(symbol(name)) ?? [] };
}

export const pathOf = node => relative(process.cwd(), node.getSourceFile().fileName);
