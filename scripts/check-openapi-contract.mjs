import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import YAML from "yaml";

const root = new URL("..", import.meta.url);
const contractPath = new URL("api/openapi/flanker.yaml", root);
const examplesDir = new URL("api/examples/", root);
const contract = YAML.parse(fs.readFileSync(contractPath, "utf8"));
const expected = {
  "/session": ["get"],
  "/todos": ["get", "post"],
  "/todos/events": ["get"],
  "/todos/{todo_id}": ["get", "patch", "delete"],
  "/todos/{todo_id}/reopen": ["post"],
  "/todos/{todo_id}/tags": ["get", "put"],
  "/todos/{todo_id}/tags/{tag_id}": ["delete"],
  "/todos/{todo_id}/links": ["get"],
  "/todos/{todo_id}/activities": ["get", "post"],
  "/tags": ["get", "post"],
  "/tags/order": ["put"],
  "/tags/{tag_id}": ["patch", "delete"],
  "/tags/{tag_id}/color": ["patch"],
  "/tag-merges": ["post"],
  "/todo-statuses": ["get", "post"],
  "/todo-statuses/{status_label_id}": ["patch", "delete"],
  "/translations": ["post"],
  "/agent-runs/{run_id}": ["get"],
  "/portal-publications": ["get", "post"],
  "/portal-publications/{publication_id}": ["get", "patch", "delete"],
  "/portal-questions": ["get"],
  "/portal-questions/{question_id}": ["get"],
  "/portal-settings": ["get", "patch"],
  "/agents": ["get"],
  "/settings": ["get"],
  "/agents/{slug}": ["get"],
  "/agents/{slug}/sessions": ["post"],
  "/sessions": ["get"],
  "/sessions/{session_id}": ["get"],
  "/sessions/{session_id}/messages": ["post"],
  "/sessions/{session_id}/events": ["get"],
};
const methods = new Set(["get", "post", "put", "patch", "delete", "options", "head", "trace"]);
const scopes = new Set([
  "system.read",
  "todo.read",
  "todo.write",
  "todo.complete",
  "tag.read",
  "tag.write",
  "agent.read",
  "agent.run",
  "portal.read",
  "portal.write",
]);

function fail(message) {
  throw new Error(message);
}

if (contract.openapi !== "3.1.0") fail(`openapi version is ${contract.openapi}, want 3.1.0`);
if (contract.servers?.[0]?.url !== "/flanker/api/v1") fail("server URL must be /flanker/api/v1");
if (!contract.security?.some((item) => Object.hasOwn(item, "apiKeyAuth"))) fail("global apiKeyAuth security is required");
const apiKey = contract.components?.securitySchemes?.apiKeyAuth;
if (apiKey?.type !== "apiKey" || apiKey?.in !== "header" || apiKey?.name !== "X-API-Key") {
  fail("apiKeyAuth must use the X-API-Key request header");
}

const paths = contract.paths ?? {};
const actualPaths = Object.keys(paths).sort();
const expectedPaths = Object.keys(expected).sort();
if (JSON.stringify(actualPaths) !== JSON.stringify(expectedPaths)) {
  fail(`OpenAPI paths drifted:\nactual: ${actualPaths.join(", ")}\nexpected: ${expectedPaths.join(", ")}`);
}

