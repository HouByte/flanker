import { execFileSync } from "node:child_process";
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import YAML from "yaml";

export { sha256File } from "./verify-release-artifacts.mjs";

// readManifest parses the product manifest that describes the release targets.
export function readManifest(manifestPath) {
  const document = YAML.parse(fs.readFileSync(manifestPath, "utf8"));
  if (!document || typeof document !== "object") {
    throw new Error(`product manifest ${manifestPath} is empty`);
  }
  return document;
}

// renderTemplate replaces ${key} placeholders with the supplied variables.
export function renderTemplate(value, variables) {
  return value.replace(/\$\{(\w+)\}/g, (match, key) => {
    if (!(key in variables)) {
      throw new Error(`template placeholder ${match} is not defined`);
    }
    return String(variables[key]);
  });
}

// parseVersion parses a strict semantic version into its components.
export function parseVersion(value) {
  const text = String(value ?? "").trim();
  const match = /^(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?(?:\+([0-9A-Za-z.-]+))?$/.exec(text);
  if (!match) {
    throw new Error(`version ${JSON.stringify(value)} is not a strict semantic version`);
  }
  return {
    major: Number(match[1]),
    minor: Number(match[2]),
    patch: Number(match[3]),
    prerelease: match[4] ?? "",
    build: match[5] ?? "",
  };
}

// compareVersions orders two versions by semantic versioning precedence.
export function compareVersions(left, right) {
  const a = parseVersion(left);
  const b = parseVersion(right);
  for (const key of ["major", "minor", "patch"]) {
    if (a[key] !== b[key]) {
      return a[key] < b[key] ? -1 : 1;
    }
  }
  if (a.prerelease === b.prerelease) {
    return 0;
  }
  if (a.prerelease === "") {
    return 1;
  }
  if (b.prerelease === "") {
    return -1;
  }
  return comparePrerelease(a.prerelease, b.prerelease);
}

function comparePrerelease(left, right) {
  const a = left.split(".");
  const b = right.split(".");
  for (let index = 0; index < Math.min(a.length, b.length); index += 1) {
    if (a[index] === b[index]) {
      continue;
    }
    const leftNumber = /^\d+$/.test(a[index]);
    const rightNumber = /^\d+$/.test(b[index]);
    if (leftNumber && rightNumber) {
      return Number(a[index]) < Number(b[index]) ? -1 : 1;
    }
    if (leftNumber) {
      return -1;
    }
    if (rightNumber) {
      return 1;
    }
    return a[index] < b[index] ? -1 : 1;
  }
  if (a.length === b.length) {
    return 0;
  }
  return a.length < b.length ? -1 : 1;
}

// lookupDotPath reads a dotted path from a parsed document.
export function lookupDotPath(document, dottedPath) {
  let current = document;
  for (const segment of String(dottedPath).split(".")) {
    if (current === null || typeof current !== "object" || !(segment in current)) {
      throw new Error(`path ${dottedPath} is missing`);
    }
    current = current[segment];
  }
  if (typeof current !== "string" || current.trim() === "") {
    throw new Error(`path ${dottedPath} is not a non-empty string`);
  }
  return current.trim();
}

// manifestVersion reads the product version from the source the manifest declares.
export function manifestVersion(manifest, root, env = process.env) {
  const source = manifest.version ?? {};
  if (source.env) {
    const value = env[source.env];
    if (!value || value.trim() === "") {
      throw new Error(`version environment variable ${source.env} is empty`);
    }
    return value.trim();
  }
  if (source.file) {
    const filePath = path.join(root, source.file);
    const document = JSON.parse(fs.readFileSync(filePath, "utf8"));
    return lookupDotPath(document, source.path);
  }
  throw new Error("manifest has no version source");
}

// resolveVersion resolves the release version from an explicit value, a release
// tag, or the source the manifest declares.
export function resolveVersion({ manifest, root, env = process.env, version = "", tag = "" }) {
  const source = manifest.version ?? {};
  const tagPrefix = manifest.release_source?.tag_prefix || "v";
  const declared = manifestVersion(manifest, root, env);
  parseVersion(declared);

  let resolved = version.trim();
  if (resolved === "") {
    resolved = env.FLANKER_VERSION?.trim() || env.INSTALLER_VERSION?.trim() || "";
  }
  if (resolved === "") {
    if (tag) {
      if (!tag.startsWith(tagPrefix)) {
        throw new Error(`release tag ${tag} does not use prefix ${tagPrefix}`);
      }
      resolved = tag.slice(tagPrefix.length);
    } else {
      resolved = declared;
    }
  }
  parseVersion(resolved);
  if (tag && resolved !== tag.slice(tagPrefix.length)) {
    throw new Error(`release tag ${tag} does not match version ${resolved}`);
  }
  if (resolved !== declared) {
    throw new Error(`release version ${resolved} does not match the manifest version ${declared}`);
  }
  return resolved;
}

// gitCommitInfo returns the commit metadata of the product repository.
export function gitCommitInfo(root) {
  const run = (...args) =>
    execFileSync("git", args, { cwd: root, encoding: "utf8" }).trim();
  const sha = run("rev-parse", "HEAD");
  const date = run("show", "-s", "--format=%cI", "HEAD");
  return { sha, short: sha.slice(0, 12), date };
}

// matchGlob matches a repository path against a glob pattern where * stays
// inside one path segment and ** spans segments.
export function matchGlob(pattern, name) {
  const patternSegments = pattern.split("/");
  const nameSegments = name.split("/");
  return matchSegments(patternSegments, nameSegments);
}

function matchSegments(patternSegments, nameSegments) {
  let pattern = patternSegments;
  let name = nameSegments;
  while (pattern.length > 0) {
    if (pattern[0] === "**") {
      for (let index = 0; index <= name.length; index += 1) {
        if (matchSegments(pattern.slice(1), name.slice(index))) {
          return true;
        }
      }
      return false;
    }
    if (name.length === 0) {
      return false;
    }
    if (!matchSegment(pattern[0], name[0])) {
      return false;
    }
    pattern = pattern.slice(1);
    name = name.slice(1);
  }
  return name.length === 0;
}

function matchSegment(pattern, name) {
  const regex = new RegExp(
    `^${pattern
      .split("*")
      .map((part) => part.replace(/[.+^${}()|[\]\\]/g, "\\$&"))
      .join(".*")}$`,
  );
  return regex.test(name);
}

// resolveAreaPatterns expands @area references into a flat pattern list.
export function resolveAreaPatterns(areas, name, stack = new Set()) {
  if (stack.has(name)) {
    throw new Error(`area ${name} has a cyclic reference`);
  }
  stack.add(name);
  const patterns = areas[name] ?? [];
  const resolved = [];
  for (const pattern of patterns) {
    const trimmed = pattern.trim();
    if (!trimmed.startsWith("@")) {
      resolved.push(trimmed);
      continue;
    }
    const reference = trimmed.slice(1);
    if (!(reference in areas)) {
      throw new Error(`area ${name} references unknown area ${reference}`);
    }
    resolved.push(...resolveAreaPatterns(areas, reference, stack));
  }
  stack.delete(name);
  return resolved;
}

// classifyAreas maps changed files onto the configured areas. Files that no area
// claims mark every area as changed so nothing is skipped by accident.
export function classifyAreas(areas, files) {
  const names = Object.keys(areas).sort();
  const resolved = new Map();
  for (const name of names) {
    resolved.set(name, resolveAreaPatterns(areas, name));
  }
  const result = { areas: {}, unclassified: [] };
  for (const name of names) {
    result.areas[name] = false;
  }
  for (const file of files) {
    let classified = false;
    for (const name of names) {
      const matched = matchPatterns(resolved.get(name), file);
      if (matched.any) {
        classified = true;
      }
      if (matched.matched) {
        result.areas[name] = true;
      }
    }
    if (!classified) {
      result.unclassified.push(file);
    }
  }
  if (result.unclassified.length > 0) {
    for (const name of names) {
      result.areas[name] = true;
    }
  }
  return result;
}

function matchPatterns(patterns, file) {
  let matched = false;
  let any = false;
  for (const pattern of patterns) {
    if (pattern.startsWith("!")) {
      if (matchGlob(pattern.slice(1), file)) {
        matched = false;
        any = true;
      }
      continue;
    }
    if (matchGlob(pattern, file)) {
      matched = true;
      any = true;
    }
  }
  return { matched, any };
}

// changedFiles lists the paths that differ between two revisions.
export function changedFiles(root, base, head = "HEAD") {
  const output = execFileSync("git", ["diff", "--name-only", `${base}...${head}`], {
    cwd: root,
    encoding: "utf8",
  });
  return output
    .split("\n")
    .map((line) => line.trim())
    .filter((line) => line !== "")
    .sort();
}

// PKCS8 prefix of an Ed25519 raw seed.
const PKCS8_ED25519_PREFIX = Buffer.from("302e020100300506032b657004220420", "hex");

// decodeSigningKey turns a base64 seed or a base64 PKCS#8 PEM into a key object.
export function decodeSigningKey(encoded) {
  const raw = Buffer.from(String(encoded).trim(), "base64");
  if (raw.length === 32) {
    return crypto.createPrivateKey({
      key: Buffer.concat([PKCS8_ED25519_PREFIX, raw]),
      format: "der",
      type: "pkcs8",
    });
  }
  if (raw.subarray(0, 1).toString() === "-") {
    return crypto.createPrivateKey({ key: raw.toString("utf8"), format: "pem" });
  }
  throw new Error("signing key must be a base64 encoded seed or PKCS#8 PEM");
}

// encodePublicKey returns the base64 raw public key of a private key.
export function encodePublicKey(privateKey) {
  const der = crypto.createPublicKey(privateKey).export({ format: "der", type: "spki" });
  return der.subarray(der.length - 32).toString("base64");
}

// keyId derives the short identifier of a signing key.
export function keyId(publicKeyBase64) {
  return crypto.createHash("sha256").update(Buffer.from(publicKeyBase64, "base64")).digest("hex").slice(0, 16);
}

// signPayload signs a payload and returns the signature envelope.
export function signPayload(privateKey, publicKeyBase64, payload) {
  const signature = crypto.sign(null, Buffer.from(payload), privateKey);
  return {
    algorithm: "ed25519",
    key_id: keyId(publicKeyBase64),
    signature: signature.toString("base64"),
  };
}
