package tui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
)

type model struct {
	choices  []string
	cursor   int
	selected int
}

func initialModel(display_list []string) model {
	return model{
		choices:  display_list,
		selected: 0,
	}
}

// Quit is what PublicOptions returns when the user quits with q or Ctrl+C
// instead of choosing an item.
const Quit = 0

// PublicOptions shows the menu and returns the chosen item, counting from 1, or Quit.
func PublicOptions(string_list []string) (int, error) {
	p := tea.NewProgram(initialModel(string_list))
	m, err := p.Run()
	if err != nil {
		return 0, fmt.Errorf("failed to run TUI: %w", err)
	}
	return m.(model).selected, nil
}
