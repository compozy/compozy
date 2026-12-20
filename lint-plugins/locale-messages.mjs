// Follow message values, including values widened to () => string by an explicit annotation.
// Each path identifies a callable slot in a container. Reading a slot consumes its key.
import ts from "typescript";

const anyKey = null;
// Property keys are strings. A Map value is read through get(), never through a property.
const mapValue = -1;
const matches = (slot, key) => slot === anyKey || key === anyKey || slot === key;

function literal(node) {
  return node && (ts.isStringLiteralLike(node) || ts.isNumericLiteral(node)) ? node.text : anyKey;
}

function property(node) {
  return ts.isComputedPropertyName(node) ? literal(node.expression) : node.text;
}

function functionOf(node) {
  for (let p = node.parent; p; p = p.parent) if (ts.isFunctionLike(p)) return p;
}

function messageImports(source, bind) {
  for (const stmt of source.statements) {
    if (
      !ts.isImportDeclaration(stmt) ||
      !stmt.moduleSpecifier.text.startsWith("@compozy/i18n/messages/")
    )
      continue;
    const bindings = stmt.importClause?.namedBindings;
    if (!bindings) continue;
    if (ts.isNamespaceImport(bindings)) bind(bindings.name, [anyKey]);
    else for (const spec of bindings.elements) bind(spec.name, []);
  }
}

