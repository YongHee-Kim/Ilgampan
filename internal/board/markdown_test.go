package board

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// The examples are what the page's own parser (web/src/lib/markdown.ts) links.
func TestMentions(t *testing.T) {
	data, err := os.ReadFile("testdata/mentions.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		About    string
		Text     string
		Mentions []int64
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no examples")
	}
	for _, c := range cases {
		if got := mentions(c.Text); !slices.Equal(got, c.Mentions) {
			t.Errorf("%s: %q mentions %v, want %v", c.About, c.Text, got, c.Mentions)
		}
	}
}

func TestParseMarkdown(t *testing.T) {
	for _, c := range []struct {
		text string
		want []piece
	}{
		{"", nil},
		{"a **b** `c`", []piece{{pieceText, "a "}, {pieceText, "b"}, {pieceText, " "}, {pieceCode, "c"}, {pieceBreak, ""}}},
		{"[a *b*](https://c.d)![e](/api/media/1)", []piece{{pieceLink, "a b"}, {piecePicture, "e"}, {pieceBreak, ""}}},
		{"[a](ftp://c.d) ![b](c.png)", []piece{{pieceText, "[a](ftp://c.d) ![b](c.png)"}, {pieceBreak, ""}}},
		{"a\\\nb", []piece{{pieceText, "a"}, {pieceBreak, ""}, {pieceText, "b"}, {pieceBreak, ""}}},
		{"```go\nx := 1\n```", []piece{{pieceCode, "x := 1"}, {pieceBreak, ""}}},
		{"> - a", []piece{{pieceText, "a"}, {pieceBreak, ""}}},
		{"|a|b|\n|-|-|\n|c|d|e|", []piece{
			{pieceText, "a"}, {pieceBreak, ""}, {pieceText, "b"}, {pieceBreak, ""},
			{pieceText, "c"}, {pieceBreak, ""}, {pieceText, "d"}, {pieceBreak, ""},
		}},
	} {
		if got := parseMarkdown(c.text).pieces; !slices.Equal(got, c.want) {
			t.Errorf("%q: got %+v, want %+v", c.text, got, c.want)
		}
	}
}

func TestUploads(t *testing.T) {
	urls := []string{"/api/media/7", "/api/media/8"}
	for _, c := range []struct{ text, want string }{
		{"", ""},
		{"No files", "No files"},
		{"![a](upload:1)\n[b](upload:2)", "![a](/api/media/7)\n[b](/api/media/8)"},
		{"![é](upload:2) é ![](upload:2)", "![é](/api/media/8) é ![](/api/media/8)"},
		{"![a]( <upload:1> 'upload:2' )", "![a]( </api/media/7> 'upload:2' )"},
		{"[![a](upload:1)](upload:2)", "[![a](/api/media/7)](/api/media/8)"},
		{"![a][x]\n\n[x]: upload:1\n[y]: <upload:2>", "![a][x]\n\n[x]: /api/media/7\n[y]: </api/media/8>"},
		{"- a\r\n\r\n  > | ![a](upload:1) |\r\n  > |---|\r\n", "- a\r\n\r\n  > | ![a](/api/media/7) |\r\n  > |---|\r\n"},
		{"# ![a](upload:1)\n\n- [ ] **[b](upload:2)**", "# ![a](/api/media/7)\n\n- [ ] **[b](/api/media/8)**"},
		// Not an address, so it stays as written, whatever the number.
		{"upload:9 (upload:9) [upload:9] <upload:9>", "upload:9 (upload:9) [upload:9] <upload:9>"},
		{"`![a](upload:9)` \\![a]\\(upload:9)", "`![a](upload:9)` \\![a]\\(upload:9)"},
		{"```\n![a](upload:9)\n```\n\n    ![a](upload:9)", "```\n![a](upload:9)\n```\n\n    ![a](upload:9)"},
		{"[a](upload:x) [b](upload:) [c](upload:1/x) [d](xupload:1) [e](Upload:1)", "[a](upload:x) [b](upload:) [c](upload:1/x) [d](xupload:1) [e](Upload:1)"},
	} {
		check := checker{}
		if got := check.uploads(c.text, urls); got != c.want || check.err != nil {
			t.Errorf("%q: got %q (%v), want %q", c.text, got, check.err, c.want)
		}
	}
	for _, name := range []string{"upload:0", "upload:3", "upload:999999999"} {
		check := checker{}
		check.uploads("![a](upload:1) ![b]("+name+")", urls)
		wantErr(t, check.err, KindInvalid, "uses "+name+", but there are 2 files")
	}
}

func TestExcerpt(t *testing.T) {
	long := strings.Repeat("é", maxExcerpt)
	for _, c := range []struct{ text, want string }{
		{"", ""},
		{" \n\n", ""},
		{"# Title\n\nSome **bold**, _soft_ and ~~old~~ `code`.", "Title Some bold, soft and old code."},
		{"- [x] One\n- Two\n  1. Three\n\n> Quote\n> more", "One Two Three Quote more"},
		{"| a | b |\n|---|---|\n| c | d |", "a b c d"},
		{"```go\nx  :=  1\n```\ntext", "x := 1 text"},
		{"![shot](/api/media/1) See [the *log*](https://a.b) and https://c.d.", "See the log and https://c.d."},
		{"![shot](/api/media/1)", ""},
		{"One  \ntwo\\\nthree<br>four", "One two three four"},
		{"a\n\n---\n\nb &amp; c &lt;d&gt; \\*e\\*", "a b & c <d> *e*"},
		{"<b>x</b> #42", "<b>x</b> #42"},
		{"a\u202eb\u202ac\u2066d\u2069e\x1bf\x07g\u007fh", "abcdefgh"},
		{"a&#x202e;b&#27;c", "abc"},
		{long, long},
		{long + "e", long[:len(long)-len("é")] + "…"},
		{strings.Repeat("a", maxExcerpt-2) + " bcd", strings.Repeat("a", maxExcerpt-2) + "…"},
		{strings.Repeat("é ", maxBody/2), strings.TrimSpace(strings.Repeat("é ", maxExcerpt/2)) + "…"},
	} {
		if got := excerpt(c.text); got != c.want {
			t.Errorf("%.60q: got %q, want %q", c.text, got, c.want)
		}
	}
}
