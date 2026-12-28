// Builds one release target and writes its release metadata.
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

import { gitCommitInfo, readManifest, renderTemplate, sha256File } from "./release-lib.mjs";

// runCommand executes one manifest command inside the given directory.
export function runCommand(command, { cwd, env }) {
  if (!Array.isArray(command) || command.length === 0) {
    throw new Error("command is empty");
  }
  execFileSync(command[0], command.slice(1), { cwd, env, stdio: "inherit" });
}

// assemblePayload copies the declared build outputs into the payload directory.
export function assemblePayload(root, payloadDir, outputs, variables) {
  for (const output of outputs ?? []) {
    const from = path.join(root, renderTemplate(output.from, variables));
    const to = renderTemplate(output.to, variables);
    const relative = to.startsWith("payload/") ? to.slice("payload/".length) : to;
    if (relative === "" || path.isAbsolute(relative) || relative.split("/").includes("..")) {
      throw new Error(`build output ${to} escapes the payload directory`);
    }
    const destination = path.join(payloadDir, relative);
    fs.mkdirSync(path.dirname(destination), { recursive: true });
    fs.cpSync(from, destination, { recursive: true });
  }
}

// packPayload writes the payload directory as a compressed tarball.
export function packPayload(payloadDir, artifactPath) {
  fs.mkdirSync(path.dirname(artifactPath), { recursive: true });
  execFileSync("tar", ["-czf", artifactPath, "-C", path.dirname(payloadDir), path.basename(payloadDir)], {
    stdio: "inherit",
  });
}

// missingSigningEnvironment lists the signing variables that are not set.
export function missingSigningEnvironment(signing, env) {
  return (signing?.requires_env ?? []).filter((name) => !env[name]);
}

// buildTarget builds one target and writes its metadata into the dist directory.
export function buildTarget({ manifest, root, distDir, targetId, version, env = process.env }) {
  const target = (manifest.targets ?? []).find((item) => item.id === targetId);
  if (!target) {
    throw new Error(`unknown release target ${targetId}`);
  }
  const variables = {
    version,
    product_id: manifest.product?.id ?? "",
    target_id: target.id,
  };
  const workDir = fs.mkdtempSync(path.join(os.tmpdir(), "flanker-release-"));
  fs.chmodSync(workDir, 0o700);
  const payloadDir = path.join(workDir, "payload");
  fs.mkdirSync(payloadDir, { recursive: true });

  const buildEnv = {
    ...env,
    FLANKER_VERSION: version,
    FLANKER_WORK_DIR: workDir,
  };
  for (const step of target.build?.steps ?? []) {
    const command = (step.command ?? []).map((argument) => renderTemplate(String(argument), variables));
    runCommand(command, {
      cwd: step.working_directory
        ? path.join(root, step.working_directory)
        : root,
      env: { ...buildEnv, ...(step.env ?? {}) },
    });
  }

  const artifactName = renderTemplate(target.package.artifact, variables);
  const targetDir = path.join(distDir, target.id);
  fs.mkdirSync(targetDir, { recursive: true });
  const artifactPath = path.join(targetDir, artifactName);

  if (target.outputs) {
    assemblePayload(root, payloadDir, target.outputs, variables);
    const entry = path.join(payloadDir, target.package.entry);
    if (!fs.existsSync(entry)) {
      throw new Error(`package entry ${target.package.entry} is missing from the payload`);
    }
    packPayload(payloadDir, artifactPath);
  } else {
    const source = path.join(root, renderTemplate(target.package.source, variables));
    if (!fs.existsSync(source)) {
      throw new Error(`package source ${source} does not exist`);
    }
    fs.copyFileSync(source, artifactPath);
  }

  const signing = target.signing ?? {};
  const missing = missingSigningEnvironment(signing, buildEnv);
  let signingVerified = false;
  if (missing.length === 0 && (signing.commands?.length || signing.post_commands?.length)) {
    const signingEnv = { ...buildEnv, FLANKER_ARTIFACT: artifactPath };
    for (const step of [...(signing.commands ?? []), ...(signing.post_commands ?? [])]) {
      const command = (step.command ?? []).map((argument) => renderTemplate(String(argument), variables));
      runCommand(command, {
        cwd: step.working_directory ? path.join(workDir, step.working_directory) : workDir,
        env: signingEnv,
      });
    }
    signingVerified = true;
  } else if (signing.required) {
    throw new Error(`target ${target.id} requires signing but ${missing.join(", ")} is missing`);
  }

  const commit = gitCommitInfo(root);
  const release = {
    schema_version: 1,
    product_id: manifest.product.id,
    target_id: target.id,
    component: target.component,
    version,
    os: target.os,
    arch: target.arch,
    package: {
      name: artifactName,
      format: target.package.format,
      sha256: sha256File(artifactPath),
      size: fs.statSync(artifactPath).size,
    },
    entrypoint: target.outputs ? `payload/${target.package.entry}` : target.package.entry,
    commit: { sha: commit.sha, short: commit.short, date: commit.date },
    built_at: new Date().toISOString().replace(/\.\d{3}Z$/, "Z"),
    build: {
      go_version: process.env.GO_VERSION || "",
      node_version: process.env.NODE_VERSION || "",
    },
    signing: { required: Boolean(signing.required), verified: signingVerified },
  };
  fs.writeFileSync(path.join(targetDir, "RELEASE.json"), `${JSON.stringify(release, null, 2)}\n`, {
    mode: 0o600,
  });
  const checksums = [
    `${release.package.sha256}  ${artifactName}`,
    `${sha256File(path.join(targetDir, "RELEASE.json"))}  RELEASE.json`,
  ].sort();
  fs.writeFileSync(path.join(targetDir, "SHA256SUMS"), `${checksums.join("\n")}\n`, { mode: 0o600 });
  fs.rmSync(workDir, { recursive: true, force: true });
  return release;
}

function parseArgs(argv) {
  const options = {
    manifest: "release/product.yaml",
    root: ".",
    dist: "release-dist",
    target: "",
    version: "",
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
      case "--root":
        options.root = value();
        break;
      case "--dist":
        options.dist = value();
        break;
      case "--target":
        options.target = value();
        break;
      case "--version":
        options.version = value();
        break;
      default:
        throw new Error(`unknown option: ${argument}`);
    }
  }
  if (!options.target) {
    throw new Error("--target is required");
  }
  if (!options.version) {
    throw new Error("--version is required");
  }
  return options;
}

if (process.argv[1] && process.argv[1].endsWith("release-build.mjs")) {
  try {
    const options = parseArgs(process.argv.slice(2));
    const manifest = readManifest(options.manifest);
    const release = buildTarget({
      manifest,
      root: path.resolve(options.root),
      distDir: path.resolve(options.dist),
      targetId: options.target,
      version: options.version,
    });
    console.log(`built ${release.target_id} ${release.package.name} (${release.package.size} bytes)`);
  } catch (error) {
    console.error(`release build failed: ${error instanceof Error ? error.message : String(error)}`);
    process.exit(1);
  }
}
