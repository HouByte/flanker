import fs from "node:fs";
import YAML from "yaml";

const contractPath = new URL("../api/openapi/flanker.yaml", import.meta.url);
const contract = YAML.parse(fs.readFileSync(contractPath, "utf8"));
const expected = {
  "/session": ["get"],
  "/workspaces/{workspace_id}/todos": ["get", "post"],
  "/workspaces/{workspace_id}/todos/events": ["get"],
  "/todos/{todo_id}": ["get", "patch", "delete"],
  "/todos/{todo_id}/reopen": ["post"],
  "/todos/{todo_id}/tags": ["get", "put"],
  "/todos/{todo_id}/tags/{tag_id}": ["delete"],
  "/todos/{todo_id}/links": ["get"],
  "/todos/{todo_id}/activities": ["get", "post"],
  "/workspaces/{workspace_id}/tags": ["get", "post"],
  "/tags/{tag_id}": ["patch", "delete"],
  "/tag-merges": ["post"],
};
const methods = new Set(["get", "post", "put", "patch", "delete", "options", "head", "trace"]);
const scopes = new Set([
  "workspace.read",
  "workspace.todo.read",
  "workspace.todo.write",
  "workspace.todo.complete",
  "workspace.tag.read",
  "workspace.tag.write",
]);

function fail(message) {
  throw new Error(message);
}

if (contract.openapi !== "3.1.0") fail(`openapi version is ${contract.openapi}, want 3.1.0`);
if (contract.servers?.[0]?.url !== "/flanker/api/v1") fail("server URL must be /flanker/api/v1");
if (!contract.security?.some((item) => Object.hasOwn(item, "bearerAuth"))) fail("global bearerAuth security is required");

const paths = contract.paths ?? {};
const actualPaths = Object.keys(paths).sort();
const expectedPaths = Object.keys(expected).sort();
if (JSON.stringify(actualPaths) !== JSON.stringify(expectedPaths)) {
  fail(`OpenAPI paths drifted:\nactual: ${actualPaths.join(", ")}\nexpected: ${expectedPaths.join(", ")}`);
}

const operationIds = new Set();
let operations = 0;
for (const [path, pathItem] of Object.entries(paths)) {
  const actualMethods = Object.keys(pathItem).filter((key) => methods.has(key)).sort();
  const wantedMethods = [...expected[path]].sort();
  if (JSON.stringify(actualMethods) !== JSON.stringify(wantedMethods)) {
    fail(`methods for ${path} are ${actualMethods.join(",")}, want ${wantedMethods.join(",")}`);
  }
  for (const method of actualMethods) {
    const operation = pathItem[method];
    operations++;
    if (!operation.operationId) fail(`${method.toUpperCase()} ${path} has no operationId`);
    if (operationIds.has(operation.operationId)) fail(`duplicate operationId ${operation.operationId}`);
    operationIds.add(operation.operationId);
    if (!operation.summary) fail(`${operation.operationId} has no summary`);
    const requiredScopes = operation["x-required-scopes"];
    if (!Array.isArray(requiredScopes) || requiredScopes.length === 0) {
      fail(`${operation.operationId} has no x-required-scopes`);
    }
    for (const scope of requiredScopes) {
      if (!scopes.has(scope)) fail(`${operation.operationId} uses unknown scope ${scope}`);
    }
    const responseCodes = Object.keys(operation.responses ?? {});
    if (!responseCodes.some((code) => code.startsWith("2"))) fail(`${operation.operationId} has no 2xx response`);
    if (!responseCodes.some((code) => code.startsWith("4"))) fail(`${operation.operationId} has no 4xx response`);
  }
}

for (const [path, method] of [["/workspaces/{workspace_id}/todos", "post"], ["/todos/{todo_id}/activities", "post"]]) {
  const params = paths[path][method].parameters ?? [];
  if (!params.some((param) => param.$ref === "#/components/parameters/IdempotencyKeyRequired")) {
    fail(`${method.toUpperCase()} ${path} must require Idempotency-Key`);
  }
}

console.log(`OpenAPI contract OK: ${actualPaths.length} paths, ${operations} operations`);
