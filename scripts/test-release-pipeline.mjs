import assert from "node:assert/strict";
import crypto from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";

import {
  classifyAreas,
  compareVersions,
  matchGlob,
  renderTemplate,
  resolveVersion,
} from "./release-lib.mjs";
import { artifactURL, buildFeed, signFeed } from "./release-feed.mjs";
import { buildMatrix } from "./release-plan.mjs";

const MANIFEST = {
  product: { id: "flanker" },
  version: { file: "wails.json", path: "info.productVersion" },
  channels: [
    { id: "stable", default: true },
    { id: "beta", prerelease: true },
  ],
  release_source: { type: "github", repository: "HouByte/flanker", tag_prefix: "v" },
  targets: [
    {
      id: "windows-amd64",
      os: "windows",
      arch: "amd64",
      component: "desktop",
      channels: ["stable", "beta"],
      build: { runner: "windows-2022", toolchains: ["go@1.27.x", "node@24"], steps: [] },
      package: { format: "msi", entry: "flanker.exe", artifact: "flanker-${version}-windows-amd64.msi" },
    },
    {
      id: "linux-amd64",
      os: "linux",
      arch: "amd64",
      component: "server",
      channels: ["stable", "beta"],
      build: { runner: "ubuntu-24.04", toolchains: ["go@1.27.x"], steps: [] },
      package: { format: "tar.gz", entry: "flanker-server", artifact: "flanker-server-${version}-linux-amd64.tar.gz" },
    },
  ],
};

function releaseDocument(targetId, version, os, arch, builtAt) {
  return {
    schema_version: 1,
    product_id: "flanker",
    target_id: targetId,
    component: "desktop",
    version,
    os,
    arch,
    package: { name: `flanker-${version}-windows-amd64.msi`, format: "msi", sha256: "a".repeat(64), size: 10 },
    entrypoint: "flanker.exe",
    commit: { sha: "b".repeat(40), short: "b".repeat(12), date: "2026-12-28T00:00:00Z" },
    built_at: builtAt,
    signing: { required: false, verified: false },
  };
}

function manifestRoot(version) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "flanker-release-plan-"));
  fs.writeFileSync(path.join(root, "wails.json"), JSON.stringify({ info: { productVersion: version } }));
  return root;
}

test("resolveVersion accepts a matching release tag", () => {
  const root = manifestRoot("1.2.3");
  const version = resolveVersion({
    manifest: MANIFEST,
    root,
    env: {},
    tag: "v1.2.3",
    version: "1.2.3",
  });
  assert.equal(version, "1.2.3");
});

test("resolveVersion rejects a tag that differs from the explicit version", () => {
  const root = manifestRoot("1.2.3");
  assert.throws(
    () => resolveVersion({ manifest: MANIFEST, root, env: {}, tag: "v1.2.3", version: "1.2.4" }),
    /does not match/,
  );
});

test("compareVersions orders releases by precedence", () => {
  assert.equal(compareVersions("0.0.5", "0.0.4"), 1);
  assert.equal(compareVersions("0.0.4", "0.0.5"), -1);
  assert.equal(compareVersions("1.0.0", "1.0.0"), 0);
  assert.equal(compareVersions("0.0.5-beta.1", "0.0.5"), -1);
});

test("matchGlob keeps single stars inside one segment", () => {
  assert.equal(matchGlob("internal/**", "internal/updater/updater.go"), true);
  assert.equal(matchGlob("internal/*", "internal/updater/updater.go"), false);
  assert.equal(matchGlob("*.md", "docs/release.md"), false);
  assert.equal(matchGlob("docs/**", "docs/release.md"), true);
});

