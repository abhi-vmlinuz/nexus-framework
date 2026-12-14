package internal

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
)

var GlobalOutputWriter io.Writer
var ansiRegex = regexp.MustCompile("[\u001b\u009b][[()#;?]*(?:[0-9]{1,4}(?:;[0-9]{0,4})*)?[0-9A-ORZcf-nqry=><]")

func StripANSI(str string) string {
	return ansiRegex.ReplaceAllString(str, "")
}

// lockedWriter serialises writes so stdout and stderr copies can share one
// buffer safely. os/exec only skips the second copy goroutine when Stdout and
// Stderr are the same comparable value, and io.MultiWriter (a slice) is not
// comparable - so without the lock the two goroutines race on the buffer.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func logCommand(command, outStr string, err error) {
	logFile := "/var/log/nexus-install.log"
	logEntry := fmt.Sprintf("\n--- [%s] ---\nCommand: %s\nOutput:\n%s\n",
		os.Getenv("USER"), command, outStr)
	if err != nil {
		logEntry += fmt.Sprintf("Error: %v\n", err)
	}

	escapedEntry := strings.ReplaceAll(logEntry, "'", "'\\''")
	exec.Command("sh", "-c", fmt.Sprintf("echo '%s' | sudo tee -a %s > /dev/null", escapedEntry, logFile)).Run()
}

// runCommand executes command through sh, streaming output to the TUI and the
// install log. logLine is what gets written to the log, so callers can redact
// secrets from the recorded command line.
func runCommand(command, logLine string) (string, error) {
	cmd := exec.Command("sh", "-c", command)

	var fullOutput strings.Builder
	var out io.Writer = &fullOutput
	if GlobalOutputWriter != nil {
		out = io.MultiWriter(&fullOutput, GlobalOutputWriter)
	}
	lw := &lockedWriter{w: out}
	cmd.Stdout = lw
	cmd.Stderr = lw

	err := cmd.Run()
	outStr := fullOutput.String()
	logCommand(logLine, outStr, err)
	return outStr, err
}

// RunCommand executes a shell command and returns its combined output.
func RunCommand(command string) (string, error) {
	return runCommand(command, command)
}

// RunCommandSecret is RunCommand for command lines that contain a credential
// (registry tokens, passwords): the command itself is not written to the log.
func RunCommandSecret(command string) (string, error) {
	return runCommand(command, "[redacted: command line contains a credential]")
}
