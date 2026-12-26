package docs

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestVersionStamp runs the lines of flake.nix that stamp a build: one commit
// gives one stamp in every clone, and a tree with a file that no commit holds is
// called dirty.
func TestVersionStamp(t *testing.T) {
	flake, err := os.ReadFile("../flake.nix")
	if err != nil {
		t.Fatal(err)
	}
	const from = `if [ -z "''${VERSION:-}" ]; then`
	parts := strings.Split(string(flake), from)[1:]
	if len(parts) != 2 {
		t.Fatalf("%d places stamp a build, want 2: build-firmware and flash-firmware", len(parts))
	}
	dir := t.TempDir()
	run := func(name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "HOME="+dir, "GIT_CONFIG_NOSYSTEM=1", "VERSION=")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %q: %v\n%s", name, args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("main.go", "package main\n")
	run("git", "init", "-q")
	run("git", "add", "main.go")
	run("git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "one")
	for i, p := range parts {
		body, _, ok := strings.Cut(p, "\n              fi\n")
		if !ok {
			t.Fatalf("place %d has no end", i)
		}
		script := "set -eu -o pipefail\n" + strings.NewReplacer("''${", "${", "${pkgs.git}/bin/git", "git").Replace(body) + "\necho \"$VERSION\"\n"
		if got := run("bash", "-c", script); !regexp.MustCompile(`^v0\.0\.0-bg[0-9a-f]{12}$`).MatchString(got) {
			t.Errorf("place %d, a clean tree: %q", i, got)
		}
		write("extra.go", "package main\n")
		if got := run("bash", "-c", script); !strings.HasSuffix(got, "-dirty") {
			t.Errorf("place %d, a file that no commit holds: %q", i, got)
		}
		if err := os.Remove(filepath.Join(dir, "extra.go")); err != nil {
			t.Fatal(err)
		}
	}
}
