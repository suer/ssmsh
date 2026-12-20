package session

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

const (
	pluginBinary = "session-manager-plugin"

	// First version that signs OpenDataChannel with SigV4, which AWS requires from 2027-05-28.
	minPluginVersion = "1.2.764.0"
)

var (
	lookPath      = exec.LookPath
	pluginVersion = func(ctx context.Context) (string, error) {
		out, err := exec.CommandContext(ctx, pluginBinary, "--version").Output()
		return strings.TrimSpace(string(out)), err
	}
)

func CheckPluginInstalled() error {
	if _, err := lookPath(pluginBinary); err != nil {
		return fmt.Errorf(
			"%s not found in PATH, install it: https://docs.aws.amazon.com/systems-manager/latest/userguide/session-manager-working-with-install-plugin.html",
			pluginBinary,
		)
	}
	return nil
}

// WarnOutdatedPlugin never blocks the login: an undetectable version is ignored.
func WarnOutdatedPlugin(ctx context.Context, w io.Writer) {
	version, err := pluginVersion(ctx)
	if err != nil || !isOlderVersion(version, minPluginVersion) {
		return
	}
	_, _ = fmt.Fprintf(w,
		"Warning: %s %s is outdated, update it to %s or later: sessions will fail to start from 2027-05-28\n",
		pluginBinary, version, minPluginVersion,
	)
}

func isOlderVersion(version, minimum string) bool {
	v, err := parseVersion(version)
	if err != nil {
		return false
	}
	m, err := parseVersion(minimum)
	if err != nil {
		return false
	}
	return slices.Compare(v, m) < 0
}

func parseVersion(version string) ([]int, error) {
	var numbers []int
	for part := range strings.SplitSeq(version, ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil, fmt.Errorf("parse version %q: %w", version, err)
		}
		numbers = append(numbers, n)
	}
	return numbers, nil
}
