//go:build !windows

package xray

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestXrayBinaryOverride(t *testing.T) {
	initProcessTestLogger(t)
	binFolder := t.TempDir()
	t.Setenv("XUI_BIN_FOLDER", binFolder)
	t.Setenv("XRAY_LOCATION_ASSET", "")
	t.Setenv("xray.location.asset", "")

	t.Setenv("XUI_XRAY_BINARY", "")
	if got := GetBinaryPath(); !strings.HasPrefix(got, binFolder+"/") {
		t.Fatalf("GetBinaryPath without override = %q, want a file under %q", got, binFolder)
	}

	external := filepath.Join(t.TempDir(), "xray")
	seenAsset := filepath.Join(t.TempDir(), "asset-dir")
	script := "#!/bin/sh\n[ \"$1\" = -c ] || exit 0\nprintf '%s' \"$XRAY_LOCATION_ASSET\" > '" + seenAsset + "'\n"
	if err := os.WriteFile(external, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XUI_XRAY_BINARY", external)
	if got := GetBinaryPath(); got != external {
		t.Fatalf("GetBinaryPath with override = %q, want %q", got, external)
	}

	p := newProcess(&Config{})
	if err := p.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		p.intentionalStop.Store(true)
		_ = p.waitForExit(2 * time.Second)
	})
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(seenAsset); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the override binary was never launched with -c")
		}
		time.Sleep(10 * time.Millisecond)
	}
	got, err := os.ReadFile(seenAsset)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.Abs(binFolder)
	if string(got) != want {
		t.Fatalf("child XRAY_LOCATION_ASSET = %q, want the bin folder %q", got, want)
	}
}
