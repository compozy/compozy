// Run from the repository root with node scripts/codemod/thread-locale.mjs [--write].
// The report lists the edits that need a human decision, grouped by product area.
import { mkdirSync, writeFileSync } from "node:fs";
import ts from "typescript";
import { hasLocale, i18nImports, nameOf, visit } from "../../lint-plugins/locale-source.mjs";
import { pathOf, project } from "../../lint-plugins/locale-project.mjs";

const { sources, references, omitted } = project();
const defaults = process.argv.includes("--defaults");
const apply = process.argv.includes("--write");
const reports = new Map();
const changes = new Map();
const plans = new Map();
const uses = [];
const deps = new Set();
const replaced = new Set();
const i18n = "@compozy/i18n";

function report(node, reason) {
  const file = pathOf(node);
  const line = node.getSourceFile().getLineAndCharacterOfPosition(node.getStart()).line + 1;
  const area = file
    .split("/")
    .slice(0, file.startsWith("web/src/systems/") ? 4 : 3)
    .join("/");
  if (!reports.has(area)) reports.set(area, new Set());
  reports
    .get(area)
    .add(`${file}:${line} ${reason} — ${node.getText().replace(/\s+/g, " ").slice(0, 95)}`);
}

function filePlan(node) {
  const source = node.getSourceFile();
  if (!changes.has(source)) changes.set(source, { edits: [], imports: new Set() });
  return changes.get(source);
}

function edit(node, start, text, end = start) {
  filePlan(node).edits.push({ start, end, text, width: node.getWidth() });
}

function append(node, list, text) {
  const tail = list.at(-1);
  edit(node, tail?.end ?? list.pos, (tail ? ", " : "") + text);
}

function addImport(node, name) {
  filePlan(node).imports.add(name);
  return name;
}

function bindings(fn) {
  const names = new Set();
  function bind(name) {
    if (ts.isIdentifier(name)) names.add(name.text);
    else for (const part of name.elements ?? []) if (part.name) bind(part.name);
  }
  for (const param of fn.parameters) bind(param.name);
  if (ts.isBlock(fn.body)) {
    for (const stmt of fn.body.statements) {
      if (ts.isVariableStatement(stmt)) {
        for (const decl of stmt.declarationList.declarations) bind(decl.name);
      }
    }
  }
  return names;
}

function component(fn) {
  return (
    /^(?:[A-Z]|use[A-Z])/.test(nameOf(fn) ?? "") &&
    !fn.modifiers?.some(m => m.kind === ts.SyntaxKind.AsyncKeyword) &&
    !ts.isMethodDeclaration(fn) &&
    !ts.isGetAccessorDeclaration(fn) &&
    (/\.[jt]sx$/.test(pathOf(fn)) ||
      /from ["']react(?:\/[^"']+)?["']/.test(fn.getSourceFile().text) ||
      /^use[A-Z]/.test(nameOf(fn) ?? ""))
  );
}

function owner(node) {
  let outer;
  for (let p = node.parent; p && !ts.isSourceFile(p); p = p.parent) {
    if (ts.isFunctionLike(p) && p.body) {
      if (component(p)) return p;
      outer = p;
    }
    if (
      ts.isVariableDeclaration(p) &&
      ts.isSourceFile(p.parent.parent.parent) &&
      p.initializer &&
      !ts.isArrowFunction(p.initializer) &&
      !ts.isFunctionExpression(p.initializer)
    ) {
      if (!outer || ts.isGetAccessorDeclaration(outer)) return p;
    }
  }
  return outer;
}

