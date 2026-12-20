import ts from "typescript";

export const scopes = [
  "web/src",
  "desktop/src",
  "packages/ui/src",
  "packages/site/app",
  "packages/site/components",
  "packages/site/lib",
  "sdk/react/src",
];
export const nonProduct =
  /\/(?:__tests__|fixtures|test|tests|mocks|drafts|stories|storybook|generated)\/|\.(?:proto|stories|test|spec|gen|generated|d)\.[tj]sx?$/;

export function visit(node, inspect) {
  if (inspect(node) !== false)
    ts.forEachChild(node, child => {
      visit(child, inspect);
    });
}

export function nameOf(fn) {
  if (fn.name) return fn.name.text;
  let parent = fn.parent;
  if (
    ts.isCallExpression(parent) &&
    /^(?:React\.)?(?:memo|forwardRef)$/.test(parent.expression.getText())
  ) {
    parent = parent.parent;
  }
  return ts.isVariableDeclaration(parent) ? parent.name.text : undefined;
}

export function i18nImports(source) {
  const namespaces = new Set();
  const messages = new Set();
  const getters = new Set();
  const runtimes = new Set();
  for (const stmt of source.statements) {
    if (!ts.isImportDeclaration(stmt)) continue;
    const domain = stmt.moduleSpecifier.text;
    const bindings = stmt.importClause?.namedBindings;
    if (!bindings) continue;
    if (domain.startsWith("@compozy/i18n/messages/")) {
      if (ts.isNamespaceImport(bindings)) namespaces.add(bindings.name.text);
      else for (const spec of bindings.elements) messages.add(spec.name.text);
    }
    if (domain === "@compozy/i18n" && ts.isNamespaceImport(bindings))
      runtimes.add(bindings.name.text);
    if (domain === "@compozy/i18n" && ts.isNamedImports(bindings)) {
      for (const spec of bindings.elements) {
        if ((spec.propertyName ?? spec.name).text === "getLocale") getters.add(spec.name.text);
      }
    }
  }
  return {
    isGetter: node =>
      ts.isIdentifier(node)
        ? getters.has(node.text)
        : ts.isPropertyAccessExpression(node) &&
          runtimes.has(node.expression.text) &&
          node.name.text === "getLocale",
    isMessage(node) {
      return ts.isIdentifier(node)
        ? messages.has(node.text)
        : (ts.isPropertyAccessExpression(node) || ts.isElementAccessExpression(node)) &&
            ts.isIdentifier(node.expression) &&
            namespaces.has(node.expression.text);
    },
  };
}

export function hasLocale(arg) {
  return (
    arg && ts.isObjectLiteralExpression(arg) && arg.properties.some(p => p.name?.text === "locale")
  );
}
