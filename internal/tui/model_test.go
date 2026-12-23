package tui

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

var menuChoices = []string{
	"Create Complete System Backup (Recommended)",
	"Restore System from Backup",
	"Generate package replication files only",
	"Backup SSH/GPG keys only",
	"Backup dotfiles only",
}

// Keys as Bubble Tea delivers them.
var (
	keyJ     = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}}
	keyK     = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}}
	keyQ     = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}}
	keyX     = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}}
	keyDown  = tea.KeyMsg{Type: tea.KeyDown}
	keyUp    = tea.KeyMsg{Type: tea.KeyUp}
	keyEnter = tea.KeyMsg{Type: tea.KeyEnter}
	keySpace = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	keyCtrlC = tea.KeyMsg{Type: tea.KeyCtrlC}
)

// press sends msgs to Update in order and returns the final model and the
// command from the last message.
func press(t *testing.T, m model, msgs ...tea.Msg) (model, tea.Cmd) {
	t.Helper()
	var cmd tea.Cmd
	for _, msg := range msgs {
		next, c := m.Update(msg)
		updated, ok := next.(model)
		if !ok {
			t.Fatalf("Update returned %T, want model", next)
		}
		m, cmd = updated, c
	}
	return m, cmd
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestInitialModel(t *testing.T) {
	m := initialModel(menuChoices)
	if m.cursor != 0 || m.selected != 0 || len(m.choices) != len(menuChoices) {
		t.Errorf("initialModel = %+v, want cursor 0, nothing selected, %d choices", m, len(menuChoices))
	}
	if cmd := m.Init(); cmd != nil {
		t.Error("Init returned a command, want nil")
	}
}

func TestUpdateNavigation(t *testing.T) {
	tests := []struct {
		name       string
		keys       []tea.Msg
		wantCursor int
	}{
		{"j moves down", []tea.Msg{keyJ}, 1},
		{"down arrow moves down", []tea.Msg{keyDown, keyDown}, 2},
		{"k moves up", []tea.Msg{keyJ, keyJ, keyK}, 1},
		{"up arrow moves up", []tea.Msg{keyDown, keyUp}, 0},
		{"stops at the top", []tea.Msg{keyUp, keyK}, 0},
		{"stops at the bottom", []tea.Msg{keyJ, keyJ, keyJ, keyJ, keyJ, keyJ, keyDown}, 4},
		{"other keys do nothing", []tea.Msg{keyJ, keyX}, 1},
		{"non-key messages do nothing", []tea.Msg{keyJ, tea.WindowSizeMsg{Width: 80, Height: 24}}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, cmd := press(t, initialModel(menuChoices), tt.keys...)
			if m.cursor != tt.wantCursor {
				t.Errorf("cursor = %d, want %d", m.cursor, tt.wantCursor)
			}
			if m.selected != 0 || cmd != nil {
				t.Errorf("navigation selected %d / returned a command", m.selected)
			}
		})
	}
}

func TestUpdateChoosing(t *testing.T) {
	tests := []struct {
		name         string
		keys         []tea.Msg
		wantSelected int
	}{
		{"enter on the first item", []tea.Msg{keyEnter}, 1},
		{"enter on the third item", []tea.Msg{keyJ, keyDown, keyEnter}, 3},
		{"space chooses too", []tea.Msg{keyJ, keySpace}, 2},
		{"enter on the last item", []tea.Msg{keyJ, keyJ, keyJ, keyJ, keyEnter}, 5},
		// PublicOptions documents 6 as "the user quit".
		{"q quits", []tea.Msg{keyJ, keyQ}, 6},
		{"ctrl+c quits", []tea.Msg{keyCtrlC}, 6},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, cmd := press(t, initialModel(menuChoices), tt.keys...)
			if m.selected != tt.wantSelected {
				t.Errorf("selected = %d, want %d", m.selected, tt.wantSelected)
			}
			if !isQuit(cmd) {
				t.Error("choosing didn't quit the program")
			}
		})
	}
}

var ansiEscape = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

// plainView renders the model with colours and styles stripped.
func plainView(m model) string {
	return ansiEscape.ReplaceAllString(m.View(), "")
}

