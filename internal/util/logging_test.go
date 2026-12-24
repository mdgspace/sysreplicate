package util

import (
	"bytes"
	"strings"
	"testing"
)

func TestLoggerLevels(t *testing.T) {
	tests := []struct {
		level Level
		want  []string // tags that must be printed; the rest must not be
	}{
		{DebugLevel, []string{"[DEBUG]", "[INFO]", "[WARN]", "[ERROR]"}},
		{InfoLevel, []string{"[INFO]", "[WARN]", "[ERROR]"}},
		{WarnLevel, []string{"[WARN]", "[ERROR]"}},
		{ErrorLevel, []string{"[ERROR]"}},
	}
	allTags := []string{"[DEBUG]", "[INFO]", "[WARN]", "[ERROR]"}

	for _, tt := range tests {
		t.Run(tt.want[0], func(t *testing.T) {
			var buf bytes.Buffer
			logger := NewLogger(tt.level)
			logger.SetOutput(&buf)

			logger.Debug("debug %d", 1)
			logger.Info("info %s", "two")
			logger.Warn("warn %v", 3.5)
			logger.Error("error %q", "four")

			out := buf.String()
			for _, tag := range allTags {
				printed := strings.Contains(out, tag)
				wanted := false
				for _, w := range tt.want {
					if w == tag {
						wanted = true
					}
				}
				if printed != wanted {
					t.Errorf("level %d: %s printed = %v, want %v\noutput:\n%s", tt.level, tag, printed, wanted, out)
				}
			}
			if got := strings.Count(out, "\n"); got != len(tt.want) {
				t.Errorf("level %d printed %d lines, want %d", tt.level, got, len(tt.want))
			}
		})
	}
}

func TestLoggerFormatsMessages(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(DebugLevel)
	logger.SetOutput(&buf)

	logger.Error("failed to read %s: %v", "/etc/crontab", "permission denied")

	// Lines start with the standard date and time, then the tag and message.
	out := strings.TrimSuffix(buf.String(), "\n")
	if !strings.HasSuffix(out, " [ERROR] failed to read /etc/crontab: permission denied") {
		t.Errorf("output = %q", out)
	}
	if strings.Contains(out, "\n") {
		t.Errorf("one message printed several lines: %q", out)
	}
}
