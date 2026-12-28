// Detects which CI areas changed between two revisions.
import fs from "node:fs";
import YAML from "yaml";

import { changedFiles, classifyAreas } from "./release-lib.mjs";

// detectAreas classifies the changed files into the configured areas.
export function detectAreas({ configPath, root, base }) {
  const config = YAML.parse(fs.readFileSync(configPath, "utf8"));
  const areas = config.areas ?? {};
  if (Object.keys(areas).length === 0) {
    throw new Error(`area config ${configPath} declares no areas`);
  }
  const files = changedFiles(root, base);
  const report = classifyAreas(areas, files);
  return {
    base,
    changed: files.length > 0,
    files,
    areas: report.areas,
    unclassified: report.unclassified,
  };
}

function parseArgs(argv) {
  const options = {
    config: "ci/areas.yaml",
    root: ".",
    base: "",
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
      case "--config":
        options.config = value();
        break;
      case "--root":
        options.root = value();
        break;
      case "--base":
        options.base = value();
        break;
      case "--github-output":
        options.githubOutput = true;
        break;
      default:
        throw new Error(`unknown option: ${argument}`);
    }
  }
  if (!options.base) {
    throw new Error("--base is required");
  }
  return options;
}

if (process.argv[1] && process.argv[1].endsWith("changed-areas.mjs")) {
  try {
    const options = parseArgs(process.argv.slice(2));
    const report = detectAreas({
      configPath: options.config,
      root: options.root,
      base: options.base,
    });
    const lines = [
      `areas=${JSON.stringify(report.areas)}`,
      `changed=${report.changed}`,
    ].join("\n");
    if (options.githubOutput) {
      process.stdout.write(`${lines}\n`);
    } else {
      console.log(JSON.stringify(report, null, 2));
    }
  } catch (error) {
    console.error(`changed area detection failed: ${error instanceof Error ? error.message : String(error)}`);
    process.exit(1);
  }
}

