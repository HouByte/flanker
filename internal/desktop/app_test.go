package desktop

import "testing"

func TestInfo(t *testing.T) {
	info := (&App{}).Info()
	if info.Name != appName {
		t.Fatalf("Name = %q, want %q", info.Name, appName)
	}
	if info.Version != appVersion {
		t.Fatalf("Version = %q, want %q", info.Version, appVersion)
	}
}
