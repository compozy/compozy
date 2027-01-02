import { readdirSync, readFileSync } from "node:fs";
import { resolve } from "node:path";

export type APIRoute = {
  method: string;
  path: string;
  source: string;
};

type RouteHelper = { router: string; body: string };

function listRouteSourcePaths(repoRoot: string, dir: string): string[] {
  return readdirSync(resolve(repoRoot, dir))
    .filter(entry => entry === "routes.go" || entry.endsWith("_routes.go"))
    .sort()
    .map(entry => `${dir}/${entry}`);
}

function joinRoute(left: string, right: string): string {
  if (!right) {
    return left || "/";
  }
  return `${left.replace(/\/$/, "")}/${right.replace(/^\//, "")}`;
}

export function readRouteHelpers(source: string, prefix = ""): Map<string, RouteHelper> {
  const helpers = new Map<string, RouteHelper>();
  for (const match of source.matchAll(
    /^func (\w+)\((\w+) gin\.IRouter[^)]*\) \{\n([\s\S]*?)^\}/gm
  )) {
    const [, name, router, body] = match;
    if (name && router && body !== undefined) helpers.set(`${prefix}${name}`, { router, body });
  }
  return helpers;
}

export function extractRegisteredRoutes(
  sourcePath: string,
  source: string,
  sharedHelpers: ReadonlyMap<string, RouteHelper> = new Map(),
  routeConstants: ReadonlyMap<string, string> = new Map()
): APIRoute[] {
  const routes: APIRoute[] = [];
  const helpers = readRouteHelpers(source);
  const groupMatcher = /^(\w+)\.[Gg]roup\((?:"([^"]*)"|([\w.]+))/;
  const assignmentMatcher = /^\s*(\w+)\s*:=\s*(.+)/;
  const methodMatcher = /^\s*(\w+)\.(GET|POST|PATCH|PUT|DELETE)\("([^"]*)"\s*,/;
  const helperMatcher = /^\s*((?:\w+\.)?\w+)\((\w+\.[Gg]roup\([^)]+\)|[\w.]+),/;

  function resolveGroup(expression: string, groups: ReadonlyMap<string, string>) {
    const groupCall = expression.match(groupMatcher);
    if (!groupCall) return groups.get(expression.replace(/\.router$/, ""));
    const [, parent, literal, constant] = groupCall;
    const parentPath = groups.get(parent ?? "");
    const suffix = literal ?? routeConstants.get(constant ?? "");
    if (parentPath !== undefined && suffix !== undefined) return joinRoute(parentPath, suffix);
  }

  function visit(body: string, groups: Map<string, string>, packagePrefix = "") {
    // A long registration puts its path on the line after the call.
    for (const line of body.replace(/\(\n\s*"/g, '("').split("\n")) {
      const assignment = line.match(assignmentMatcher);
      if (assignment) {
        const [, target, expression] = assignment;
        if (target && expression) {
          const path = resolveGroup(expression, groups);
          if (path !== undefined) groups.set(target, path);
        }
        continue;
      }

      const method = line.match(methodMatcher);
      if (method) {
        const [, group, verb, suffix] = method;
        const prefix = groups.get(group ?? "");
        if (prefix !== undefined && verb) {
          routes.push({
            method: verb,
            path: joinRoute(prefix, suffix ?? ""),
            source: sourcePath,
          });
        }
        continue;
      }

      const call = line.match(helperMatcher);
      if (call) {
        const name = call[1] ?? "";
        const helperName = name.includes(".") ? name : `${packagePrefix}${name}`;
        const helper = helpers.get(helperName) ?? sharedHelpers.get(helperName);
        const prefix = resolveGroup(call[2] ?? "", groups);
        if (helper && prefix !== undefined) {
          const helperPackagePrefix = helperName.slice(0, helperName.lastIndexOf(".") + 1);
          visit(helper.body, new Map([[helper.router, prefix]]), helperPackagePrefix);
        }
      }
    }
  }

  visit(source, new Map([["api", "/api"]]));
  return routes;
}

export function readRegisteredAPIRoutes(repoRoot: string): APIRoute[] {
  // A shared registration can live beside its handlers. Only transport calls activate it.
  const coreDir = resolve(repoRoot, "internal/api/core");
  const sharedHelpers = new Map<string, RouteHelper>();
  const routeConstants = new Map<string, string>();
  for (const file of readdirSync(coreDir)) {
    if (!file.endsWith(".go") || file.endsWith("_test.go")) continue;
    const source = readFileSync(resolve(coreDir, file), "utf8");
    for (const [name, helper] of readRouteHelpers(source, "core.")) {
      sharedHelpers.set(name, helper);
    }
    for (const [, name, path] of source.matchAll(/^const (\w+) = "(\/[^"]*)"$/gm)) {
      if (name && path) routeConstants.set(`core.${name}`, path);
    }
  }
  return [
    ...listRouteSourcePaths(repoRoot, "internal/api/httpapi"),
    ...listRouteSourcePaths(repoRoot, "internal/api/udsapi"),
  ].flatMap(sourcePath =>
    extractRegisteredRoutes(
      sourcePath,
      readFileSync(resolve(repoRoot, sourcePath), "utf8"),
      sharedHelpers,
      routeConstants
    )
  );
}

// The full docs scan compares each registered route many times; compile each pattern once.
const routePatterns = new Map<string, RegExp>();

export function routePattern(route: string): RegExp {
  const cached = routePatterns.get(route);
  if (cached) return cached;

  const escaped = route
    .split("/")
    .map(part => {
      if (part.startsWith(":")) {
        return "[^/]+";
      }
      if (part.startsWith("*")) {
        return ".*";
      }
      return part.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    })
    .join("/");
  const pattern = new RegExp(`^${escaped}$`);
  routePatterns.set(route, pattern);
  return pattern;
}
