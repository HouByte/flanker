import { Info } from "../../wailsjs/go/desktop/App";
import type { WorkbenchClient } from "./client";

export const wailsClient: WorkbenchClient = {
  async info() {
    const info = await Info();
    return {
      name: info.name,
      version: info.version,
    };
  },
};
