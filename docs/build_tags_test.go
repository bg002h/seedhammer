package docs

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestBuildFirmwareRefusesRefugiumWithDebug runs the lines of flake.nix that refuse
// a build with both tags.
func TestBuildFirmwareRefusesRefugiumWithDebug(t *testing.T) {
	flake, err := os.ReadFile("../flake.nix")
	if err != nil {
		t.Fatal(err)
	}
	const from, to = "              PROFILE=\"\"\n", "\n              esac\n"
	_, rest, ok := strings.Cut(string(flake), from)
	body, _, ok2 := strings.Cut(rest, to)
	if !ok || !ok2 {
		t.Fatal("build-firmware does not check its arguments")
	}
	for _, c := range []struct {
		args    []string
		refused bool
	}{
		{nil, false},
		{[]string{"-tags", "refugium"}, false},
		{[]string{"-tags", "debug"}, false},
		{[]string{"-tags", "refugium debug"}, true},
		{[]string{"-tags", "debug,refugium"}, true},
		{[]string{"-tags", "debug", "-tags", "refugium"}, true},
	} {
		cmd := exec.Command("bash", append([]string{"-c", body + to, "build-firmware"}, c.args...)...)
		out, err := cmd.CombinedOutput()
		if (err != nil) != c.refused {
			t.Errorf("%q: %v, want refused %v\n%s", c.args, err, c.refused, out)
		}
		if c.refused && string(out) != "build-firmware: the tags refugium and debug are not built together\n" {
			t.Errorf("%q: %s", c.args, out)
		}
	}
}

// TestPermanentCommandsNameTheBoard: every command that writes a boot key names the
// serial number of the machine, and stops when none was read.
func TestPermanentCommandsNameTheBoard(t *testing.T) {
	for _, f := range []string{"custom-firmware.md", "../README.md"} {
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, line := range strings.Split(string(text), "\n") {
			if !strings.HasPrefix(line, "picotool otp load") && !strings.HasPrefix(line, "picotool otp set") {
				continue
			}
			found++
			if !strings.Contains(line, ` --ser "${SER:?}"`) {
				t.Errorf("%s: %s", f, line)
			}
		}
		if found != 2 || !strings.Contains(string(text), "SER=$(for d in ") {
			t.Errorf("%s: %d such commands, want 2, and the line that reads the serial", f, found)
		}
	}
}