export function indirectMessages({ sources, references, symbol }) {
  const calls = new Set();
  const queue = [];
  const seen = new Map();
  function follow(node, path) {
    // A recursive assignment such as tree = { child: tree } can grow paths indefinitely.
    if (!node || path.length > 16) return;
    const key = JSON.stringify(path);
    let paths = seen.get(node);
    if (!paths) seen.set(node, (paths = new Set()));
    if (paths.has(key)) return;
    paths.add(key);
    queue.push({ node, path });
  }

  function bind(name, path) {
    if (!name) return;
    if (ts.isIdentifier(name)) {
      for (const ref of references(name)) follow(ref, path);
      return;
    }
    if (ts.isPropertyAccessExpression(name))
      return bind(name.expression, [name.name.text, ...path]);
    if (ts.isElementAccessExpression(name))
      return bind(name.expression, [literal(name.argumentExpression), ...path]);
    if (!path.length || !ts.isBindingPattern(name)) return;
    const [slot, ...rest] = path;
    name.elements.forEach((item, index) => {
      if (!ts.isBindingElement(item)) return;
      const key = ts.isArrayBindingPattern(name)
        ? String(index)
        : property(item.propertyName ?? item.name);
      if (item.dotDotDotToken) bind(item.name, path);
      else if (matches(slot, key)) bind(item.name, rest);
    });
  }

  function returned(fn, path) {
    if (!fn) return;
    const name = ts.isVariableDeclaration(fn.parent) ? fn.parent.name : fn.name;
    if (!name || !ts.isIdentifier(name)) return;
    for (const ref of references(name)) {
      if (ts.isCallExpression(ref.parent) && ref.parent.expression === ref)
        follow(ref.parent, path);
    }
  }

  function argument(call, node, path) {
    const index = call.arguments.indexOf(node);
    const callee = call.expression;
    if (ts.isPropertyAccessExpression(callee)) {
      if (callee.name.text === "set" && index === 1) bind(callee.expression, [mapValue, ...path]);
      if (callee.expression.text === "Object" && index === 0 && path.length) {
        if (callee.name.text === "values") follow(call, [anyKey, ...path.slice(1)]);
        if (callee.name.text === "entries") follow(call, [anyKey, "1", ...path.slice(1)]);
      }
    }
    const declaration = symbol(
      ts.isPropertyAccessExpression(callee) ? callee.name : callee
    )?.valueDeclaration;
    const fn =
      declaration && ts.isVariableDeclaration(declaration) ? declaration.initializer : declaration;
    if (fn && ts.isFunctionLike(fn)) bind(fn.parameters[index]?.name, path);
  }

  function collection(call, method, path) {
    const [slot, ...rest] = path;
    if (method === "get" && slot === mapValue) {
      follow(call, rest);
      return;
    }
    if (method === "at") {
      if (matches(slot, literal(call.arguments[0]))) follow(call, rest);
      return;
    }
    if (!["map", "flatMap", "filter", "forEach", "find", "some", "every"].includes(method)) return;
    const callback = call.arguments[0];
    if (callback && ts.isFunctionLike(callback)) bind(callback.parameters[0]?.name, rest);
    if (method === "find") follow(call, rest);
    if (method === "filter") follow(call, [anyKey, ...rest]);
  }

  function step(node, path) {
    const p = node.parent;
    if (!p) return;
    const [slot, ...rest] = path;
    if (ts.isCallExpression(p)) {
      if (p.expression !== node) argument(p, node, path);
      else if (!path.length) calls.add(p);
    } else if (
      ts.isVariableDeclaration(p) ||
      ts.isParameter(p) ||
      ts.isTypeAliasDeclaration(p) ||
      ts.isInterfaceDeclaration(p)
    ) {
      bind(p.name, path);
    } else if (ts.isBindingElement(p) && p.initializer === node) {
      bind(p.name, path);
    } else if (
      ts.isPropertyAssignment(p) ||
      ts.isShorthandPropertyAssignment(p) ||
      ts.isPropertySignature(p)
    ) {
      follow(p.parent, [property(p.name), ...path]);
    } else if (ts.isArrayLiteralExpression(p) || ts.isTupleTypeNode(p)) {
      follow(p, [String(p.elements.indexOf(node)), ...path]);
    } else if (ts.isArrayTypeNode(p)) {
      follow(p, [anyKey, ...path]);
    } else if (ts.isElementAccessExpression(p) && p.expression === node && path.length) {
      if (matches(slot, literal(p.argumentExpression))) follow(p, rest);
    } else if (ts.isPropertyAccessExpression(p) && p.expression === node && path.length) {
      if (matches(slot, p.name.text)) follow(p, rest);
      if (ts.isCallExpression(p.parent) && p.parent.expression === p)
        collection(p.parent, p.name.text, path);
    } else if (ts.isQualifiedName(p) && p.left === node && path.length) {
      if (matches(slot, p.right.text)) follow(p, rest);
    } else if (ts.isIndexedAccessTypeNode(p) && p.objectType === node && path.length) {
      if (matches(slot, literal(p.indexType.literal))) follow(p, rest);
    } else if (ts.isTypeReferenceNode(p)) {
      if (node === p.typeName) follow(p, path);
      else if (["Map", "ReadonlyMap"].includes(p.typeName.text) && p.typeArguments[1] === node)
        follow(p, [mapValue, ...path]);
      else if (
        ["Record", "Array", "ReadonlyArray"].includes(p.typeName.text) &&
        p.typeArguments.at(-1) === node
      )
        follow(p, [anyKey, ...path]);
      else if (p.typeName.text === "Readonly") follow(p, path);
    } else if (ts.isNewExpression(p) && p.expression.text === "Map" && path[1] === "1") {
      follow(p, [mapValue, ...path.slice(2)]);
    } else if (ts.isForOfStatement(p) && p.expression === node && path.length) {
      if (ts.isVariableDeclarationList(p.initializer))
        bind(p.initializer.declarations[0]?.name, rest);
    } else if (ts.isReturnStatement(p)) {
      returned(functionOf(p), path);
    } else if (ts.isArrowFunction(p) && p.body === node) {
      returned(p, path);
    } else if (
      ts.isBinaryExpression(p) &&
      p.operatorToken.kind === ts.SyntaxKind.EqualsToken &&
      p.right === node
    ) {
      bind(p.left, path);
    } else if (ts.isSpreadAssignment(p)) {
      follow(p.parent, path);
    } else if (ts.isSpreadElement(p) && ts.isArrayLiteralExpression(p.parent) && path.length) {
      follow(p.parent, [anyKey, ...rest]);
    } else if (
      ts.isParenthesizedExpression(p) ||
      ts.isNonNullExpression(p) ||
      ts.isAsExpression(p) ||
      ts.isTypeAssertionExpression(p) ||
      ts.isSatisfiesExpression(p) ||
      ts.isTypeQueryNode(p) ||
      ts.isUnionTypeNode(p) ||
      ts.isParenthesizedTypeNode(p) ||
      (ts.isConditionalExpression(p) && p.condition !== node) ||
      (ts.isBinaryExpression(p) &&
        [
          ts.SyntaxKind.BarBarToken,
          ts.SyntaxKind.QuestionQuestionToken,
          ts.SyntaxKind.AmpersandAmpersandToken,
        ].includes(p.operatorToken.kind))
    )
      follow(p, path);
  }

  for (const source of sources) messageImports(source, bind);
  for (const { node, path } of queue) step(node, path);
  return calls;
}