test("classifyAreas honours exclusions and area references", () => {
  const areas = {
    backend: ["internal/**", "cmd/**", "go.mod"],
    docs: ["docs/**", "*.md"],
    desktop: ["@backend", "@frontend", "build/**"],
    frontend: ["frontend/**"],
  };
  const report = classifyAreas(areas, ["internal/updater/updater.go", "frontend/src/App.tsx"]);
  assert.equal(report.areas.backend, true);
  assert.equal(report.areas.frontend, true);
  assert.equal(report.areas.desktop, true);
  assert.equal(report.areas.docs, false);
  assert.deepEqual(report.unclassified, []);
});

test("classifyAreas marks every area when a file belongs to none", () => {
  const report = classifyAreas({ backend: ["internal/**"], docs: ["docs/**"] }, ["Makefile"]);
  assert.equal(report.areas.backend, true);
  assert.equal(report.areas.docs, true);
  assert.deepEqual(report.unclassified, ["Makefile"]);
});

test("buildFeed sorts targets and resolves the download address", () => {
  const releases = [
    releaseDocument("windows-amd64", "1.2.3", "windows", "amd64", "2026-12-28T05:57:45Z"),
    releaseDocument("linux-amd64", "1.2.3", "linux", "amd64", "2026-12-28T05:54:04Z"),
  ];
  const feed = buildFeed({ manifest: MANIFEST, releases, channel: "stable", version: "1.2.3" });
  assert.equal(feed.schema_version, 1);
  assert.equal(feed.product_id, "flanker");
  assert.equal(feed.channel, "stable");
  assert.equal(feed.releases.length, 1);
  assert.deepEqual(feed.releases[0].targets.map((target) => target.target_id), ["linux-amd64", "windows-amd64"]);
  assert.equal(
    feed.releases[0].targets[1].url,
    "https://github.com/HouByte/flanker/releases/download/v1.2.3/flanker-1.2.3-windows-amd64.msi",
  );
});

test("buildFeed refuses a prerelease in a stable channel", () => {
  const releases = [releaseDocument("windows-amd64", "1.2.3-beta.1", "windows", "amd64", "2026-12-28T05:57:45Z")];
  assert.throws(
    () => buildFeed({ manifest: MANIFEST, releases, channel: "stable", version: "1.2.3-beta.1" }),
    /prerelease/,
  );
});

test("artifactURL renders the base url version placeholder", () => {
  const release = releaseDocument("windows-amd64", "1.2.3", "windows", "amd64", "2026-12-28T05:57:45Z");
  assert.equal(
    artifactURL({ manifest: MANIFEST, release, version: "1.2.3", baseUrl: "https://dl.example.test/${version}" }),
    "https://dl.example.test/1.2.3/flanker-1.2.3-windows-amd64.msi",
  );
});

test("signFeed produces a verifiable ed25519 signature", () => {
  const { publicKey, privateKey } = crypto.generateKeyPairSync("ed25519");
  const der = privateKey.export({ format: "der", type: "pkcs8" });
  const seed = der.subarray(16).toString("base64");
  const feed = { schema_version: 1, product_id: "flanker" };
  const { payload, envelope } = signFeed(feed, seed);
  assert.equal(envelope.algorithm, "ed25519");
  assert.ok(crypto.verify(null, Buffer.from(payload), publicKey, Buffer.from(envelope.signature, "base64")));
  assert.equal(
    crypto.verify(null, Buffer.from("tampered"), publicKey, Buffer.from(envelope.signature, "base64")),
    false,
  );
});

test("renderTemplate rejects unknown placeholders", () => {
  assert.equal(renderTemplate("flanker-${version}.msi", { version: "1.2.3" }), "flanker-1.2.3.msi");
  assert.throws(() => renderTemplate("${unknown}", {}), /not defined/);
});

test("buildMatrix derives one entry per manifest target", () => {
  const matrix = buildMatrix(MANIFEST);
  assert.equal(matrix.include.length, 2);
  assert.equal(matrix.include[0].runner, "windows-2022");
  assert.equal(matrix.include[0].go, "1.27.x");
  assert.equal(matrix.include[0].node, "24");
  assert.equal(matrix.include[1].node, "");
});
