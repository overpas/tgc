package bot

import (
	"strings"
	"testing"
	"unicode/utf16"
)

func TestSplitCutsAtLimitWithNoLineBreak(t *testing.T) {
	t.Parallel()

	text := strings.Repeat("é", 9000)

	parts := SplitText(text)

	if len(parts) != 3 || len([]rune(parts[0])) != 4096 || len([]rune(parts[2])) != 808 {
		t.Fatalf("parts = %d", len(parts))
	}
}

func TestSplitCountsUTF16Units(t *testing.T) {
	t.Parallel()

	text := strings.Repeat("😀", 2100)

	parts := SplitText(text)

	if len(parts) != 2 {
		t.Fatalf("parts = %d, want 2", len(parts))
	}

	for index, part := range parts {
		if units := len(utf16.Encode([]rune(part))); units > 4096 {
			t.Fatalf("part %d has %d UTF-16 units, want at most 4096", index, units)
		}
	}
}

func TestMarkdownPartsCutBetweenBlocks(t *testing.T) {
	t.Parallel()

	first := strings.Repeat("a", 3000)
	second := strings.Repeat("b", 3000)

	parts, _ := markdownPartsAndLastBlocks(first + "\n\n" + second)

	if len(parts) != 2 || parts[0] != first || parts[1] != second {
		t.Fatalf("parts = %d, want the two paragraphs apart", len(parts))
	}
}

func TestMarkdownPartsCutALongCodeBlockAtLineBreaks(t *testing.T) {
	t.Parallel()

	line := strings.Repeat("x", 99)
	code := "```go\n" + strings.Repeat(line+"\n", 100) + "```"

	parts, _ := markdownPartsAndLastBlocks(code)

	if len(parts) != 3 {
		t.Fatalf("parts = %d, want 3", len(parts))
	}

	total := 0

	for index, part := range parts {
		if !strings.HasPrefix(part, `<pre><code class="language-go">`) ||
			!strings.HasSuffix(part, "</code></pre>") || visibleUnits(part) > 4096 {
			t.Fatalf("part %d is not a code block of at most 4096 units: %.60q", index, part)
		}

		total += strings.Count(part, line)
	}

	if total != 100 {
		t.Fatalf("code lines in parts = %d, want 100", total)
	}
}

func TestMarkdownPartsCountVisibleUTF16Units(t *testing.T) {
	t.Parallel()

	text := "**" + strings.Repeat("😀", 2100) + "**"

	parts, _ := markdownPartsAndLastBlocks(text)

	if len(parts) != 2 {
		t.Fatalf("parts = %d, want 2", len(parts))
	}

	for index, part := range parts {
		if units := visibleUnits(part); units > 4096 {
			t.Fatalf("part %d has %d units, want at most 4096", index, units)
		}
	}

	if strings.Count(visibleText(parts[0])+visibleText(parts[1]), "😀") != 2100 {
		t.Fatal("the parts lose text")
	}
}

func TestMarkdownPartsDropPartsWithNoVisibleText(t *testing.T) {
	t.Parallel()

	for _, text := range []string{"```\n```", "```go\n```", "", "  \n\n "} {
		if parts, _ := markdownPartsAndLastBlocks(text); len(parts) != 0 {
			t.Fatalf("markdownPartsAndLastBlocks(%q) = %q, want no part", text, parts)
		}
	}
}

func TestMarkdownPartsCutALineLongerThanOnePartIntoPlainText(t *testing.T) {
	t.Parallel()

	text := "**" + strings.Repeat("a", 5000) + "** and [docs](https://x.org)"

	parts, _ := markdownPartsAndLastBlocks(text)

	if len(parts) != 2 || strings.Contains(parts[0]+parts[1], "<") ||
		!strings.Contains(parts[1], "docs (https://x.org)") {
		t.Fatalf("parts = %q, want plain text parts (the formatting of such a line is lost)", parts)
	}
}
