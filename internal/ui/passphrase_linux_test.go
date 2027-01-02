package ui

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// openPTY opens a pseudo-terminal and returns both ends.
func openPTY(t *testing.T) (master, slave *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudo-terminal: %v", err)
	}
	t.Cleanup(func() { _ = master.Close() })
	if err := unix.IoctlSetPointerInt(int(master.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Skipf("can't unlock the pseudo-terminal: %v", err)
	}
	n, err := unix.IoctlGetInt(int(master.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Skipf("can't find the pseudo-terminal's number: %v", err)
	}
	slave, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("can't open the pseudo-terminal: %v", err)
	}
	t.Cleanup(func() { _ = slave.Close() })
	return master, slave
}

// echoing reports whether the terminal shows what is typed.
func echoing(t *testing.T, tty *os.File) bool {
	t.Helper()
	termios, err := unix.IoctlGetTermios(int(tty.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	return termios.Lflag&unix.ECHO != 0
}

// passphraseChild is readPassphrase running in a child process whose
// controlling terminal is a pseudo-terminal.
type passphraseChild struct {
	master, slave *os.File
	cmd           *exec.Cmd
	stderr        bytes.Buffer
}

// startPassphraseRead starts the child and returns once typing is hidden. The
// child is killed if it runs for more than 20 seconds.
func startPassphraseRead(t *testing.T) *passphraseChild {
	t.Helper()
	child := &passphraseChild{}
	child.master, child.slave = openPTY(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	child.cmd = exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPassphraseReadHelper$") //nolint:gosec // runs this test binary again
	child.cmd.WaitDelay = time.Second
	// TERM=dumb stops the styling library from asking the terminal for its
	// colours at startup, which also hides typing until the terminal answers.
	child.cmd.Env = append(os.Environ(), "SYSREPLICATE_PASSPHRASE_HELPER=1", "TERM=dumb")
	child.cmd.Stdin, child.cmd.Stdout, child.cmd.Stderr = child.slave, child.slave, &child.stderr
	child.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := child.cmd.Start(); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(10 * time.Second)
	for echoing(t, child.slave) {
		if time.Now().After(deadline) {
			cancel()
			_ = child.cmd.Wait()
			t.Fatalf("typing was never hidden; child stderr: %s", child.stderr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	return child
}

// typeAndWait types keys into the child's terminal and waits for it to end.
func (c *passphraseChild) typeAndWait(t *testing.T, keys string) error {
	t.Helper()
	if _, err := c.master.WriteString(keys); err != nil {
		t.Fatal(err)
	}
	return c.cmd.Wait()
}

// TestPassphraseReadHelper is the child process of the tests below.
func TestPassphraseReadHelper(t *testing.T) {
	if os.Getenv("SYSREPLICATE_PASSPHRASE_HELPER") != "1" {
		t.Skip("runs only as the child process of the pseudo-terminal tests")
	}
	value, ok := readPassphrase(bufio.NewScanner(os.Stdin), "")
	fmt.Fprintf(os.Stderr, "value=%q ok=%v\n", value, ok)
	os.Exit(0)
}

func TestReadPassphraseOnATerminal(t *testing.T) {
	tests := []struct {
		name, keys, want string
	}{
		{"enter", "  my secret \n", `value="my secret" ok=true`},
		{"ctrl+d", "\x04", `value="" ok=false`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			child := startPassphraseRead(t)
			if err := child.typeAndWait(t, tt.keys); err != nil {
				t.Fatalf("child: %v; stderr: %s", err, child.stderr.String())
			}
			if !strings.Contains(child.stderr.String(), tt.want) {
				t.Errorf("child stderr = %q, want %q", child.stderr.String(), tt.want)
			}
			if !echoing(t, child.slave) {
				t.Error("typing is still hidden after the passphrase was read")
			}
		})
	}
}

func TestReadPassphraseOnATerminalStopped(t *testing.T) {
	tests := []struct {
		name string
		stop func(*testing.T, *passphraseChild) error
		// The signal the child should end by; Go turns SIGQUIT into a stack dump and exit status 2 instead.
		wantSignal syscall.Signal
	}{
		{"ctrl+c", func(t *testing.T, c *passphraseChild) error { return c.typeAndWait(t, "sec\x03") }, syscall.SIGINT},
		{"sigterm", func(_ *testing.T, c *passphraseChild) error {
			if err := c.cmd.Process.Signal(syscall.SIGTERM); err != nil {
				return err
			}
			return c.cmd.Wait()
		}, syscall.SIGTERM},
		{"ctrl+backslash", func(t *testing.T, c *passphraseChild) error { return c.typeAndWait(t, "\x1c") }, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			child := startPassphraseRead(t)
			err := tt.stop(t, child)
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) {
				t.Fatalf("child ended with %v, want it stopped; stderr: %s", err, child.stderr.String())
			}
			status, _ := exitErr.Sys().(syscall.WaitStatus)
			if tt.wantSignal != 0 && (!status.Signaled() || status.Signal() != tt.wantSignal) {
				t.Errorf("child ended with %v, want it ended by %v", err, tt.wantSignal)
			}
			if !echoing(t, child.slave) {
				t.Error("typing is still hidden after the child was stopped")
			}
		})
	}
}
