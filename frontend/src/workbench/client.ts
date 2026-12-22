export interface AppInfo {
  name: string;
  version: string;
}

export interface WorkbenchClient {
  info(): Promise<AppInfo>;
}
