package main

import (
	"strings"
	"testing"
)

func TestTokenizerCountsShortText(t *testing.T) {
	tok, err := loadTokenizer()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		in   string
		want int
	}{
		{"hello world", 2},
		{"Hello, world!", 4},
		{"", 0},
		{"a", 1},
		{"Second Brain", 2},
	}
	for _, c := range cases {
		if got := tok.Count(c.in); got != c.want {
			t.Errorf("Count(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestTokenizerKeepsEveryByte(t *testing.T) {
	tok, err := loadTokenizer()
	if err != nil {
		t.Fatal(err)
	}
	in := "Hello, world!\n\nA plan with 1234 items — and “quotes”, tabs\tand an emoji 🧠.\r\nEnd."
	pieces := splitPieces(in)
	if got := strings.Join(pieces, ""); got != in {
		t.Fatalf("the pieces changed the text:\n got %q\nwant %q", got, in)
	}
	var out strings.Builder
	for _, p := range pieces {
		for _, tp := range tok.encodePiece(p) {
			out.Write(tp)
		}
	}
	if out.String() != in {
		t.Fatalf("the tokens changed the text:\n got %q\nwant %q", out.String(), in)
	}
}

func TestTokenizerCountsMoreForLongerText(t *testing.T) {
	tok, err := loadTokenizer()
	if err != nil {
		t.Fatal(err)
	}
	short := tok.Count("one line of text")
	long := tok.Count(strings.Repeat("one line of text\n", 20))
	if long <= short*10 {
		t.Fatalf("20 lines counted %d, one line counted %d: the counter looks wrong", long, short)
	}
}
