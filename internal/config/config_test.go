package config

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestGetPanelVersion(t *testing.T) {
	orig := buildCommit
	t.Cleanup(func() { buildCommit = orig })

	buildCommit = ""
	if got := GetPanelVersion(); got != GetBaseVersion() {
		t.Fatalf("stable build: GetPanelVersion = %q, want %q", got, GetBaseVersion())
	}

	buildCommit = "1d1128cf"
	if got := GetPanelVersion(); got != "dev+1d1128cf" {
		t.Fatalf("dev build: GetPanelVersion = %q, want %q", got, "dev+1d1128cf")
	}

	buildCommit = "1d1128cf945c4615efa05cf41ba7fa766e2ee428"
	if got := GetPanelVersion(); got != "dev+1d1128cf" {
		t.Fatalf("dev build (full sha): GetPanelVersion = %q, want %q", got, "dev+1d1128cf")
	}
}

func TestGetPortOverride(t *testing.T) {
	tests := []struct {
		name       string
		value      string
		set        bool
		wantPort   int
		configured bool
		wantErr    bool
	}{
		{name: "unset"},
		{name: "empty", value: "", set: true},
		{name: "whitespace", value: "   ", set: true},
		{name: "minimum", value: "1", set: true, wantPort: 1, configured: true},
		{name: "default panel port", value: "2053", set: true, wantPort: 2053, configured: true},
		{name: "surrounding whitespace", value: " 8080 ", set: true, wantPort: 8080, configured: true},
		{name: "maximum", value: "65535", set: true, wantPort: 65535, configured: true},
		{name: "zero", value: "0", set: true, configured: true, wantErr: true},
		{name: "above maximum", value: "65536", set: true, configured: true, wantErr: true},
		{name: "negative", value: "-1", set: true, configured: true, wantErr: true},
		{name: "non-numeric", value: "abc", set: true, configured: true, wantErr: true},
		{name: "decimal", value: "8080.0", set: true, configured: true, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.set {
				t.Setenv("XUI_PORT", tt.value)
			} else {
				original, existed := os.LookupEnv("XUI_PORT")
				if err := os.Unsetenv("XUI_PORT"); err != nil {
					t.Fatalf("unset XUI_PORT: %v", err)
				}
				t.Cleanup(func() {
					if existed {
						_ = os.Setenv("XUI_PORT", original)
					} else {
						_ = os.Unsetenv("XUI_PORT")
					}
				})
			}

			port, configured, err := GetPortOverride()
			if port != tt.wantPort {
				t.Errorf("port = %d, want %d", port, tt.wantPort)
			}
			if configured != tt.configured {
				t.Errorf("configured = %t, want %t", configured, tt.configured)
			}
			if (err != nil) != tt.wantErr {
				t.Errorf("error = %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}

func TestDarwinDefaultPaths(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("darwin-only defaults")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, key := range []string{"XUI_DB_FOLDER", "XUI_LOG_FOLDER", "XUI_NODE_TOKEN_KEY_FILE"} {
		t.Setenv(key, "")
	}
	support := filepath.Join(home, "Library", "Application Support", "x-ui")

	t.Run("defaults", func(t *testing.T) {
		if got := GetDBFolderPath(); got != support {
			t.Fatalf("GetDBFolderPath = %q, want %q", got, support)
		}
		if got, want := defaultLogFolder(), filepath.Join(home, "Library", "Logs", "x-ui"); got != want {
			t.Fatalf("defaultLogFolder = %q, want %q", got, want)
		}
		if got, want := GetNodeTokenKeyFile(), filepath.Join(support, "node_token_key.json"); got != want {
			t.Fatalf("GetNodeTokenKeyFile = %q, want %q", got, want)
		}
		if got, want := GetEnvFilePaths(), []string{filepath.Join(support, "x-ui.env")}; !slices.Equal(got, want) {
			t.Fatalf("GetEnvFilePaths = %q, want %q", got, want)
		}
	})

	t.Run("env overrides win", func(t *testing.T) {
		t.Setenv("XUI_DB_FOLDER", "/custom/db")
		t.Setenv("XUI_LOG_FOLDER", "/custom/log")
		t.Setenv("XUI_NODE_TOKEN_KEY_FILE", "/custom/key.json")
		if got := GetDBFolderPath(); got != "/custom/db" {
			t.Fatalf("GetDBFolderPath = %q, want /custom/db", got)
		}
		if got := GetLogFolder(); got != "/custom/log" {
			t.Fatalf("GetLogFolder = %q, want /custom/log", got)
		}
		if got := GetNodeTokenKeyFile(); got != "/custom/key.json" {
			t.Fatalf("GetNodeTokenKeyFile = %q, want /custom/key.json", got)
		}
	})
}

func TestGetXrayBinaryOverride(t *testing.T) {
	for _, tt := range []struct{ name, value, want string }{
		{name: "unset", value: "", want: ""},
		{name: "whitespace only", value: "  \t", want: ""},
		{name: "path", value: " /opt/homebrew/bin/xray ", want: "/opt/homebrew/bin/xray"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("XUI_XRAY_BINARY", tt.value)
			if got := GetXrayBinaryOverride(); got != tt.want {
				t.Fatalf("GetXrayBinaryOverride = %q, want %q", got, tt.want)
			}
		})
	}
}
