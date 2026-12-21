package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nosaka4i/sentient/pro/internal/collector/tetragon/policy"
)

// A machine with no Go, no caches and no extra files, so the tests never run
// the real go command (which writes its cache under the test's HOME).
func init() {
	noiseEnv = func() policy.Env {
		return policy.Env{
			Getenv:   func(string) string { return "" },
			GoEnv:    func() map[string]string { return nil },
			IsDir:    func(string) bool { return false },
			ReadFile: func(string) ([]byte, error) { return nil, os.ErrNotExist },
		}
	}
}

// agentHome is a home directory with Claude installed the way its installer
// does: a versioned binary and a launcher link.
func agentHome(t *testing.T, version string) string {
	t.Helper()
	home := t.TempDir()
	versions := filepath.Join(home, ".local/share/claude/versions")
	for _, d := range []string{versions, filepath.Join(home, ".local/bin")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(versions, version), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(versions, version), filepath.Join(home, ".local/bin/claude")); err != nil {
		t.Fatal(err)
	}
	return home
}

// The policy is written once: it names no agent, so installing it again after an
// agent update, or on a machine with no agent yet, gives the same thing.
func TestPolicyNamesNoAgentAndCoversTheUsersHome(t *testing.T) {
	home := agentHome(t, "2.1.307")
	t.Setenv("HOME", home)
	out, err := run(t, "policy")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "# sentient:") || !strings.Contains(out, `- "`+home+`/"`) {
		t.Errorf("policy = %.300s", out)
	}
	for _, bad := range []string{"matchBinaries", "followChildren", "2.1.307", "claude"} {
		if strings.Contains(out, bad) {
			t.Errorf("the policy mentions %q", bad)
		}
	}
	// a machine with no agent installed yet gets the same policy
	t.Setenv("HOME", t.TempDir())
	if _, err := run(t, "policy"); err != nil {
		t.Errorf("no agent installed: %v", err)
	}
}

func TestPolicyVerbosityFlag(t *testing.T) {
	home := agentHome(t, "2.1.307")
	out, err := run(t, "policy", "--home", home)
	if err != nil || !strings.Contains(out, "# Verbosity: essential.") {
		t.Errorf("default is not essential: %v\n%.300s", err, out)
	}
	out, err = run(t, "policy", "--home", home, "--verbosity", "complete")
	if err != nil || !strings.Contains(out, "# Verbosity: complete.") || strings.Contains(out, "NotPrefix") {
		t.Errorf("complete: %v\n%.300s", err, out)
	}
	if _, err = run(t, "policy", "--home", home, "--verbosity", "detailed"); err == nil || !strings.Contains(err.Error(), "unknown verbosity") {
		t.Errorf("unknown level: err = %v", err)
	}
}

func TestPolicyHomeFlagIsRepeatable(t *testing.T) {
	a, b := agentHome(t, "1.0.0"), agentHome(t, "2.0.0")
	out, err := run(t, "policy", "--home", a, "--home", b)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"` + a + `/"`, `"` + b + `/"`} {
		if !strings.Contains(out, want) {
			t.Errorf("policy lacks %s", want)
		}
	}
}

func TestPolicyHasNoAnyVersionFlagAnyMore(t *testing.T) {
	if _, err := run(t, "policy", "--any-version"); err == nil || !strings.Contains(err.Error(), "unknown flag") {
		t.Errorf("err = %v", err)
	}
}

func TestPolicyWithoutAHomeSaysSo(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	if _, err := run(t, "policy"); err == nil || !strings.Contains(err.Error(), "--home") {
		t.Errorf("err = %v", err)
	}
}

func TestPolicyCheckFailsWithoutAnInstalledPolicy(t *testing.T) {
	home := agentHome(t, "2.1.307")
	out, err := run(t, "policy", "--check", "--home", home, "--policy-file", filepath.Join(t.TempDir(), "none.yaml"))
	if err == nil || !strings.Contains(err.Error(), "policy check failed") {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(out, "! policy:") || !strings.Contains(out, "not installed") {
		t.Errorf("out = %q", out)
	}
}
