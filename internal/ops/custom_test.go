package ops

import (
	"os/exec"
	"strings"
	"testing"
)

func TestBuildCustomCommand(t *testing.T) {
	paths := []string{"/tmp/hello world.txt", "/tmp/it's.txt"}
	urls := []string{"file:///tmp/hello%20world.txt", "file:///tmp/it's.txt"}

	t.Run("plain command appends positional args", func(t *testing.T) {
		shell, argv := BuildCustomCommand("printf '%s\\n'", paths, urls, "/tmp")
		out, err := exec.Command(shell, argv...).Output()
		if err != nil {
			t.Fatalf("exec failed: %v", err)
		}
		want := "/tmp/hello world.txt\n/tmp/it's.txt\n"
		if string(out) != want {
			t.Errorf("output = %q, want %q", string(out), want)
		}
	})

	t.Run("explicit $@ is not duplicated", func(t *testing.T) {
		shell, argv := BuildCustomCommand(`printf '<%s>' "$@"`, paths, urls, "/tmp")
		out, err := exec.Command(shell, argv...).Output()
		if err != nil {
			t.Fatalf("exec failed: %v", err)
		}
		want := "</tmp/hello world.txt></tmp/it's.txt>"
		if string(out) != want {
			t.Errorf("output = %q, want %q", string(out), want)
		}
	})

	t.Run("placeholders expand safely", func(t *testing.T) {
		shell, argv := BuildCustomCommand("printf '%s|%s' %d %f && printf '|%s' %F", paths, urls, "/tmp/my dir")
		out, err := exec.Command(shell, argv...).Output()
		if err != nil {
			t.Fatalf("exec failed: %v", err)
		}
		want := "/tmp/my dir|/tmp/hello world.txt|/tmp/hello world.txt|/tmp/it's.txt"
		if string(out) != want {
			t.Errorf("output = %q, want %q", string(out), want)
		}
	})

	t.Run("url placeholders", func(t *testing.T) {
		shell, argv := BuildCustomCommand("printf '%s' %u && printf ',%s' %U", paths, urls, "/tmp")
		out, err := exec.Command(shell, argv...).Output()
		if err != nil {
			t.Fatalf("exec failed: %v", err)
		}
		if !strings.HasPrefix(string(out), "file:///tmp/hello%20world.txt,file:///tmp/hello%20world.txt,") {
			t.Errorf("output = %q", string(out))
		}
	})

	t.Run("mixed placeholder and positional args", func(t *testing.T) {
		shell, argv := BuildCustomCommand(`printf '%s:' %d && printf '[%s]' "$@"`, paths, urls, "/tmp/my dir")
		out, err := exec.Command(shell, argv...).Output()
		if err != nil {
			t.Fatalf("exec failed: %v", err)
		}
		want := "/tmp/my dir:[/tmp/hello world.txt][/tmp/it's.txt]"
		if string(out) != want {
			t.Errorf("output = %q, want %q", string(out), want)
		}
	})

	t.Run("percent escapes and unknown specifiers", func(t *testing.T) {
		shell, argv := BuildCustomCommand("echo '%% %z' %d", paths, urls, "/tmp")
		out, err := exec.Command(shell, argv...).Output()
		if err != nil {
			t.Fatalf("exec failed: %v", err)
		}
		if string(out) != "% %z /tmp\n" {
			t.Errorf("output = %q, want %q", string(out), "% %z /tmp\n")
		}
	})
}
