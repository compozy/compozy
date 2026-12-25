import ts from "typescript";

export const scopes = [
  "web/src",
  "desktop/src",
  "mobile/src",
  "packages/ui/src",
  "packages/site/app",
  "packages/site/components",
  "packages/site/lib",
  "sdk/react/src",
];
const sharedNonProduct =
  /\/(?:__tests__|fixtures|test|tests|mocks|drafts|stories|storybook|generated)\/|\.(?:proto|stories|test|spec|gen|generated|d)\.[tj]sx?$/;
// The phone keeps sample data beside the real data source, and its gallery in one folder.
const mobileNonProduct =
  /^mobile\/src\/(?:gallery\/|(?:.+\/)?(?:fixture-[\w-]+|(?:[\w-]+-)?fixtures|story-[\w-]+)\.tsx?$)/;
export const nonProduct = new RegExp(`${sharedNonProduct.source}|${mobileNonProduct.source}`);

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

// The value of a constant from the closest scope that declares the name.
function constantValue(node) {
  for (let scope = node.parent; scope; scope = scope.parent) {
    if (
      ts.isFunctionLike(scope) &&
      scope.parameters.some(p =>
        p.name
          .getText()
          .split(/[^\w$]+/)
          .includes(node.text)
      )
    )
      return;
    for (const stmt of scope.statements ?? []) {
      if (!ts.isVariableStatement(stmt)) continue;
      const { declarations, flags } = stmt.declarationList;
      const found = declarations.find(decl =>
        decl.name
          .getText()
          .split(/[^\w$]+/)
          .includes(node.text)
      );
      if (!found) continue;
      return flags & ts.NodeFlags.Const && ts.isIdentifier(found.name)
        ? found.initializer
        : undefined;
    }
  }
}

export function hasLocale(arg) {
  const value = arg && ts.isIdentifier(arg) ? constantValue(arg) : arg;
  return (
    value &&
    ts.isObjectLiteralExpression(value) &&
    value.properties.some(p => p.name?.text === "locale")
  );
}