const operationIds = new Set();
let operations = 0;
for (const [apiPath, pathItem] of Object.entries(paths)) {
  if (apiPath.includes("workspace")) {
    fail(`resource path must not contain workspace scope: ${apiPath}`);
  }
  if ((pathItem.parameters ?? []).some((param) => String(param.$ref ?? "").includes("Workspace"))) {
    fail(`${apiPath} must not declare a workspace path parameter`);
  }
  const actualMethods = Object.keys(pathItem).filter((key) => methods.has(key)).sort();
  const wantedMethods = [...expected[apiPath]].sort();
  if (JSON.stringify(actualMethods) !== JSON.stringify(wantedMethods)) {
    fail(`methods for ${apiPath} are ${actualMethods.join(",")}, want ${wantedMethods.join(",")}`);
  }
  for (const method of actualMethods) {
    const operation = pathItem[method];
    operations++;
    if (!operation.operationId) fail(`${method.toUpperCase()} ${apiPath} has no operationId`);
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

for (const [apiPath, method] of [
  ["/todos", "post"],
  ["/todos/{todo_id}/activities", "post"],
  ["/translations", "post"],
]) {
  const params = paths[apiPath][method].parameters ?? [];
  if (!params.some((param) => param.$ref === "#/components/parameters/IdempotencyKeyRequired")) {
    fail(`${method.toUpperCase()} ${apiPath} must require Idempotency-Key`);
  }
}

const updateOperation = paths["/todos/{todo_id}"].patch;
const conditionalScopes = updateOperation["x-conditional-scopes"];
if (!Array.isArray(conditionalScopes) || conditionalScopes.length !== 1) {
  fail("todo.update must declare one x-conditional-scopes entry");
}
const condition = conditionalScopes[0];
if (
  condition.field !== "status" ||
  !Array.isArray(condition.in) ||
  condition.in.length !== 2 ||
  !condition.in.includes("done") ||
  !condition.in.includes("canceled") ||
  condition.scope !== "todo.complete"
) {
  fail(`todo.update x-conditional-scopes drifted: ${JSON.stringify(condition)}`);
}

function readJSON(name) {
  const file = path.join(fileURLToPath(examplesDir), name);
  return JSON.parse(fs.readFileSync(file, "utf8"));
}

const createRequest = readJSON("create-todo.request.json");
const createResponse = readJSON("create-todo.response.json");
const createSchema = contract.components.schemas.CreateTodoRequest;
const todoSchema = contract.components.schemas.Todo;
const createAllowed = new Set(Object.keys(createSchema.properties ?? {}));
for (const key of Object.keys(createRequest)) {
  if (!createAllowed.has(key)) fail(`create example uses undeclared field ${key}`);
}
for (const key of createSchema.required ?? []) {
  if (!Object.hasOwn(createRequest, key)) fail(`create example missing required field ${key}`);
}
for (const key of todoSchema.required ?? []) {
  if (!Object.hasOwn(createResponse.data ?? {}, key)) fail(`create response example missing Todo field ${key}`);
}
for (const key of ["title", "note", "priority", "due_kind", "due_at_ms"]) {
  if (createResponse.data[key] !== createRequest[key]) {
    fail(`create example ${key} does not match between request and response`);
  }
}
const requestTags = createRequest.tag_names ?? [];
const responseTags = (createResponse.data.tags ?? []).map((tag) => tag.name);
if (JSON.stringify(requestTags) !== JSON.stringify(responseTags)) {
  fail(`create example tags drifted: request=${requestTags}, response=${responseTags}`);
}

const listResponse = readJSON("list-todos.response.json");
const pageSchema = contract.components.schemas.TodoPage;
for (const key of pageSchema.required ?? []) {
  if (!Object.hasOwn(listResponse.data ?? {}, key)) fail(`list response example missing page field ${key}`);
}
for (const item of listResponse.data.items ?? []) {
  for (const key of todoSchema.required ?? []) {
    if (!Object.hasOwn(item, key)) fail(`list response example Todo missing field ${key}`);
  }
}

const problemExample = readJSON("revision-conflict.problem.json");
for (const key of contract.components.schemas.Problem.required ?? []) {
  if (!Object.hasOwn(problemExample, key)) fail(`problem example missing field ${key}`);
}
if (!problemExample.instance.startsWith("/flanker/api/v1/")) {
  fail(`problem example instance is not inside the Flanker API namespace: ${problemExample.instance}`);
}

const mcpExample = readJSON("mcp-todo-create.json");
if (
  mcpExample.name !== "todo_create" ||
  typeof mcpExample.arguments !== "object" ||
  Object.hasOwn(mcpExample.arguments, "workspace_id") ||
  !mcpExample.arguments.idempotency_key ||
  !mcpExample.arguments.title
) {
  fail("mcp create example must rely on the API key and include idempotency_key and title");
}

console.log(`OpenAPI contract OK: ${actualPaths.length} paths, ${operations} operations, ${fs.readdirSync(fileURLToPath(examplesDir)).length} examples`);
