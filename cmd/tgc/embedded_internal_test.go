package main

import "testing"

func TestUnscrambleTurnsTheScrambledValueIntoThePlainValue(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		key       string
		scrambled string
		want      string
		wantOK    bool
	}{
		{"key as long as the value", "0f", "6e6d6c", "abc", true},
		{"key shorter than the value", "a1b2c3", "9385f29980fb908af1", "271828182", true},
		{"key longer than the value", "010203040100", "69676f686e", "hello", true},
		{"bad hex in the value", "0f", "6e6d6z", "", false},
		{"bad hex in the key", "0g", "6e", "", false},
		{"empty key", "", "6e", "", false},
		{"empty value", "0f", "", "", false},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got, ok := unscramble(test.key, test.scrambled)

			if got != test.want || ok != test.wantOK {
				t.Fatalf("unscramble(%q, %q) = %q, %v, want %q, %v",
					test.key, test.scrambled, got, ok, test.want, test.wantOK)
			}
		})
	}
}
