package domain

import "testing"

func TestLogSafeStripsLineBreaks(t *testing.T) {
	if got := LogSafe("a\r\nb\nc"); got != "abc" {
		t.Fatalf("got %q", got)
	}
	if got := LogSafe("plain"); got != "plain" {
		t.Fatalf("got %q", got)
	}
}