// itemLine returns the rendered line holding choice.
func itemLine(t *testing.T, view, choice string) string {
	t.Helper()
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, choice) {
			return line
		}
	}
	t.Fatalf("view has no line for %q:\n%s", choice, view)
	return ""
}

func TestView(t *testing.T) {
	m, _ := press(t, initialModel(menuChoices), keyJ)
	view := plainView(m)

	for _, want := range []string{"=== SysReplicate - Distro Hopping Tool ===", "Press q to quit."} {
		if !strings.Contains(view, want) {
			t.Errorf("view has no %q:\n%s", want, view)
		}
	}
	for i, choice := range menuChoices {
		line := itemLine(t, view, choice)
		wantPrefix := "   [ ] "
		if i == 1 {
			wantPrefix = " > [ ] "
		}
		if !strings.HasPrefix(line, wantPrefix) {
			t.Errorf("line %d = %q, want prefix %q", i, line, wantPrefix)
		}
	}
	if strings.Count(view, ">") != 1 {
		t.Errorf("view has %d cursors, want 1:\n%s", strings.Count(view, ">"), view)
	}
	// The banner comes before the items, the footer after.
	banner := strings.Index(view, "SysReplicate")
	first := strings.Index(view, menuChoices[0])
	footer := strings.Index(view, "Press q to quit.")
	if banner >= first || first >= footer {
		t.Errorf("view order is wrong (banner %d, first item %d, footer %d):\n%s", banner, first, footer, view)
	}
}

func TestViewMarksChoice(t *testing.T) {
	m, _ := press(t, initialModel(menuChoices), keyJ, keyJ, keyEnter)
	line := itemLine(t, plainView(m), menuChoices[2])
	if !strings.HasPrefix(line, " > [x] ") {
		t.Errorf("chosen line = %q, want it marked with > and [x]", line)
	}
}

func TestRenderHelpers(t *testing.T) {
	strip := func(s string) string { return ansiEscape.ReplaceAllString(s, "") }

	if got := strip(RenderListItem(0, 0, 0, "Item")); got != " > [ ] Item\n" {
		t.Errorf("RenderListItem(cursor here) = %q", got)
	}
	if got := strip(RenderListItem(1, 0, 2, "Item")); got != "   [x] Item\n" {
		t.Errorf("RenderListItem(chosen) = %q", got)
	}
	if got := strip(RenderFooter("footer")); got != "footer" {
		t.Errorf("RenderFooter = %q", got)
	}
	// The banner is 80 columns wide with two blank lines above and below.
	banner := strings.Split(strip(RenderPrimaryBanner("Title")), "\n")
	if len(banner) != 5 || strings.TrimSpace(banner[2]) != "Title" {
		t.Errorf("banner lines = %q", banner)
	}
	for i, line := range banner {
		if len(line) != 80 {
			t.Errorf("banner line %d is %d columns, want 80", i, len(line))
		}
	}
}

// TestProgramReadsKeys runs the menu through Bubble Tea's real event loop and
// input parser, which unit tests of Update don't cover.
func TestProgramReadsKeys(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  int
	}{
		// Keys are separated by escape sequences, because Bubble Tea joins
		// printable characters that arrive together into one key message.
		{"arrow keys and enter", "\x1b[B\x1b[B\r", 3},
		{"j then down then enter", "j\x1b[B\r", 3},
		{"down then k then enter", "\x1b[Bk\r", 1},
		{"q quits", "\x1b[Bq", 6},
		{"ctrl+c quits", "\x03", 6},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			var out bytes.Buffer
			p := tea.NewProgram(initialModel(menuChoices),
				tea.WithContext(ctx),
				tea.WithInput(strings.NewReader(tt.input)),
				tea.WithOutput(&out),
				tea.WithoutSignalHandler(),
			)
			final, err := p.Run()
			if err != nil {
				t.Fatalf("program failed: %v", err)
			}
			if got := final.(model).selected; got != tt.want {
				t.Errorf("selected = %d, want %d", got, tt.want)
			}
		})
	}
}
