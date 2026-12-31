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

	t.Run("escaped percent does not suppress positional args", func(t *testing.T) {
		shell, argv := BuildCustomCommand("printf '%%d|%s\\n'", paths[:1], urls[:1], "/tmp")
		out, err := exec.Command(shell, argv...).Output()
		if err != nil {
			t.Fatalf("exec failed: %v", err)
		}
		if string(out) != "%d|/tmp/hello world.txt\n" {
			t.Errorf("output = %q, want %q", string(out), "%d|/tmp/hello world.txt\n")
		}
	})

	t.Run("single-quoted $1 does not suppress positional args", func(t *testing.T) {
		if usesPositionalArgs(`awk '{print $1}'`) {
			t.Errorf("usesPositionalArgs(awk '{print $1}') = true, want false")
		}
		if !usesPositionalArgs(`cp "$1" "$2"`) || !usesPositionalArgs(`echo "${*}"`) || !usesPositionalArgs(`echo $2`) {
			t.Errorf("usesPositionalArgs missed unquoted/double-quoted positional parameters")
		}
		if usesPositionalArgs(`echo \$1`) {
			t.Errorf("usesPositionalArgs(escaped \\$1) = true, want false")
		}
		if got := shellQuoteAll(nil); got != "" {
			t.Errorf("shellQuoteAll(nil) = %q, want empty", got)
		}
	})

	t.Run("buildOpenWithCommand expands desktop Exec codes and flags", func(t *testing.T) {
		if got := buildOpenWithCommand("kate -b %U %i %c %k", urls); got != "kate -b 'file:///tmp/hello%20world.txt' 'file:///tmp/it'\\''s.txt'" {
			t.Errorf("buildOpenWithCommand(kate %%U) = %q", got)
		}
		if got := buildOpenWithCommand("vim -R", urls[:1]); got != "vim -R '/tmp/hello world.txt'" {
			t.Errorf("buildOpenWithCommand(vim -R) = %q", got)
		}
		if got := buildOpenWithCommand("tool %f", urls); got != "tool '/tmp/hello world.txt'" {
			t.Errorf("buildOpenWithCommand(tool %%f) = %q", got)
		}
		if got := buildOpenWithCommand("tool %% %z %F", urls); got != "tool % %z '/tmp/hello world.txt' '/tmp/it'\\''s.txt'" {
			t.Errorf("buildOpenWithCommand(tool %%%% %%z %%F) = %q", got)
		}
		remoteURLs := []string{"sftp://host/path/doc.txt"}
		if got := buildOpenWithCommand("viewer %u", remoteURLs); got != "viewer 'sftp://host/path/doc.txt'" {
			t.Errorf("buildOpenWithCommand(remote %%u) = %q", got)
		}
		if got := buildOpenWithCommand("viewer %f", remoteURLs); got != "viewer 'sftp://host/path/doc.txt'" {
			t.Errorf("buildOpenWithCommand(remote %%f) = %q", got)
		}
	})
}
