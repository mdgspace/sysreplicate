package ui

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

// hideTyping stops the terminal from showing what is typed and returns a
// function that shows it again; it fails when stdin isn't a terminal. It is a
// variable only so tests can act as a terminal; production code never changes it.
var hideTyping = disableEcho

// readPassphrase prints prompt and reads the next line from scanner, without
// surrounding spaces. On a terminal, typing isn't shown meanwhile. It reports
// false when nothing could be read, for example after Ctrl+D.
func readPassphrase(scanner *bufio.Scanner, prompt string) (string, bool) {
	fmt.Print(prompt)
	if showTyping, err := hideTyping(os.Stdin.Fd()); err == nil {
		defer func() {
			showTyping()
			// The Enter key wasn't shown either.
			fmt.Println()
		}()
	}
	if !scanner.Scan() {
		return "", false
	}
	return strings.TrimSpace(scanner.Text()), true
}
