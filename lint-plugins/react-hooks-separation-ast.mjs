import { parseSync, visitorKeys } from "oxc-parser";

const WRAPPER_NAMES = new Set(["forwardRef", "memo", "React.forwardRef", "React.memo"]);
const NAMED_DECLARATIONS = new Set([
  "FunctionDeclaration",
  "FunctionExpression",
  "ClassDeclaration",
  "ClassExpression",
  "TSDeclareFunction",
  "TSEnumDeclaration",
  "TSImportEqualsDeclaration",
  "TSInterfaceDeclaration",
  "TSTypeAliasDeclaration",
  "TSTypeParameter",
]);
const LABEL_STATEMENTS = new Set(["LabeledStatement", "BreakStatement", "ContinueStatement"]);

export function parseSource(filePath, sourceText) {
  const { program, errors } = parseSync(filePath, sourceText, { preserveParens: false });
  if (errors.length > 0) {
    throw new Error(`Cannot parse ${filePath}: ${errors.map(error => error.message).join("; ")}`);
  }
  return program;
}

function walk(node, visit, parent, key, grandparent) {
  if (!node) return;
  visit(node, parent, key, grandparent);
  for (const childKey of visitorKeys[node.type]) {
    const value = node[childKey];
    if (Array.isArray(value)) {
      for (const child of value) walk(child, visit, node, childKey, parent);
    } else {
      walk(value, visit, node, childKey, parent);
    }
  }
}

function addBindings(pattern, bindings) {
  switch (pattern?.type) {
    case "Identifier":
      bindings.add(pattern);
      break;
    case "ArrayPattern":
      for (const element of pattern.elements) addBindings(element, bindings);
      break;
    case "ObjectPattern":
      for (const property of pattern.properties) {
        addBindings(property.type === "RestElement" ? property : property.value, bindings);
      }
      break;
    case "AssignmentPattern":
      addBindings(pattern.left, bindings);
      break;
    case "RestElement":
      addBindings(pattern.argument, bindings);
      break;
    case "TSParameterProperty":
      addBindings(pattern.parameter, bindings);
      break;
  }
}

function isReference(node, parent, key, grandparent) {
  if (node.type === "JSXIdentifier") {
    return (
      (parent.type === "JSXMemberExpression" && key === "object") ||
      (key === "name" &&
        (parent.type === "JSXOpeningElement" || parent.type === "JSXClosingElement") &&
        /^[A-Z]/.test(node.name))
    );
  }
  if (node.type !== "Identifier" || !parent) return false;
  if ((key === "key" || key === "property") && !parent.computed) return false;
  if (key === "right" && parent.type === "TSQualifiedName") return false;
  if (key === "label" && LABEL_STATEMENTS.has(parent.type)) return false;
  if (parent.type === "ExportSpecifier") return key === "local" && !grandparent.source;
  return !parent.type.startsWith("Import");
}

export function collectIdentifiers(root) {
  const bindings = new Set();
  const referencedNames = new Set();

  walk(root, (node, parent, key, grandparent) => {
    if (NAMED_DECLARATIONS.has(node.type)) addBindings(node.id ?? node.name, bindings);
    if (node.type === "VariableDeclarator") addBindings(node.id, bindings);
    if (node.type === "CatchClause") addBindings(node.param, bindings);
    for (const parameter of node.params ?? []) addBindings(parameter, bindings);

    if (!bindings.has(node) && isReference(node, parent, key, grandparent)) {
      referencedNames.add(node.name);
    }
  });

  return {
    declaredNames: new Set([...bindings].map(binding => binding.name)),
    referencedNames,
  };
}

function getCalleeName(callee) {
  if (callee.type === "Identifier") return callee.name;
  if (
    callee.type === "MemberExpression" &&
    !callee.computed &&
    callee.object.type === "Identifier" &&
    callee.property.type === "Identifier"
  ) {
    return `${callee.object.name}.${callee.property.name}`;
  }
  return null;
}

function isFunctionLikeInit(initializer) {
  if (!initializer) return false;
  if (initializer.type === "ArrowFunctionExpression" || initializer.type === "FunctionExpression") {
    return true;
  }
  return (
    initializer.type === "CallExpression" &&
    WRAPPER_NAMES.has(getCalleeName(initializer.callee)) &&
    isFunctionLikeInit(initializer.arguments[0])
  );
}

export function hasExportModifier(statement) {
  return (
    statement.type === "ExportNamedDeclaration" || statement.type === "ExportDefaultDeclaration"
  );
}

function isHookName(name) {
  return /^use[A-Z]/.test(name);
}

function isPascalCase(name) {
  return /^[A-Z][a-zA-Z0-9]*$/.test(name);
}

export function collectTopLevelMetadata(program) {
  const hooks = [];
  const components = [];
  const importStatements = [];
  const importedNames = new Set();
  const moduleDeclarationMap = new Map();

  function registerDeclaration(name, statement, declarationKind) {
    if (!moduleDeclarationMap.has(name)) {
      moduleDeclarationMap.set(name, { statement, declarationKind });
    }
  }

  for (const [index, statement] of program.body.entries()) {
    if (statement.type === "ImportDeclaration") {
      importStatements.push(statement);
      for (const specifier of statement.specifiers) importedNames.add(specifier.local.name);
      continue;
    }

    const declaration = hasExportModifier(statement) ? statement.declaration : statement;
    if (!declaration) continue;
    const fullStart = program.body[index - 1]?.end ?? program.hashbang?.end ?? 0;
    const isExported = hasExportModifier(statement);

    if (declaration.type === "FunctionDeclaration" && declaration.id) {
      const name = declaration.id.name;
      registerDeclaration(name, statement, "value");
      if (isHookName(name)) {
        hooks.push({ name, statement, fullStart, isExported, canExtract: true });
      } else if (isPascalCase(name)) {
        components.push(name);
      }
    } else if (declaration.type === "VariableDeclaration") {
      for (const variable of declaration.declarations) {
        if (variable.id.type !== "Identifier") continue;
        const name = variable.id.name;
        registerDeclaration(name, statement, "value");
        if (isHookName(name)) {
          hooks.push({
            name,
            statement,
            fullStart,
            isExported,
            canExtract: declaration.declarations.length === 1,
          });
        } else if (isPascalCase(name) && isFunctionLikeInit(variable.init)) {
          components.push(name);
        }
      }
    } else if (
      declaration.type === "TSInterfaceDeclaration" ||
      declaration.type === "TSTypeAliasDeclaration"
    ) {
      registerDeclaration(declaration.id.name, statement, "type");
    } else if (
      declaration.type === "TSEnumDeclaration" ||
      (declaration.type === "ClassDeclaration" && declaration.id)
    ) {
      registerDeclaration(declaration.id.name, statement, "value");
    }
  }

  return { hooks, components, importStatements, importedNames, moduleDeclarationMap };
}
