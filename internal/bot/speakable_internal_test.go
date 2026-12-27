package bot

import (
	"strings"
	"testing"
)

func TestSpeakableTextLeavesOutCodeTablesAndMarks(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		markdown string
		want     string
	}{
		{
			name:     "heading, list and quote",
			markdown: "## Result\n\n- the **first** one\n* a `file.go` change\n1. then\n\n> Done.\n\n---",
			want:     "Result\nthe first one\na file.go change\n1. then\nDone.",
		},
		{
			name:     "links and escapes",
			markdown: "See [the docs](https://example.com/a) for a<b & c.",
			want:     "See the docs for a<b & c.",
		},
		{
			name:     "code fence and table",
			markdown: "Before.\n\n```go\nx := 1\n```\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\nAfter.",
			want:     "Before.\nAfter.",
		},
		{
			name: "code fence and table inside a list",
			markdown: "1. Run the install:\n   ```bash\n   npm install --save foo\n   ```\n" +
				"2. Then test it:\n\n   | a | b |\n   |---|---|\n   | 1 | 2 |\n- ```sh\n  ls\n  ```\n3. Done.",
			want: "1. Run the install:\n2. Then test it:\n3. Done.",
		},
		{
			name:     "code fence inside a quote",
			markdown: "> Look:\n> ```\n> x := 1\n> ```\n> Done.",
			want:     "Look:\nDone.",
		},
		{
			name:     "code fence in a quote that is indented under a list item",
			markdown: "10. a\n    > ```\n    > x\n    > ```\n11. b\n\nEnd.",
			want:     "10. a\n11. b\nEnd.",
		},
		{
			name:     "code fence that the end of its quote closes",
			markdown: "> ```\n> code\n\nAfter the quote.",
			want:     "After the quote.",
		},
		{
			name: "quoted code fence inside a code block",
			markdown: "Use this note:\n\n```md\n> Run it:\n> ```sh\n> npm i\n> ```\n```\n\n" +
				"Then commit it. All tests pass.",
			want: "Use this note:\nThen commit it. All tests pass.",
		},
		{
			name:     "inline code in three backticks at the start of a list item",
			markdown: "- ```npm i``` installs foo.\n- next item.\n\nThe end.",
			want:     "npm i installs foo.\nnext item.\nThe end.",
		},
		{
			name:     "inline code in three backticks at the start of a quote",
			markdown: "> ```npm i``` installs foo.\n\nThe end.",
			want:     "npm i installs foo.\nThe end.",
		},
		{
			name:     "inline code in three backticks at the start of a paragraph",
			markdown: "Do this:\n```npm i``` installs foo.\n\nThe end.",
			want:     "Do this:\nnpm i installs foo.\nThe end.",
		},
		{
			name:     "inline code in three backticks on a continuation line of a list item",
			markdown: "1. Install it:\n   ```npm i``` does it.\n2. Then test it.\n\nThe end.",
			want:     "1. Install it:\nnpm i does it.\n2. Then test it.\nThe end.",
		},
		{name: "nothing to speak", markdown: "```\ncode\n```\n\n---", want: ""},
		{name: "no text", markdown: "", want: ""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got, cut := SpeakableText(test.markdown)

			if got != test.want || cut {
				t.Fatalf("speakable = %q, cut %v, want %q", got, cut, test.want)
			}
		})
	}
}

func TestALongAnswerIsSpokenUpToTheLastWholeSentence(t *testing.T) {
	t.Parallel()

	sentence := "This is one sentence of the answer. "
	wideSentence := string([]rune{0x65e5, 0x672c, 0x8a9e, 0x3002})

	tests := []struct {
		name     string
		markdown string
		want     string
	}{
		{
			name:     "sentences",
			markdown: strings.Repeat(sentence, 60),
			want:     strings.TrimSpace(strings.Repeat(sentence, 50)),
		},
		{
			name:     "no sentence end",
			markdown: strings.Repeat("word ", 500),
			want:     strings.TrimSpace(strings.Repeat("word ", 360)),
		},
		{
			name:     "a numbered list",
			markdown: strings.Repeat("1. This step has words and ends here.\n", 60),
			want:     strings.TrimSpace(strings.Repeat("1. This step has words and ends here.\n", 47)),
		},
		{
			name:     "a wide letter counts as three",
			markdown: strings.Repeat(wideSentence, 200),
			want:     strings.Repeat(wideSentence, 180),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got, cut := SpeakableText(test.markdown)

			if got != test.want || !cut {
				t.Fatalf("speakable has %d runes, cut %v, want %d", len([]rune(got)), cut,
					len([]rune(test.want)))
			}
		})
	}
}
