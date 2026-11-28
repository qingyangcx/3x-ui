package service

import (
	"errors"
	"testing"
)

func TestUpdateXrayRefusesExternalBinary(t *testing.T) {
	t.Setenv("XUI_XRAY_BINARY", "/opt/homebrew/bin/xray")
	err := (&ServerService{}).UpdateXray("v1.0.0")
	if !errors.Is(err, ErrXrayBinaryExternal) {
		t.Fatalf("UpdateXray with XUI_XRAY_BINARY set: err = %v, want ErrXrayBinaryExternal", err)
	}
}
