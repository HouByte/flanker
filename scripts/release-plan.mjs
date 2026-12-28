// Resolves the release version and derives the build matrix from the manifest.
import { readManifest, resolveVersion } from "./release-lib.mjs";

// toolchainVersion extracts one toolchain version from the manifest entry.
export function toolchainVersion(toolchains, name) {
  for (const entry of toolchains ?? []) {
    const [tool, version] = String(entry).split("@");
    if (tool === name) {
      return version ?? "";
    }
  }
  return "";
}

// buildMatrix derives the build matrix from the manifest targets.
export function buildMatrix(manifest) {
  const include = [];
  for (const target of manifest.targets ?? []) {
    include.push({
      id: target.id,
      runner: target.build?.runner ?? "ubuntu-24.04",
      go: toolchainVersion(target.build?.toolchains, "go"),
      node: toolchainVersion(target.build?.toolchains, "node"),
      os: target.os,
      arch: target.arch,
      component: target.component,
    });
  }
  if (include.length === 0) {
    throw new Error("manifest declares no release targets");
  }
  return { include };
}

function parseArgs(argv) {
  const options = {
    manifest: "release/product.yaml",
    root: ".",
    version: "",
    tag: "",
    githubOutput: false,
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
      case "--version":
        options.version = value();
        break;
      case "--tag":
        options.tag = value();
        break;
      case "--github-output":
        options.githubOutput = true;
        break;
      default:
        throw new Error(`unknown option: ${argument}`);
    }
  }
  return options;
}

if (process.argv[1] && process.argv[1].endsWith("release-plan.mjs")) {
  try {
    const options = parseArgs(process.argv.slice(2));
    const manifest = readManifest(options.manifest);
    const version = resolveVersion({
      manifest,
      root: options.root,
      version: options.version,
      tag: options.tag,
    });
    const matrix = buildMatrix(manifest);
    const report = [
      `version=${version}`,
      `matrix=${JSON.stringify(matrix)}`,
    ].join("\n");
    if (options.githubOutput) {
      process.stdout.write(`${report}\n`);
    } else {
      console.log(version);
    }
  } catch (error) {
    console.error(`release planning failed: ${error instanceof Error ? error.message : String(error)}`);
    process.exit(1);
  }
}
