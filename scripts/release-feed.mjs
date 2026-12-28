// Generates the update feed for one channel, verifies the release tree and signs the feed.
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";

import {
  compareVersions,
  decodeSigningKey,
  encodePublicKey,
  keyId,
  readManifest,
  renderTemplate,
  sha256File,
  signPayload,
} from "./release-lib.mjs";

// readTargetReleases loads the release document of every built target.
export function readTargetReleases(distDir) {
  const releases = [];
  for (const entry of fs.readdirSync(distDir, { withFileTypes: true }).sort((a, b) => (a.name < b.name ? -1 : 1))) {
    if (!entry.isDirectory()) {
      continue;
    }
    const document = path.join(distDir, entry.name, "RELEASE.json");
    if (!fs.existsSync(document)) {
      continue;
    }
    releases.push(JSON.parse(fs.readFileSync(document, "utf8")));
  }
  return releases;
}

// verifyTargetRelease checks that a built target matches the manifest and its artifact.
export function verifyTargetRelease({ manifest, release, distDir, version }) {
  const target = (manifest.targets ?? []).find((item) => item.id === release.target_id);
  if (!target) {
    throw new Error(`release document references unknown target ${release.target_id}`);
  }
  if (release.version !== version) {
    throw new Error(`target ${target.id} has version ${release.version}, expected ${version}`);
  }
  if (release.os !== target.os || release.arch !== target.arch) {
    throw new Error(`target ${target.id} has platform ${release.os}/${release.arch}`);
  }
  const artifact = path.join(distDir, target.id, release.package.name);
  if (!fs.existsSync(artifact)) {
    throw new Error(`artifact ${release.package.name} of target ${target.id} is missing`);
  }
  const size = fs.statSync(artifact).size;
  if (size !== release.package.size) {
    throw new Error(`artifact ${release.package.name} has size ${size}, expected ${release.package.size}`);
  }
  const digest = sha256File(artifact);
  if (digest !== release.package.sha256) {
    throw new Error(`artifact ${release.package.name} has digest ${digest}, expected ${release.package.sha256}`);
  }
  return target;
}

// artifactURL resolves the published download address of one target artifact.
export function artifactURL({ manifest, release, version, baseUrl }) {
  const name = release.package.name;
  if (baseUrl) {
    const rendered = renderTemplate(baseUrl, { version });
    const parsed = new URL(rendered);
    if (parsed.protocol !== "https:" || parsed.host === "") {
      throw new Error(`base URL ${baseUrl} must render to an https URL`);
    }
    return `${rendered.replace(/\/+$/, "")}/${encodeURIComponent(name)}`;
  }
  const source = manifest.release_source;
  if (!source || source.type !== "github") {
    throw new Error("release source or base URL is required to build the update feed");
  }
  const prefix = source.tag_prefix || "v";
  return `https://github.com/${source.repository}/releases/download/${prefix}${version}/${encodeURIComponent(name)}`;
}

// buildFeed groups the built targets into the channel update feed.
export function buildFeed({ manifest, releases, channel, version, baseUrl = "" }) {
  const channelConfig = (manifest.channels ?? []).find((item) => item.id === channel);
  if (!channelConfig) {
    throw new Error(`unknown channel ${channel}`);
  }
  const byVersion = new Map();
  for (const release of releases) {
    const target = (manifest.targets ?? []).find((item) => item.id === release.target_id);
    if (!target || !(target.channels ?? []).includes(channel)) {
      continue;
    }
    if (release.version.includes("-") && !channelConfig.prerelease) {
      throw new Error(`prerelease ${release.version} cannot be published to channel ${channel}`);
    }
    const entry = byVersion.get(release.version) ?? {
      version: release.version,
      released_at: release.built_at,
      targets: [],
    };
    entry.targets.push({
      target_id: release.target_id,
      os: release.os,
      arch: release.arch,
      url: artifactURL({ manifest, release, version: release.version, baseUrl }),
      sha256: release.package.sha256,
      size: release.package.size,
    });
    byVersion.set(release.version, entry);
  }
  if (byVersion.size === 0) {
    throw new Error(`no release target participates in channel ${channel}`);
  }
  const feedReleases = [...byVersion.values()];
  for (const entry of feedReleases) {
    entry.targets.sort((left, right) =>
      left.os === right.os ? (left.arch < right.arch ? -1 : 1) : left.os < right.os ? -1 : 1,
    );
  }
  feedReleases.sort((left, right) => compareVersions(right.version, left.version));
  return {
    schema_version: 1,
    product_id: manifest.product.id,
    channel,
    generated_at: new Date().toISOString().replace(/\.\d{3}Z$/, "Z"),
    releases: feedReleases,
  };
}

