package session

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestCheckPluginInstalled_Found(t *testing.T) {
	original := lookPath
	lookPath = func(file string) (string, error) { return "/usr/local/bin/" + file, nil }
	defer func() { lookPath = original }()

	if err := CheckPluginInstalled(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCheckPluginInstalled_NotFound(t *testing.T) {
	original := lookPath
	lookPath = func(file string) (string, error) { return "", errors.New("not found") }
	defer func() { lookPath = original }()

	err := CheckPluginInstalled()
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestWarnOutdatedPlugin(t *testing.T) {
	tests := []struct {
		name     string
		version  string
		err      error
		wantWarn bool
	}{
		{name: "older", version: "1.2.650.0", wantWarn: true},
		{name: "older with fewer digits", version: "1.2.99.0", wantWarn: true},
		{name: "minimum", version: "1.2.764.0"},
		{name: "newer", version: "1.2.1000.0"},
		{name: "newer minor", version: "1.3.0.0"},
		{name: "unparsable", version: "unknown"},
		{name: "empty", version: ""},
		{name: "command failed", err: errors.New("exit status 1")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			original := pluginVersion
			pluginVersion = func(context.Context) (string, error) { return tt.version, tt.err }
			defer func() { pluginVersion = original }()

			var buf bytes.Buffer
			WarnOutdatedPlugin(t.Context(), &buf)

			if got := buf.Len() > 0; got != tt.wantWarn {
				t.Fatalf("got warning %q, want warning: %v", buf.String(), tt.wantWarn)
			}
			if tt.wantWarn && !strings.Contains(buf.String(), tt.version) {
				t.Fatalf("warning %q does not mention version %q", buf.String(), tt.version)
			}
		})
	}
}