function plan(scope) {
  if (plans.has(scope)) return plans.get(scope);
  const constant = ts.isVariableDeclaration(scope);
  const react = !constant && component(scope);
  const names = constant ? new Set() : bindings(scope);
  const state = { scope, kind: "residual" };
  plans.set(scope, state);
  if (names.has("locale")) {
    state.kind = "bound";
    return state;
  }
  // Transport and effect boundaries execute later. Never change their signatures or
  // reconnect a stream when the language changes.
  if (
    !constant &&
    (scope.modifiers?.some(m => m.kind === ts.SyntaxKind.AsyncKeyword) ||
      /\/(?:adapters|api)\//.test(pathOf(scope)) ||
      /^web\/src\/lib\/(?:api-client|client-id|hosted-|ticketed-)/.test(pathOf(scope)))
  ) {
    state.kind = "event";
    return state;
  }
  if (react) {
    state.kind = "hook";
    return state;
  }
  const decl =
    !constant && (ts.isArrowFunction(scope) || ts.isFunctionExpression(scope))
      ? scope.parent
      : scope;
  const name = decl.name;
  const top = ts.isFunctionDeclaration(decl)
    ? decl.parent
    : ts.isVariableDeclaration(decl)
      ? decl.parent.parent.parent
      : null;
  if (
    !top ||
    !ts.isSourceFile(top) ||
    !name ||
    !ts.isIdentifier(name) ||
    pathOf(scope).startsWith("desktop/") ||
    !/\.tsx?$/.test(pathOf(scope))
  ) {
    if (!constant && !react) state.kind = "imperative";
    return state;
  }
  if (
    constant &&
    (decl.parent.parent.modifiers?.length || !(decl.parent.flags & ts.NodeFlags.Const))
  )
    return state;
  if (
    !constant &&
    (scope.parameters.some(p => p.dotDotDotToken || p.name.text === "this") ||
      (decl.type && ts.isVariableDeclaration(decl)))
  )
    return state;
  const refs = references(name);
  const calls = [];
  for (const ref of refs) {
    if (constant) {
      if (
        ts.isShorthandPropertyAssignment(ref.parent) ||
        ts.isJsxAttribute(ref.parent) ||
        !owner(ref) ||
        ts.isVariableDeclaration(owner(ref))
      )
        return state;
      calls.push({ node: ref, kind: "constant" });
    } else if (
      ts.isCallExpression(ref.parent) &&
      ref.parent.expression === ref &&
      !ref.parent.arguments.some(ts.isSpreadElement) &&
      ref.parent.arguments.length <= scope.parameters.length
    ) {
      if (owner(ref.parent) && !ts.isVariableDeclaration(owner(ref.parent)))
        calls.push({ node: ref.parent, kind: "helper", arity: scope.parameters.length });
      else report(ref, "module caller");
    } else if (
      ts.isCallExpression(ref.parent) &&
      ts.isPropertyAccessExpression(ref.parent.expression) &&
      /^(map|filter|some|every|find|flatMap)$/.test(ref.parent.expression.name.text) &&
      scope.parameters.length === 1 &&
      ref.parent.arguments[0] === ref &&
      owner(ref.parent)
    ) {
      calls.push({ node: ref, kind: "callback" });
    } else {
      state.indirect = ref;
      return state;
    }
  }
  if (
    constant &&
    (!calls.length ||
      new RegExp("\\btypeof\\s+" + name.text + "\\b").test(scope.getSourceFile().text))
  )
    return state;
  state.kind = constant ? "factory" : "parameter";
  uses.push(...calls);
  return state;
}

function inEffect(node, scope) {
  for (let p = node.parent; p && p !== scope; p = p.parent) {
    if (
      ts.isCallExpression(p) &&
      /^(?:React\.)?(?:useEffect|useLayoutEffect|useInsertionEffect)$/.test(p.expression.getText())
    )
      return true;
  }
  return false;
}

function memoDependencies(node, scope) {
  for (let p = node.parent; p && p !== scope; p = p.parent) {
    if (
      ts.isCallExpression(p) &&
      /^(?:React\.)?(?:useMemo|useCallback)$/.test(p.expression.getText())
    ) {
      const list = p.arguments[1];
      if (
        list &&
        ts.isArrayLiteralExpression(list) &&
        !list.elements.some(e => e.getText() === "locale")
      )
        deps.add(list);
    }
  }
}

