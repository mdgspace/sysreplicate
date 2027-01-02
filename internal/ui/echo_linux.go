package ui

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// disableEcho stops the terminal fd from showing what is typed and returns a
// function that shows it again. Line editing, Ctrl+C and Ctrl+D keep working.
// If the program is stopped meanwhile, for example by Ctrl+C, typing is shown
// again before it ends, so the shell isn't left silent. It fails when fd isn't
// a terminal.
func disableEcho(fd uintptr) (func(), error) {
	old, err := unix.IoctlGetTermios(int(fd), unix.TCGETS)
	if err != nil {
		return nil, err
	}
	restore := func() { _ = unix.IoctlSetTermios(int(fd), unix.TCSETS, old) }

	// Signals are caught before typing is hidden, so none can end the program in between.
	stopped := make(chan os.Signal, 1)
	signal.Notify(stopped, syscall.SIGINT, syscall.SIGTERM, syscall.SIGQUIT, syscall.SIGHUP)
	done := make(chan struct{})
	go func() {
		select {
		case sig := <-stopped:
			restore()
			fmt.Println()
			endBySignal(sig.(syscall.Signal))
		case <-done:
		}
	}()
	showTyping := func() {
		signal.Stop(stopped)
		close(done)
		restore()
	}

	hidden := *old
	hidden.Lflag &^= unix.ECHO
	hidden.Lflag |= unix.ICANON | unix.ISIG
	if err := unix.IoctlSetTermios(int(fd), unix.TCSETS, &hidden); err != nil {
		showTyping()
		return nil, err
	}
	return showTyping, nil
}

// endBySignal ends the program by sig, the way it would have ended had sig not
// been caught, so a shell running it sees that it was interrupted.
func endBySignal(sig syscall.Signal) {
	signal.Reset(sig)
	_ = syscall.Kill(os.Getpid(), sig)
	// The signal normally ends the program before this.
	time.Sleep(time.Second)
	os.Exit(128 + int(sig))
}
