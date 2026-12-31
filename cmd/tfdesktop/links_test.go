package main

import (
	"strings"
	"testing"
)

func TestWrappedTerminalURL(t *testing.T) {
	const prefix = "https://example.test/"
	full := prefix + strings.Repeat("path/", 70) + "doc(v2)?q=%2F&lang=中文#part"
	term := fedTerminal(t, "")
	defer term.Close()
	term.Resize(23, 4)
	term.Feed([]byte("打开 (" + full + ")。\r\n"))
	if got := longerTerminalURL(full[:65], term.Text()); got != full {
		t.Fatalf("wrapped link = %q, want %q", got, full)
	}
	for _, text := range []string{prefix + "\nmore", prefix + "。后续", prefix + "a " + prefix + "b", prefix + "a " + prefix, "another label"} {
		if got := longerTerminalURL(prefix, text); got != "" {
			t.Errorf("unexpected continuation %q for %q", got, text)
		}
	}
}
