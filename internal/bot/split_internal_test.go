package bot

import (
	"strings"
	"testing"
	"unicode/utf16"
)

func TestSplitCutsAtLimitWithNoLineBreak(t *testing.T) {
	t.Parallel()

	text := strings.Repeat("é", 9000)

	parts := split(text, 4096)

	if len(parts) != 3 || len([]rune(parts[0])) != 4096 || len([]rune(parts[2])) != 808 {
		t.Fatalf("parts = %d", len(parts))
	}
}

func TestSplitCountsUTF16Units(t *testing.T) {
	t.Parallel()

	text := strings.Repeat("😀", 2100)

	parts := split(text, 4096)

	if len(parts) != 2 {
		t.Fatalf("parts = %d, want 2", len(parts))
	}

	for index, part := range parts {
		if units := len(utf16.Encode([]rune(part))); units > 4096 {
			t.Fatalf("part %d has %d UTF-16 units, want at most 4096", index, units)
		}
	}
}
