package owned

import (
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func TestStopLeftoverStopsAProcessThatNamesTheSession(t *testing.T) {
	t.Parallel()

	cmd := exec.CommandContext(t.Context(), "sh", "-c", "sleep 30; true", "session-one")
	cmd.SysProcAttr = new(syscall.SysProcAttr)
	cmd.SysProcAttr.Setpgid = true

	err := cmd.Start()
	if err != nil {
		t.Fatal(err)
	}

	exited := make(chan struct{})

	go func() {
		_ = cmd.Wait()

		close(exited)
	}()

	StopLeftover(t.Context(), cmd.Process.Pid, "session-one")

	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)

		t.Fatal("process still runs, want it stopped")
	}
}

func TestStopLeftoverKeepsAProcessThatNamesAnotherSession(t *testing.T) {
	t.Parallel()

	cmd := exec.CommandContext(t.Context(), "sh", "-c", "sleep 30; true", "session-two")
	cmd.SysProcAttr = new(syscall.SysProcAttr)
	cmd.SysProcAttr.Setpgid = true

	err := cmd.Start()
	if err != nil {
		t.Fatal(err)
	}

	exited := make(chan struct{})

	go func() {
		_ = cmd.Wait()

		close(exited)
	}()

	StopLeftover(t.Context(), cmd.Process.Pid, "session-one")

	select {
	case <-exited:
		t.Fatal("process ended, want it to run")
	case <-time.After(time.Second):
	}

	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)

	<-exited
}
