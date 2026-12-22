import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(scriptDir, "..");

function toPosix(value) {
  return value.split(path.sep).join("/");
}

function resolveInside(root, relativePath, label) {
  if (typeof relativePath !== "string" || relativePath.length === 0 || path.isAbsolute(relativePath)) {
    throw new Error(`${label} must be a relative path`);
  }
  const normalized = relativePath.replaceAll("\\", "/");
  if (normalized.split("/").some((part) => part === "..")) {
    throw new Error(`${label} escapes its base directory: ${relativePath}`);
  }
  const resolved = path.resolve(root, ...normalized.split("/"));
  const rootPrefix = root.endsWith(path.sep) ? root : root + path.sep;
  if (resolved !== root && !resolved.startsWith(rootPrefix)) {
    throw new Error(`${label} escapes its base directory: ${relativePath}`);
  }
  return resolved;
}

export function sha256File(filePath) {
  const stat = fs.statSync(filePath);
  if (!stat.isFile()) {
    throw new Error(`expected a regular file: ${filePath}`);
  }
  return crypto.createHash("sha256").update(fs.readFileSync(filePath)).digest("hex");
}

function findReleaseDirs(root, depth = 0) {
  if (depth > 3) {
    return [];
  }
  const found = [];
  for (const entry of fs.readdirSync(root, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
    if (!entry.isDirectory() || entry.name.endsWith(".app")) {
      continue;
    }
    const dir = path.join(root, entry.name);
    if (fs.existsSync(path.join(dir, "RELEASE.json"))) {
      found.push(dir);
      continue;
    }
    found.push(...findReleaseDirs(dir, depth + 1));
  }
  return found;
}

function parseChecksumFile(filePath, baseDir) {
  if (!fs.existsSync(filePath)) {
    throw new Error(`checksum file is missing: ${filePath}`);
  }
  const entries = new Map();
  const lines = fs.readFileSync(filePath, "utf8").split(/\r?\n/);
  for (let index = 0; index < lines.length; index += 1) {
    const line = lines[index];
    if (line === "") {
      continue;
    }
    const match = /^([0-9a-f]{64})  (.+)$/.exec(line);
    if (!match) {
      throw new Error(`${filePath}:${index + 1}: invalid SHA256SUMS line`);
    }
    const [, expectedHash, relativePath] = match;
    const normalized = relativePath.replaceAll("\\", "/");
    if (entries.has(normalized)) {
      throw new Error(`${filePath}:${index + 1}: duplicate entry ${normalized}`);
    }
    const target = resolveInside(baseDir, normalized, `${filePath}:${index + 1}`);
    const actualHash = sha256File(target);
    if (actualHash !== expectedHash) {
      throw new Error(`${filePath}: hash mismatch for ${normalized}`);
    }
    entries.set(normalized, expectedHash);
  }
  return entries;
}

function readReleaseMetadata(dir) {
  const metadataPath = path.join(dir, "RELEASE.json");
  const metadata = JSON.parse(fs.readFileSync(metadataPath, "utf8"));
  const requiredStrings = [
    "version",
    "component",
    "os",
    "arch",
    "artifact",
    "artifact_sha256",
    "commit",
    "commit_full",
    "commit_date",
    "go_version",
    "node_version",
  ];
  for (const key of requiredStrings) {
    if (typeof metadata[key] !== "string" || metadata[key].trim() === "") {
      throw new Error(`${metadataPath}: missing ${key}`);
    }
  }
  if (metadata.archive !== undefined && (typeof metadata.archive !== "string" || metadata.archive.trim() === "")) {
    throw new Error(`${metadataPath}: invalid archive`);
  }
  if (metadata.archive !== undefined && (typeof metadata.archive_sha256 !== "string" || !/^[0-9a-f]{64}$/.test(metadata.archive_sha256))) {
    throw new Error(`${metadataPath}: invalid archive_sha256`);
  }
  if (!/^[0-9a-f]{64}$/.test(metadata.artifact_sha256)) {
    throw new Error(`${metadataPath}: invalid artifact_sha256`);
  }
  if (!/^[0-9a-f]{40}$/.test(metadata.commit_full)) {
    throw new Error(`${metadataPath}: invalid commit_full`);
  }
  if (metadata.commit !== metadata.commit_full.slice(0, 12)) {
    throw new Error(`${metadataPath}: short commit does not match commit_full`);
  }
  if (metadata.commit_date === "unknown" || Number.isNaN(Date.parse(metadata.commit_date))) {
    throw new Error(`${metadataPath}: invalid commit_date`);
  }
  return metadata;
}

function assertDirectoryIdentity(dir, metadata, distRoot) {
  if (metadata.component === "flanker-server") {
    const parentName = `flanker-server-${metadata.version}`;
    const currentName = `${metadata.os}-${metadata.arch}`;
    if (path.basename(path.dirname(dir)) !== parentName || path.basename(dir) !== currentName) {
      throw new Error(`${dir}: server directory name does not match RELEASE.json`);
    }
    return;
  }
  if (metadata.component === "flanker-desktop") {
    const expectedName = `flanker-${metadata.version}-${metadata.os}-${metadata.arch}`;
    if (path.basename(dir) !== expectedName) {
      throw new Error(`${dir}: desktop directory name does not match RELEASE.json`);
    }
    return;
  }
  throw new Error(`${dir}: unsupported component ${metadata.component}`);
}

function expectedRootPaths(distRoot, dir, metadata) {
  const metadataEntry = toPosix(path.relative(distRoot, path.join(dir, "RELEASE.json")));
  const artifactPath = resolveInside(dir, metadata.artifact, `${dir}: artifact`);
  const artifactEntry = toPosix(path.relative(distRoot, artifactPath));
  const entries = [
    { relative: metadataEntry, hash: sha256File(path.join(dir, "RELEASE.json")) },
    { relative: artifactEntry, hash: metadata.artifact_sha256 },
  ];
  if (metadata.archive !== undefined) {
    const archiveInDir = resolveInside(dir, metadata.archive, `${dir}: archive`);
    entries.push({
      relative: toPosix(path.relative(distRoot, archiveInDir)),
      hash: metadata.archive_sha256,
    });
    const topArchive = path.join(distRoot, metadata.archive);
    if (fs.existsSync(topArchive)) {
      entries.push({
        relative: toPosix(path.relative(distRoot, topArchive)),
        hash: metadata.archive_sha256,
      });
    }
  }
  return entries;
}

export function writeRootReleaseChecksums(distDir) {
  const distRoot = path.resolve(distDir);
  const releaseDirs = findReleaseDirs(distRoot);
  if (releaseDirs.length === 0) {
    throw new Error(`no RELEASE.json under ${distRoot}`);
  }
  const entries = new Map();
  for (const dir of releaseDirs) {
    const metadata = readReleaseMetadata(dir);
    assertDirectoryIdentity(dir, metadata, distRoot);
    for (const entry of expectedRootPaths(distRoot, dir, metadata)) {
      const target = resolveInside(distRoot, entry.relative, "root checksum path");
      if (!fs.existsSync(target)) {
        throw new Error(`missing release file: ${entry.relative}`);
      }
      entries.set(entry.relative, sha256File(target));
    }
  }
  const lines = [...entries.entries()]
    .sort(([left], [right]) => left.localeCompare(right))
    .map(([relative, hash]) => `${hash}  ${relative}`);
  fs.writeFileSync(path.join(distRoot, "SHA256SUMS"), `${lines.join("\n")}\n`, { mode: 0o600 });
  return { entries: lines.length, releaseDirs };
}

export function verifyReleaseArtifacts({ distDir, expectedVersion, expectedCommit } = {}) {
  const distRoot = path.resolve(distDir ?? path.join(repoRoot, "dist"));
  if (!fs.existsSync(distRoot)) {
    throw new Error(`release dist directory is missing: ${distRoot}`);
  }
  const version =
    expectedVersion ??
    JSON.parse(fs.readFileSync(path.join(repoRoot, "wails.json"), "utf8")).info.productVersion;
  const commit =
    expectedCommit ??
    execFileSync("git", ["rev-parse", "HEAD"], { cwd: repoRoot, encoding: "utf8" }).trim();
  if (!/^[0-9a-f]{40}$/.test(commit)) {
    throw new Error(`expected commit must be a full 40-character SHA, got ${commit}`);
  }
  const releaseDirs = findReleaseDirs(distRoot);
  if (releaseDirs.length === 0) {
    throw new Error(`no RELEASE.json under ${distRoot}`);
  }
  const rootSums = parseChecksumFile(path.join(distRoot, "SHA256SUMS"), distRoot);

  for (const dir of releaseDirs) {
    const metadata = readReleaseMetadata(dir);
    assertDirectoryIdentity(dir, metadata, distRoot);
    if (metadata.version !== version) {
      throw new Error(`${dir}: version ${metadata.version} does not match ${version}`);
    }
    if (metadata.commit_full !== commit || metadata.commit !== commit.slice(0, 12)) {
      throw new Error(`${dir}: commit does not match current HEAD ${commit}`);
    }

    const artifactPath = resolveInside(dir, metadata.artifact, `${dir}: artifact`);
    if (sha256File(artifactPath) !== metadata.artifact_sha256) {
      throw new Error(`${dir}: artifact hash does not match RELEASE.json`);
    }
    const childSums = parseChecksumFile(path.join(dir, "SHA256SUMS"), dir);
    if (childSums.get(metadata.artifact) !== metadata.artifact_sha256) {
      throw new Error(`${dir}: SHA256SUMS does not pin the artifact hash`);
    }
    if (metadata.archive !== undefined) {
      const archivePath = resolveInside(dir, metadata.archive, `${dir}: archive`);
      if (sha256File(archivePath) !== metadata.archive_sha256) {
        throw new Error(`${dir}: archive hash does not match RELEASE.json`);
      }
      if (childSums.get(metadata.archive) !== metadata.archive_sha256) {
        throw new Error(`${dir}: SHA256SUMS does not pin the archive hash`);
      }
      const topArchive = path.join(distRoot, metadata.archive);
      if (fs.existsSync(topArchive) && sha256File(topArchive) !== metadata.archive_sha256) {
        throw new Error(`${distRoot}: top-level archive hash does not match RELEASE.json`);
      }
    }
    for (const expected of expectedRootPaths(distRoot, dir, metadata)) {
      if (rootSums.get(expected.relative) !== expected.hash) {
        throw new Error(`${distRoot}: SHA256SUMS is missing or mismatched for ${expected.relative}`);
      }
    }
  }
  return { releaseDirs: releaseDirs.length, files: rootSums.size };
}

function parseCLI(argv) {
  let write = false;
  let distDir = path.join(repoRoot, "dist");
  for (const arg of argv) {
    if (arg === "--write") {
      write = true;
    } else if (arg.startsWith("-")) {
      throw new Error(`unknown option: ${arg}`);
    } else {
      distDir = path.resolve(arg);
    }
  }
  return { write, distDir };
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  try {
    const { write, distDir } = parseCLI(process.argv.slice(2));
    if (write) {
      const written = writeRootReleaseChecksums(distDir);
      console.log(`wrote SHA256SUMS for ${written.entries} files across ${written.releaseDirs.length} release targets`);
    }
    const verified = verifyReleaseArtifacts({ distDir });
    console.log(`release artifacts verified: ${verified.releaseDirs} targets, ${verified.files} files`);
  } catch (error) {
    console.error(`release artifact verification failed: ${error instanceof Error ? error.message : String(error)}`);
    process.exit(1);
  }
}