function message(node, value) {
  const option = value === "locale" ? "locale" : "locale: " + value;
  const options = node.arguments[1];
  if (!options)
    append(node, node.arguments, (node.arguments.length ? "" : "{}, ") + "{ " + option + " }");
  else if (ts.isObjectLiteralExpression(options)) append(node, options.properties, option);
  else {
    edit(node, options.getStart(), "{ ...(");
    edit(node, options.end, "), " + option + " }");
  }
}

// The optional second pass includes helpers that already have a device default.
if (defaults) {
  for (const [node, arity] of omitted) {
    const scope = owner(node);
    if (!scope || ts.isVariableDeclaration(scope) || !component(scope) || inEffect(node, scope))
      continue;
    report(node, "defaulted helper");
    if (node.arguments.length > arity)
      uses.push({ node: node.arguments[arity], kind: "undefined" });
    else uses.push({ node, kind: "helper", arity });
  }
}
for (const source of sources) {
  if (defaults || !source.text.includes(i18n)) continue;
  const imports = i18nImports(source);
  visit(source, node => {
    if (!ts.isCallExpression(node)) return;
    if (imports.isMessage(node.expression) && !hasLocale(node.arguments[1])) {
      uses.push({ node, kind: "message" });
    } else if (imports.isGetter(node.expression)) {
      const scope = owner(node);
      if (
        !scope ||
        ts.isVariableDeclaration(scope) ||
        (node.getStart() >= scope.body.getStart() && component(scope))
      ) {
        uses.push({ node, kind: "getter" });
      }
    }
  });
}

// The worklist grows when a helper requires a new argument. Each declaration is planned once.
for (const use of uses) {
  const { node, kind, arity } = use;
  const scope = owner(node);
  if (!scope || (!ts.isVariableDeclaration(scope) && node.getStart() < scope.body.getStart())) {
    report(node, scope ? "parameter default" : "module expression");
    continue;
  }
  const state = inEffect(node, scope) ? { kind: "event" } : plan(scope);
  if (state.kind === "residual" && kind !== "constant") {
    report(
      node,
      state.indirect ? "indirect use at " + pathOf(state.indirect) : "manual signature or constant"
    );
    continue;
  }
  if (
    state.kind === "bound" &&
    kind === "getter" &&
    ts.isVariableDeclaration(node.parent) &&
    node.parent.name.getText() === "locale"
  ) {
    edit(node, node.getStart(), addImport(node, "useLocale") + "()", node.end);
    replaced.add(node.expression);
    continue;
  }
  let value = "locale";
  if (["imperative", "event", "residual"].includes(state.kind)) {
    if (kind === "getter") continue;
    value = addImport(node, "getLocale") + "()";
    if (state.kind !== "event" && !pathOf(node).startsWith("desktop/"))
      report(node, "review callback or method");
  } else {
    memoDependencies(node, scope);
  }
  if (kind === "message") message(node, value);
  if (kind === "undefined") edit(node, node.getStart(), value, node.end);
  if (kind === "getter") {
    edit(node, node.getStart(), value, node.end);
    replaced.add(node.expression);
  }
  if (kind === "helper") {
    append(node, node.arguments, "undefined, ".repeat(arity - node.arguments.length) + value);
  }
  if (kind === "constant") edit(node, node.end, "(" + value + ")");
  if (kind === "callback")
    edit(node, node.getStart(), "item => " + node.getText() + "(item, " + value + ")", node.end);
}

