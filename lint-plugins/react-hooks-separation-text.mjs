import path from "node:path";

import {
  collectIdentifiers,
  hasExportModifier,
  parseSource,
} from "./react-hooks-separation-ast.mjs";

function relativeImportPath(fromFilePath, toFilePath) {
  const relativePath = path.relative(path.dirname(fromFilePath), toFilePath).replaceAll("\\", "/");
  if (relativePath === ".." || relativePath.startsWith("../")) return relativePath;
  return `./${relativePath}`;
}

export function toImportPath(fromFilePath, toFilePath) {
  return relativeImportPath(fromFilePath, toFilePath).replace(/\.[^.]+$/, "");
}

export function ensureTrailingNewline(text) {
  return text.endsWith("\n") ? text : `${text}\n`;
}

export function removeRanges(sourceText, ranges) {
  const orderedRanges = [...ranges].sort((a, b) => b.start - a.start);
  let nextText = sourceText;

  for (const range of orderedRanges) {
    nextText = `${nextText.slice(0, range.start)}${nextText.slice(range.end)}`;
  }

  return nextText;
}

export function ensureExportedHookStatement(statement, sourceText) {
  if (statement.type === "ExportNamedDeclaration") {
    return sourceText.slice(statement.start, statement.end);
  }
  const declaration =
    statement.type === "ExportDefaultDeclaration" ? statement.declaration : statement;
  return `export ${sourceText.slice(declaration.start, declaration.end)}`;
}

export function buildHookFileContent({
  hookFilePath,
  componentFilePath,
  sourceText,
  importStatements,
  hookStatementText,
  hookDependencyImports,
  localValueImports,
}) {
  const imports = importStatements.map(statement => {
    const specifier = statement.source;
    if (!specifier.value.startsWith("./") && !specifier.value.startsWith("../")) {
      return sourceText.slice(statement.start, statement.end);
    }

    const absolutePath = path.resolve(path.dirname(componentFilePath), specifier.value);
    const relativePath = relativeImportPath(hookFilePath, absolutePath);
    const suffix = specifier.value.endsWith("/") && !relativePath.endsWith("/") ? "/" : "";
    const newSpecifier = JSON.stringify(relativePath + suffix);
    return (
      sourceText.slice(statement.start, specifier.start) +
      newSpecifier +
      sourceText.slice(specifier.end, statement.end)
    );
  });

  const contentParts = [imports, hookDependencyImports, localValueImports]
    .filter(lines => lines.length > 0)
    .map(lines => lines.join("\n"));
  contentParts.push(hookStatementText);
  return ensureTrailingNewline(contentParts.join("\n\n"));
}

function findImportsInsertionPosition(program) {
  let insertionPoint = program.hashbang?.end ?? 0;
  for (const statement of program.body) {
    if (typeof statement.directive === "string" || statement.type === "ImportDeclaration") {
      insertionPoint = statement.end;
      continue;
    }
    break;
  }
  return insertionPoint;
}

export function injectHookImportsAndExports(sourceText, componentFilePath, extractedHooks) {
  if (extractedHooks.length === 0) return sourceText;

  const program = parseSource(componentFilePath, sourceText);
  const { referencedNames } = collectIdentifiers(program);
  const declarationsToInsert = new Set();

  for (const hook of extractedHooks) {
    const hookImportPath = toImportPath(componentFilePath, hook.hookFilePath);
    if (referencedNames.has(hook.name)) {
      declarationsToInsert.add(`import { ${hook.name} } from "${hookImportPath}";`);
    }

    if (hook.isExported) {
      const exportedName =
        hook.statement.type === "ExportDefaultDeclaration" ? `${hook.name} as default` : hook.name;
      declarationsToInsert.add(`export { ${exportedName} } from "${hookImportPath}";`);
    }
  }

  if (declarationsToInsert.size === 0) return sourceText;
  const insertionPoint = findImportsInsertionPosition(program);
  const needsLeadingNewline = insertionPoint > 0 && sourceText[insertionPoint - 1] !== "\n";
  const needsTrailingNewline =
    insertionPoint < sourceText.length && sourceText[insertionPoint] !== "\n";

  const block = `${needsLeadingNewline ? "\n" : ""}${[...declarationsToInsert].join("\n")}${
    needsTrailingNewline ? "\n" : "\n\n"
  }`;

  return `${sourceText.slice(0, insertionPoint)}${block}${sourceText.slice(insertionPoint)}`;
}

export function ensureExportModifiers(sourceText, statements) {
  const unexported = statements.filter(statement => !hasExportModifier(statement));
  const orderedStatements = unexported.sort((left, right) => right.start - left.start);
  let nextSource = sourceText;

  for (const { start } of orderedStatements) {
    nextSource = `${nextSource.slice(0, start)}export ${nextSource.slice(start)}`;
  }
  return nextSource;
}