// writeRootChecksums writes the checksum file of every published artifact.
export function writeRootChecksums(distDir) {
  const lines = [];
  for (const entry of fs.readdirSync(distDir, { withFileTypes: true }).sort((a, b) => (a.name < b.name ? -1 : 1))) {
    if (!entry.isDirectory()) {
      continue;
    }
    for (const file of fs.readdirSync(path.join(distDir, entry.name)).sort()) {
      lines.push(`${sha256File(path.join(distDir, entry.name, file))}  ${entry.name}/${file}`);
    }
  }
  fs.writeFileSync(path.join(distDir, "SHA256SUMS"), `${lines.join("\n")}\n`, { mode: 0o600 });
  return lines.length;
}

// signFeed signs the feed document with the release signing key.
export function signFeed(feed, encodedKey) {
  const privateKey = decodeSigningKey(encodedKey);
  const publicKey = encodePublicKey(privateKey);
  const payload = `${JSON.stringify(feed, null, 2)}\n`;
  const envelope = signPayload(privateKey, publicKey, payload);
  return { payload, envelope, publicKey, keyId: keyId(publicKey) };
}

function parseArgs(argv) {
  const options = {
    manifest: "release/product.yaml",
    dist: "release-dist",
    channel: "stable",
    version: "",
    baseUrl: "",
    key: "",
  };
  for (let index = 0; index < argv.length; index += 1) {
    const argument = argv[index];
    const value = () => {
      index += 1;
      if (index >= argv.length) {
        throw new Error(`option ${argument} requires a value`);
      }
      return argv[index];
    };
    switch (argument) {
      case "--manifest":
        options.manifest = value();
        break;
      case "--dist":
        options.dist = value();
        break;
      case "--channel":
        options.channel = value();
        break;
      case "--version":
        options.version = value();
        break;
      case "--base-url":
        options.baseUrl = value();
        break;
      case "--key":
        options.key = value();
        break;
      default:
        throw new Error(`unknown option: ${argument}`);
    }
  }
  return options;
}

if (process.argv[1] && process.argv[1].endsWith("release-feed.mjs")) {
  try {
    const options = parseArgs(process.argv.slice(2));
    if (!options.version) {
      throw new Error("--version is required");
    }
    const manifest = readManifest(options.manifest);
    const releases = readTargetReleases(options.dist);
    if (releases.length === 0) {
      throw new Error("no built target was found");
    }
    for (const release of releases) {
      verifyTargetRelease({ manifest, release, distDir: options.dist, version: options.version });
    }
    const feed = buildFeed({
      manifest,
      releases,
      channel: options.channel,
      version: options.version,
      baseUrl: options.baseUrl,
    });
    const encodedKey = options.key || process.env.FLANKER_UPDATE_SIGNING_KEY || "";
    if (!encodedKey) {
      throw new Error("the update signing key is required; set FLANKER_UPDATE_SIGNING_KEY");
    }
    const { payload, envelope } = signFeed(feed, encodedKey);
    const feedPath = path.join(options.dist, `update-${options.channel}.json`);
    fs.writeFileSync(feedPath, payload, { mode: 0o600 });
    fs.writeFileSync(`${feedPath}.sig`, `${JSON.stringify(envelope, null, 2)}\n`, { mode: 0o600 });
    const written = writeRootChecksums(options.dist);
    console.log(`wrote ${path.basename(feedPath)} for channel ${options.channel} (${releases.length} targets, ${written} checksums)`);
  } catch (error) {
    console.error(`release feed generation failed: ${error instanceof Error ? error.message : String(error)}`);
    process.exit(1);
  }
}

