import { indirectMessages } from "./locale-messages.mjs";
import { project, pathOf } from "./locale-project.mjs";
import { pathToFileURL } from "node:url";
import ts from "typescript";
import { hasLocale, i18nImports, nameOf, nonProduct, visit } from "./locale-source.mjs";

const hookName = /^use[A-Z0-9]/;

function reactBindings(source) {
  const memos = new Set(["useMemo"]);
  const hooks = new Set();
  const namespaces = new Set();
  let react = false;
  for (const statement of source.statements) {
    if (!ts.isImportDeclaration(statement)) continue;
    const fromReact = statement.moduleSpecifier.text === "react";
    if (fromReact) react = true;
    const bindings = statement.importClause?.namedBindings;
    if (bindings && ts.isNamespaceImport(bindings)) namespaces.add(bindings.name.text);
    if (bindings && ts.isNamedImports(bindings)) {
      for (const spec of bindings.elements) {
        if (hookName.test(spec.propertyName?.text)) hooks.add(spec.name.text);
        if (fromReact && spec.propertyName?.text === "useMemo") memos.add(spec.name.text);
      }
    }
  }
  return { react, memos, hooks, namespaces };
}

function isDirectCall(ref) {
  while (ts.isParenthesizedExpression(ref.parent) || ts.isNonNullExpression(ref.parent))
    ref = ref.parent;
  return ts.isCallExpression(ref.parent) && ref.parent.expression === ref;
}

// A direct call runs the helper's hooks in the caller's hook list. JSX creates a separate component.
function directHookOwner(callee, { hooks, namespaces }, references) {
  if (ts.isIdentifier(callee)) {
    if (!hookName.test(callee.text) && !hooks.has(callee.text)) return;
  } else if (
    !ts.isPropertyAccessExpression(callee) ||
    !hookName.test(callee.name.text) ||
    !ts.isIdentifier(callee.expression) ||
    !(/^[A-Z]/.test(callee.expression.text) || namespaces.has(callee.expression.text))
  )
    return;

  const owner = ts.findAncestor(callee, ts.isFunctionLike);
  if (!owner) return;
  const name = ts.isVariableDeclaration(owner.parent) ? owner.parent.name : owner.name;
  if (
    name &&
    ts.isIdentifier(name) &&
    /^[A-Z]/.test(name.text) &&
    references(name).some(isDirectCall)
  )
    return name.text;
}

// The closest function separates render expressions from callbacks, including JSX event handlers.
function contextOf(node, { react, memos }) {
  let jsx = false;
  for (let p = node.parent; p; p = p.parent) {
    if (ts.isJsxExpression(p)) jsx = true;
    if (!ts.isFunctionLike(p)) continue;
    const parent = p.parent;
    if (ts.isCallExpression(parent) && parent.arguments[0] === p) {
      const callee = parent.expression;
      if (
        memos.has(callee.text) ||
        (ts.isPropertyAccessExpression(callee) && callee.name.text === "useMemo")
      )
        return "render";
    }
    const name = nameOf(p) ?? "";
    if (jsx || ((react || /^use[A-Z]/.test(name)) && /^(?:[A-Z]|use[A-Z])/.test(name)))
      return "render";
    return "callback";
  }
  return "module";
}

export function localeFindings(path, text) {
  if (nonProduct.test(path) || !/\.[jt]sx?$/.test(path)) return [];
  return projectFindings(new Map([[path, text]]));
}

function sourceFindings(source, { omitted, references }, indirect) {
  const path = pathOf(source);
  if (source.parseDiagnostics.length)
    throw new Error(`Cannot parse ${path}: ${source.parseDiagnostics[0].messageText}`);
  const imports = i18nImports(source);
  const react = reactBindings(source);
  if (!react.react) {
    visit(source, node => {
      if (ts.isJsxElement(node) || ts.isJsxFragment(node) || ts.isJsxSelfClosingElement(node))
        react.react = true;
      if (react.react) return false;
    });
  }
  const findings = [];
  visit(source, node => {
    if (!ts.isCallExpression(node)) return;
    const owner = directHookOwner(node.expression, react, references);
    if (owner) {
      const line = source.getLineAndCharacterOfPosition(node.getStart()).line + 1;
      findings.push({ path, line, name: owner, kind: "direct hook helper" });
    }
    const direct = imports.isMessage(node.expression);
    const message = direct || indirect.has(node);
    const helper = omitted.has(node);
    if (!message && !helper && !imports.isGetter(node.expression)) return;
    const context = contextOf(node, react);
    const line = source.getLineAndCharacterOfPosition(node.getStart()).line + 1;
    const name = node.expression.getText();
    if (message && !hasLocale(node.arguments[1]))
      findings.push({ path, line, name, kind: direct ? "missing locale" : "indirect message" });
    if (helper) {
      if (context === "render") findings.push({ path, line, name, kind: "defaulted helper" });
      return;
    }
    if (context === "module") findings.push({ path, line, name, kind: "module scope" });
    if (!message && context === "render")
      findings.push({ path, line, name, kind: "render getter" });
  });
  return findings;
}

export function projectFindings(inputs) {
  const graph = project(inputs, { indexMessages: true });
  const { sources, omitted } = graph;
  const indirect = indirectMessages(graph);
  const related = new Set([...omitted.keys()].map(call => call.getSourceFile()));
  for (const call of indirect) related.add(call.getSourceFile());
  return sources
    .filter(source => related.has(source) || /@compozy\/i18n|\buse[A-Z0-9]/.test(source.text))
    .flatMap(source => sourceFindings(source, graph, indirect));
}

function report() {
  const findings = projectFindings();
  const guidance = {
    "defaulted helper": "Pass the render locale to this helper.",
    "direct hook helper":
      "Render this function as JSX or move the hook to the caller and pass its result.",
    "indirect message": "Pass { locale } as the second argument to the message function.",
    "missing locale": "Pass { locale } as the second argument.",
    "module scope": "Move the lookup into a function that receives the locale.",
    "render getter": "Read useLocale() at the top of the component or hook.",
  };
  for (const { path, line, name, kind } of findings)
    console.error(`${path}:${line} ${name}: ${guidance[kind]}`);
  console.log(`Locale dependencies: ${findings.length} findings.`);
  if (findings.length) process.exitCode = 1;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) report();
