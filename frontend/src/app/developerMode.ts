let developerModeEnabled = false;

export function isDeveloperMode(): boolean {
  return developerModeEnabled;
}

export function setDeveloperMode(enabled: boolean): void {
  developerModeEnabled = enabled;
}

export function toggleDeveloperMode(): boolean {
  developerModeEnabled = !developerModeEnabled;
  return developerModeEnabled;
}
