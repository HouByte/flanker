import assert from "node:assert/strict";
import crypto from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";

import {
  sha256File,
  verifyReleaseArtifacts,
  writeRootReleaseChecksums,
} from "./verify-release-artifacts.mjs";

const VERSION = "1.2.3";
const COMMIT = "abcdef0123456789abcdef0123456789abcdef01";
const COMMIT_DATE = "2026-12-23T00:00:00Z";

function writeFile(filePath, content) {
  fs.mkdirSync(path.dirname(filePath), { recursive: true });
  fs.writeFileSync(filePath, content, { mode: 0o600 });
  return sha256File(filePath);
}

function createReleaseFixture() {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "flanker-release-artifacts-"));
  const dist = path.join(root, "dist");
  const windowsDir = path.join(dist, `flanker-${VERSION}-windows-amd64`);
  const windowsArtifact = path.join(windowsDir, "flanker.exe");
  const windowsHash = writeFile(windowsArtifact, Buffer.from("windows executable payload"));
  fs.writeFileSync(
    path.join(windowsDir, "RELEASE.json"),
    JSON.stringify({
      version: VERSION,
      component: "flanker-desktop",
      os: "windows",
      arch: "amd64",
      artifact: "flanker.exe",
      artifact_sha256: windowsHash,
      commit: COMMIT.slice(0, 12),
      commit_full: COMMIT,
      commit_date: COMMIT_DATE,
      go_version: "go1.27.5",
      node_version: "v26.4.0",
    }, null, 2) + "\n",
    { mode: 0o600 },
  );
  fs.writeFileSync(path.join(windowsDir, "SHA256SUMS"), `${windowsHash}  flanker.exe\n`, { mode: 0o600 });

  const macDir = path.join(dist, `flanker-${VERSION}-macos-arm64`);
  const macArtifact = path.join(macDir, "flanker.app", "Contents", "MacOS", "flanker");
  const macHash = writeFile(macArtifact, Buffer.from("mac executable payload"));
  const archiveName = `flanker-${VERSION}-macos-arm64.zip`;
  const archiveInDir = path.join(macDir, archiveName);
  const archiveHash = writeFile(archiveInDir, Buffer.from("mac archive payload"));
  writeFile(path.join(dist, archiveName), Buffer.from("mac archive payload"));
  fs.writeFileSync(
    path.join(macDir, "RELEASE.json"),
    JSON.stringify({
      version: VERSION,
      component: "flanker-desktop",
      os: "macos",
      arch: "arm64",
      artifact: "flanker.app/Contents/MacOS/flanker",
      artifact_sha256: macHash,
      archive: archiveName,
      archive_sha256: archiveHash,
      commit: COMMIT.slice(0, 12),
      commit_full: COMMIT,
      commit_date: COMMIT_DATE,
      go_version: "go1.27.5",
      node_version: "v26.4.0",
    }, null, 2) + "\n",
    { mode: 0o600 },
  );
  fs.writeFileSync(
    path.join(macDir, "SHA256SUMS"),
    `${macHash}  flanker.app/Contents/MacOS/flanker\n${archiveHash}  ${archiveName}\n`,
    { mode: 0o600 },
  );

  writeRootReleaseChecksums(dist);
  return { root, dist, windowsArtifact, archiveInDir, archiveTop: path.join(dist, archiveName), macDir, windowsDir };
}

test("verifies release artifacts, archives, metadata, and SHA256SUMS", () => {
  const fixture = createReleaseFixture();
  const result = verifyReleaseArtifacts({
    distDir: fixture.dist,
    expectedVersion: VERSION,
    expectedCommit: COMMIT,
  });
  assert.equal(result.releaseDirs, 2);
  assert.ok(result.files >= 6);
  fs.rmSync(fixture.root, { recursive: true, force: true });
});

test("rejects a tampered artifact even when RELEASE.json was internally consistent", () => {
  const fixture = createReleaseFixture();
  fs.writeFileSync(fixture.windowsArtifact, "tampered");
  assert.throws(
    () => verifyReleaseArtifacts({ distDir: fixture.dist, expectedVersion: VERSION, expectedCommit: COMMIT }),
    /hash mismatch|artifact hash/,
  );
  fs.rmSync(fixture.root, { recursive: true, force: true });
});

test("rejects a tampered archive entry in SHA256SUMS", () => {
  const fixture = createReleaseFixture();
  fs.writeFileSync(fixture.archiveInDir, "tampered archive");
  assert.throws(
    () => verifyReleaseArtifacts({ distDir: fixture.dist, expectedVersion: VERSION, expectedCommit: COMMIT }),
    /archive hash|hash mismatch/,
  );
  fs.rmSync(fixture.root, { recursive: true, force: true });
});

test("rejects a tampered root SHA256SUMS file", () => {
  const fixture = createReleaseFixture();
  const sumsPath = path.join(fixture.dist, "SHA256SUMS");
  const firstLine = fs.readFileSync(sumsPath, "utf8").split("\n")[0];
  const [, relative] = firstLine.split("  ");
  const replacement = `${"0".repeat(64)}  ${relative}`;
  const lines = fs.readFileSync(sumsPath, "utf8").split("\n");
  lines[0] = replacement;
  fs.writeFileSync(sumsPath, lines.join("\n"));
  assert.throws(
    () => verifyReleaseArtifacts({ distDir: fixture.dist, expectedVersion: VERSION, expectedCommit: COMMIT }),
    /hash mismatch/,
  );
  fs.rmSync(fixture.root, { recursive: true, force: true });
});

test("rejects metadata with a mismatched version or commit", () => {
  const fixture = createReleaseFixture();
  assert.throws(
    () => verifyReleaseArtifacts({ distDir: fixture.dist, expectedVersion: "9.9.9", expectedCommit: COMMIT }),
    /version/,
  );

  const metadataPath = path.join(fixture.windowsDir, "RELEASE.json");
  const metadata = JSON.parse(fs.readFileSync(metadataPath, "utf8"));
  metadata.commit_full = "1".repeat(40);
  metadata.commit = metadata.commit_full.slice(0, 12);
  fs.writeFileSync(metadataPath, JSON.stringify(metadata, null, 2) + "\n");
  writeRootReleaseChecksums(fixture.dist);
  assert.throws(
    () => verifyReleaseArtifacts({ distDir: fixture.dist, expectedVersion: VERSION, expectedCommit: COMMIT }),
    /commit/,
  );
  fs.rmSync(fixture.root, { recursive: true, force: true });
});