for (const list of deps) append(list, list.elements, "locale");
for (const { scope, kind } of plans.values()) {
  if (kind === "hook") {
    const call = "const locale = " + addImport(scope, "useLocale") + "();\n";
    const body = scope.body;
    if (ts.isBlock(body)) {
      const directives = body.statements.find(
        s => !ts.isExpressionStatement(s) || !ts.isStringLiteral(s.expression)
      );
      edit(body, directives?.pos ?? body.getStart() + 1, "\n" + call);
    } else {
      edit(body, body.getStart(), "{ " + call + "return ");
      edit(body, body.end, "; }");
    }
  } else if (kind === "parameter") {
    const param =
      "locale: " + addImport(scope, "Locale") + " = " + addImport(scope, "getLocale") + "()";
    if (
      ts.isArrowFunction(scope) &&
      scope.parameters.length === 1 &&
      scope.getText()[0] !== "(" &&
      !scope.typeParameters &&
      scope.parameters[0].getStart() === scope.parameters.pos &&
      scope.getSourceFile().text[scope.parameters.pos - 1] !== "("
    ) {
      edit(scope, scope.parameters.pos, "(");
      append(scope, scope.parameters, param + ")");
    } else append(scope, scope.parameters, param);
  } else if (kind === "factory") {
    const value = scope.initializer;
    const type = scope.type ? ": " + scope.type.getText() : "";
    edit(
      scope,
      scope.name.end,
      " = (locale: " + addImport(scope, "Locale") + ")" + type + " => (",
      value.getStart()
    );
    edit(scope, value.end, ")");
  }
}

for (const [source, { edits, imports }] of changes) {
  const getterRefs = new Set();
  visit(source, node => {
    if (ts.isImportDeclaration(node)) return false;
    if (ts.isIdentifier(node) && node.text === "getLocale" && !replaced.has(node))
      getterRefs.add(node);
  });
  const insert = [];
  for (const module of [i18n, i18n + "/react"]) {
    const needed = [...imports].filter(
      name => (name === "useLocale") === module.endsWith("/react")
    );
    const decl = source.statements.find(
      s =>
        ts.isImportDeclaration(s) &&
        s.moduleSpecifier.text === module &&
        s.importClause?.namedBindings &&
        ts.isNamedImports(s.importClause.namedBindings)
    );
    const clause = decl?.importClause;
    const specs = clause?.namedBindings.elements ?? [];
    const retained = specs.filter(
      s => s.name.text !== "getLocale" || getterRefs.size || imports.has("getLocale")
    );
    const added = needed.filter(n => !specs.some(s => s.name.text === n));
    if (!added.length && retained.length === specs.length) continue;
    const names = [
      ...retained.map(s => (clause.isTypeOnly ? "type " : "") + s.getText()),
      ...added.map(n => (n === "Locale" ? "type Locale" : n)),
    ];
    const line = names.length ? "import { " + names.join(", ") + ' } from "' + module + '";' : "";
    if (decl) edit(source, decl.getStart(), line, decl.end);
    else insert.push(line);
  }
  if (insert.length) {
    const first = source.statements.find(s => ts.isImportDeclaration(s)) ?? source.statements[0];
    edit(source, first.getStart(), insert.join("\n") + "\n");
  }
  let text = source.text;
  let boundary = text.length;
  for (const { start, end, text: addition } of edits.sort(
    (a, b) => b.start - a.start || b.end - a.end || b.width - a.width
  )) {
    if (end > boundary) throw new Error("Overlapping edits in " + pathOf(source) + " at " + start);
    text = text.slice(0, start) + addition + text.slice(end);
    boundary = start;
  }
  const output = ts.createSourceFile(source.fileName, text, ts.ScriptTarget.Latest);
  if (output.parseDiagnostics.length) {
    const problem = output.parseDiagnostics[0];
    throw new Error(
      pathOf(source) +
        ": " +
        problem.messageText +
        " near " +
        text.slice(problem.start - 90, problem.start + 90)
    );
  }
  if (apply) writeFileSync(source.fileName, text);
}

mkdirSync(".tmp", { recursive: true });
const reportPath = defaults ? ".tmp/thread-locale-defaults.md" : ".tmp/thread-locale.md";
const lines = ["# Locale migration residuals", ""];
for (const [area, entries] of [...reports].sort()) {
  lines.push(
    "## " + area + " (" + entries.size + ")",
    "",
    ...[...entries].sort().map(entry => "- " + entry),
    ""
  );
  console.log(area, entries.size);
}
writeFileSync(reportPath, lines.join("\n"));
console.log(apply ? "Modified" : "Planned", changes.size, "files. See", reportPath);
