import { collectIdentifiers } from "./react-hooks-separation-ast.mjs";

export function hookNameToKebabFile(name) {
  return name.replace(/([a-z0-9])([A-Z])/g, "$1-$2").toLowerCase() + ".ts";
}

export function isValidHookLocation(filePath) {
  const normalizedPath = filePath.replace(/\\/g, "/");
  return (
    normalizedPath.includes("/hooks/") || /\/use-[a-z][a-z0-9-]*\.[tj]sx?$/.test(normalizedPath)
  );
}

function analyzeLocalDependencies(hookStatement, { importedNames, moduleDeclarationMap }) {
  const { referencedNames, declaredNames } = collectIdentifiers(hookStatement);

  const localDependencies = [];
  for (const identifier of referencedNames) {
    if (declaredNames.has(identifier)) continue;
    if (importedNames.has(identifier)) continue;
    if (!moduleDeclarationMap.has(identifier)) continue;
    localDependencies.push(identifier);
  }

  return localDependencies;
}

function resolveTypeDependencies({ initialTypeDependencies, importedNames, moduleDeclarationMap }) {
  const collectedTypeDependencies = new Set();
  const valueDependencies = new Set();
  const queue = [...initialTypeDependencies];

  while (queue.length > 0) {
    const currentTypeDependency = queue.shift();
    if (collectedTypeDependencies.has(currentTypeDependency)) continue;

    const declarationEntry = moduleDeclarationMap.get(currentTypeDependency);
    if (!declarationEntry || declarationEntry.declarationKind !== "type") continue;

    collectedTypeDependencies.add(currentTypeDependency);
    const { referencedNames, declaredNames } = collectIdentifiers(declarationEntry.statement);

    for (const referencedName of referencedNames) {
      if (declaredNames.has(referencedName)) continue;
      if (importedNames.has(referencedName)) continue;

      const referencedDeclaration = moduleDeclarationMap.get(referencedName);
      if (!referencedDeclaration) continue;

      if (referencedDeclaration.declarationKind === "type") {
        if (!collectedTypeDependencies.has(referencedName)) {
          queue.push(referencedName);
        }
        continue;
      }

      valueDependencies.add(referencedName);
    }
  }

  return {
    typeDependencies: [...collectedTypeDependencies],
    valueDependencies: [...valueDependencies],
  };
}

export function collectEligibleHooks({
  hooks,
  importedNames,
  moduleDeclarationMap,
  filePath,
  warnings,
}) {
  const allHookNames = new Set(hooks.map(hook => hook.name));

  const hookAnalysis = hooks.flatMap(hook => {
    if (hook.skipReason) {
      warnings.push(`[skip] ${filePath}: hook "${hook.name}" ${hook.skipReason}`);
      return [];
    }

    const localDependencies = analyzeLocalDependencies(hook.statement, {
      importedNames,
      moduleDeclarationMap,
    });

    const hookDependencies = [];
    const initialTypeDependencies = [];
    const valueDependencies = [];

    for (const dependencyName of localDependencies) {
      if (allHookNames.has(dependencyName)) {
        hookDependencies.push(dependencyName);
        continue;
      }

      const declarationEntry = moduleDeclarationMap.get(dependencyName);
      if (declarationEntry?.declarationKind === "type") {
        initialTypeDependencies.push(dependencyName);
        continue;
      }

      valueDependencies.push(dependencyName);
    }

    const { typeDependencies, valueDependencies: typeValueDependencies } = resolveTypeDependencies({
      initialTypeDependencies,
      importedNames,
      moduleDeclarationMap,
    });
    for (const dependencyName of typeValueDependencies) {
      if (allHookNames.has(dependencyName)) {
        if (dependencyName !== hook.name) hookDependencies.push(dependencyName);
      } else {
        valueDependencies.push(dependencyName);
      }
    }

    return [
      {
        ...hook,
        hookDependencies: [...new Set(hookDependencies)],
        typeDependencies,
        valueDependencies: [...new Set(valueDependencies)],
      },
    ];
  });

  return skipHooksWithMissingDependencies(hookAnalysis, filePath, warnings);
}

export function skipHooksWithMissingDependencies(hooks, filePath, warnings) {
  let eligible = hooks;
  while (true) {
    const eligibleNames = new Set(eligible.map(hook => hook.name));
    const next = eligible.filter(analysis =>
      analysis.hookDependencies.every(dependencyName => eligibleNames.has(dependencyName))
    );
    if (next.length === eligible.length) break;
    eligible = next;
  }

  const eligibleNames = new Set(eligible.map(hook => hook.name));
  for (const hook of hooks) {
    const blockedDependencies = hook.hookDependencies.filter(
      dependencyName => !eligibleNames.has(dependencyName)
    );
    if (blockedDependencies.length > 0) {
      warnings.push(
        `[skip] ${filePath}: hook "${hook.name}" depends on local symbols (${blockedDependencies.join(
          ", "
        )}) that cannot be auto-moved safely`
      );
    }
  }

  return eligible;
}
