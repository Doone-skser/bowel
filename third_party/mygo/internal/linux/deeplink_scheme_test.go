//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"os"
	"path/filepath"
	"testing"
)

// A scheme taken from another application goes back to it, and only while
// its desktop entry is installed.
func TestSchemeTakenAndGivenBack(t *testing.T) {
	data, config := t.TempDir(), t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("XDG_DATA_DIRS", t.TempDir())
	apps := filepath.Join(data, "applications")
	if err := os.MkdirAll(apps, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(apps, "other.desktop"), []byte("[Desktop Entry]\nName=Other App\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var a appController
	if h, _ := a.URLSchemeHandler("shared"); h != "" {
		t.Fatalf("handler before any = %q", h)
	}
	if err := a.SetURLSchemeHandler("shared", "other.desktop"); err != nil {
		t.Fatal(err)
	}
	before, name := a.URLSchemeHandler("shared")
	if before != "other.desktop" || name != "Other App" {
		t.Fatalf("handler = %q, %q", before, name)
	}
	if err := a.RegisterURLScheme("shared", "com.example.a", "A"); err != nil {
		t.Fatal(err)
	}
	if !a.IsURLSchemeRegistered("shared", "com.example.a", "A") {
		t.Fatal("not registered")
	}
	if err := a.UnregisterURLScheme("shared", "com.example.a", "A"); err != nil {
		t.Fatal(err)
	}
	if err := a.SetURLSchemeHandler("shared", before); err != nil {
		t.Fatal(err)
	}
	if h, _ := a.URLSchemeHandler("shared"); h != before {
		t.Errorf("given back to %q, want %q", h, before)
	}
	for _, gone := range []string{"", "gone.desktop", "../other.desktop", "other.desktop;x"} {
		if err := a.SetURLSchemeHandler("shared", gone); err == nil {
			t.Errorf("SetURLSchemeHandler(%q) succeeded", gone)
		}
	}
}
