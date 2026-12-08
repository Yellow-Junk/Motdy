package app

import (
	"strings"
	"testing"
	"time"
)

// "exit status 1" alone does not say why a check failed under cron.
func TestShellRunnerReportsStderr(t *testing.T) {
	run := shellRunner(5 * time.Second)
	_, err := run("echo noise >&2; echo 'error: not allowed for user' >&2; echo >&2; exit 3")
	if err == nil || !strings.Contains(err.Error(), "exit status 3: error: not allowed for user") {
		t.Errorf("err = %v", err)
	}
	if _, err := run("exit 4"); err == nil || err.Error() != "exit status 4" {
		t.Errorf("without stderr: %v", err)
	}
}
