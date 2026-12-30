package board

import (
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The board reads Markdown for three things: which issues a text mentions, where
// the addresses of its links and pictures are, and how it starts in plain text.
// The page does the same with a complete parser (web/src/lib/markdown.ts). This
// one is smaller: it knows blocks well enough to tell text from code, and what
// can hide a "#42" or an address within a line. testdata/mentions.json has
// examples for both sides.

// markdown is a text as the page shows it.
type markdown struct {
	pieces    []piece
	addresses []address // In the order of the text
}

// piece is a run of text without any change of style, as in one text node of the
// page.
type piece struct {
	kind pieceKind
	text string
}

type pieceKind int

const (
	pieceText    pieceKind = iota
	pieceLink              // The label of a link
	pieceCode              // A code span or block
	piecePicture           // The label of a picture
	pieceBreak             // The end of a line or block. It has no text.
)

// address is where the address of a link or picture is in the source.
type address struct{ start, end int }

// span is a part of the source. A line in a list or quote is a span without the
// marks before it. col is the column where it starts, on which the width of a tab
// depends, and pad is how many columns are left before that of a tab that was only
// partly removed.
type span struct{ start, end, col, pad int }

type markdownParser struct {
	src    string
	leaves []leaf
	defs   map[string]string // Addresses of [label]: address, by label
	out    markdown
}

// leaf is a block without other blocks in it.
type leaf struct {
	lines []span
	code  bool
}

func parseMarkdown(src string) markdown {
	p := &markdownParser{src: src, defs: map[string]string{}}
	var lines []span
	for start := 0; start < len(src); {
		end, next := len(src), len(src)
		if n := strings.IndexByte(src[start:], '\n'); n >= 0 {
			end, next = start+n, start+n+1
		}
		if end > start && src[end-1] == '\r' {
			end--
		}
		lines = append(lines, span{start: start, end: end})
		start = next
	}
	p.blocks(lines, 0)
	// A definition may come after the text that uses it.
	for _, l := range p.leaves {
		if l.code {
			for _, line := range l.lines {
				p.add(pieceCode, src[line.start:line.end])
				p.add(pieceBreak, "")
			}
			continue
		}
		p.inline(l.lines)
		p.add(pieceBreak, "")
	}
	slices.SortFunc(p.out.addresses, func(a, b address) int { return a.start - b.start })
	return p.out
}

func (p *markdownParser) add(kind pieceKind, text string) {
	if text != "" || kind == pieceBreak {
		p.out.pieces = append(p.out.pieces, piece{kind, text})
	}
}

// Blocks

var (
	fencePattern   = regexp.MustCompile("^(`{3,})[^`]*$|^(~{3,})")
	headingPattern = regexp.MustCompile(`^#{1,6}(?:[ \t]+|$)`)
	headingEnd     = regexp.MustCompile(`(?:^|[ \t])#+[ \t]*$`)
	rulePattern    = regexp.MustCompile(`^(?:(?:-[ \t]*){3,}|(?:_[ \t]*){3,}|(?:\*[ \t]*){3,})$`)
	underline      = regexp.MustCompile(`^(?:=+|-+)[ \t]*$`)
	itemPattern    = regexp.MustCompile(`^(?:[-+*]|\d{1,9}[.)])(?:[ \t]|$)`)
	taskPattern    = regexp.MustCompile(`^\[[ xX]\][ \t]+`)
	tableRule      = regexp.MustCompile(`^\|?[ \t]*:?-+:?[ \t]*(?:\|[ \t]*:?-+:?[ \t]*)*\|?[ \t]*$`)
	defPattern     = regexp.MustCompile(`^\[((?:\\.|[^\[\]\\])+)\]:[ \t]*(<[^<>]*>|[^\s<]\S*)(?:[ \t]+(?:"[^"]*"|'[^']*'|\([^()]*\)))?[ \t]*$`)
)

// maxNesting stops lists in lists and quotes in quotes. Deeper ones count as text.
const maxNesting = 50

// indent returns the columns of space before the text of a line, and where the
// text starts.
func (p *markdownParser) indent(l span) (columns, start int) {
	col := l.col
	for start = l.start; start < l.end; start++ {
		switch p.src[start] {
		case ' ':
			col++
		case '\t':
			col += 4 - col%4
		default:
			return l.pad + col - l.col, start
		}
	}
	return l.pad + col - l.col, start
}

// after returns what follows the space at the start of a line and a mark of n
// characters.
func (p *markdownParser) after(l span, n int) span {
	columns, start := p.indent(l)
	return span{start: start + n, end: l.end, col: l.col + columns - l.pad + n}
}

// unindent removes up to n columns of space from the start of a line.
func (p *markdownParser) unindent(l span, n int) span {
	used := min(n, l.pad)
	l.pad -= used
	for used < n && l.start < l.end {
		switch p.src[l.start] {
		case ' ':
			used++
			l.col++
		case '\t':
			width := 4 - l.col%4
			l.pad = max(0, used+width-n)
			used += width
			l.col += width
		default:
			return l
		}
		l.start++
	}
	return l
}

func (p *markdownParser) blocks(lines []span, depth int) {
	var paragraph []span
	flush := func() {
		if len(paragraph) > 0 {
			p.leaves = append(p.leaves, leaf{lines: paragraph})
			paragraph = nil
		}
	}
	for i := 0; i < len(lines); {
		l := lines[i]
		columns, start := p.indent(l)
		text := p.src[start:l.end]
		body := span{start: start, end: l.end}
		i++
		switch {
		case text == "":
			flush()
		case depth > maxNesting:
			paragraph = append(paragraph, body)
		case columns >= 4 && len(paragraph) == 0:
			code := []span{p.unindent(l, 4)}
			for ; i < len(lines); i++ {
				if columns, start := p.indent(lines[i]); columns < 4 && start < lines[i].end {
					break
				}
				code = append(code, p.unindent(lines[i], 4))
			}
			p.leaves = append(p.leaves, leaf{lines: code, code: true})
		case columns >= 4:
			paragraph = append(paragraph, body)
		case fencePattern.MatchString(text):
			flush()
			fence := fenceOf(text)
			code := []span{}
			for ; i < len(lines); i++ {
				if p.closes(lines[i], fence) {
					i++
					break
				}
				code = append(code, p.unindent(lines[i], columns))
			}
			p.leaves = append(p.leaves, leaf{lines: code, code: true})
		case headingPattern.MatchString(text):
			flush()
			body.start += len(headingPattern.FindString(text))
			if end := headingEnd.FindStringIndex(p.src[body.start:body.end]); end != nil {
				body.end = body.start + end[0]
			}
			p.leaves = append(p.leaves, leaf{lines: []span{body}})
		case len(paragraph) > 0 && underline.MatchString(text), rulePattern.MatchString(text):
			flush()
		case text[0] == '>':
			flush()
			i = p.quote(lines, i-1, depth)
		case itemPattern.MatchString(text) && (len(paragraph) == 0 || interrupts(text)):
			flush()
			i = p.item(lines, i-1, depth)
		case i < len(lines) && p.isTable(body, lines[i]):
			flush()
			width := len(p.cells(body))
			p.row(body, width)
			for i++; i < len(lines) && !p.startsBlock(lines[i]); i++ {
				if columns, _ := p.indent(lines[i]); columns >= 4 {
					break // Code
				}
				p.row(lines[i], width)
			}
		case len(paragraph) == 0 && defPattern.MatchString(text):
			m := defPattern.FindStringSubmatchIndex(text)
			name, at := label(text[m[2]:m[3]]), address{start + m[4], start + m[5]}
			if p.src[at.start] == '<' {
				at.start++
				at.end--
			}
			if _, ok := p.defs[name]; !ok {
				p.defs[name] = p.src[at.start:at.end]
			}
			p.out.addresses = append(p.out.addresses, at)
		default:
			paragraph = append(paragraph, body)
		}
	}
	flush()
}

func fenceOf(text string) string {
	return text[:len(text)-len(strings.TrimLeft(text, text[:1]))]
}

// closes reports whether a line ends a code block that began with fence.
func (p *markdownParser) closes(l span, fence string) bool {
	columns, start := p.indent(l)
	text := strings.TrimRight(p.src[start:l.end], " \t")
	return columns < 4 && len(text) >= len(fence) && strings.Trim(text, fence[:1]) == ""
}

// interrupts reports whether a list item can follow a paragraph without an empty
// line between them.
func interrupts(text string) bool {
	mark := strings.TrimRight(itemPattern.FindString(text), " \t")
	return strings.TrimSpace(text[len(mark):]) != "" && (len(mark) == 1 || mark == "1." || mark == "1)")
}

// startsBlock reports whether a line can't continue the text before it.
func (p *markdownParser) startsBlock(l span) bool {
	columns, start := p.indent(l)
	text := p.src[start:l.end]
	return text == "" || columns < 4 && (text[0] == '>' || fencePattern.MatchString(text) || headingPattern.MatchString(text) ||
		rulePattern.MatchString(text) || itemPattern.MatchString(text) && interrupts(text))
}

// flow follows the lines of a quote or list item, to tell whether the next line
// may leave out the marks before it, which Markdown allows within a paragraph.
type flow struct {
	fence string // Of an open code block
	text  bool   // The last line was part of a paragraph
}

func (f *flow) feed(p *markdownParser, l span) {
	columns, start := p.indent(l)
	text := p.src[start:l.end]
	if f.fence != "" {
		if p.closes(l, f.fence) {
			f.fence = ""
		}
		return
	}
	// Quotes and lists in this one don't matter here.
	for text != "" && columns < 4 && !rulePattern.MatchString(text) {
		mark := strings.TrimRight(itemPattern.FindString(text), " \t")
		if text[0] == '>' {
			mark = ">"
		}
		if mark == "" {
			break
		}
		l = p.unindent(p.after(l, len(mark)), 1)
		columns, start = p.indent(l)
		text = p.src[start:l.end]
	}
	switch {
	case text == "":
		f.text = false
	case columns >= 4 && !f.text: // Code
	case fencePattern.MatchString(text):
		f.fence, f.text = fenceOf(text), false
	default:
		f.text = !headingPattern.MatchString(text) && !rulePattern.MatchString(text)
	}
}

// quote reads the quote that starts at line i and returns the line after it.
func (p *markdownParser) quote(lines []span, i, depth int) int {
	var inner []span
	var f flow
	for ; i < len(lines); i++ {
		l := lines[i]
		columns, start := p.indent(l)
		if columns < 4 && start < l.end && p.src[start] == '>' {
			l = p.unindent(p.after(l, 1), 1)
			f.feed(p, l)
		} else if !f.text || p.startsBlock(l) {
			break
		}
		inner = append(inner, l)
	}
	p.blocks(inner, depth+1)
	return i
}

// item reads the list item that starts at line i and returns the line after it.
func (p *markdownParser) item(lines []span, i, depth int) int {
	columns, start := p.indent(lines[i])
	mark := len(strings.TrimRight(itemPattern.FindString(p.src[start:lines[i].end]), " \t"))
	first := p.after(lines[i], mark)
	space, textStart := p.indent(first)
	empty := textStart == first.end
	if empty || space > 4 {
		space = 1 // The rest is the start of a code block.
	}
	first = p.unindent(first, space)
	if task := taskPattern.FindString(p.src[first.start:first.end]); task != "" {
		first.start += len(task)
	}
	width := columns + mark + space

	inner := []span{first}
	var f flow
	f.feed(p, first)
	for i++; i < len(lines); i++ {
		l := lines[i]
		columns, start := p.indent(l)
		if start == l.end {
			if empty && len(inner) == 1 {
				break // An item can start with only one empty line.
			}
			f.feed(p, l)
		} else if columns >= width {
			l = p.unindent(l, width)
			f.feed(p, l)
		} else if !f.text || p.startsBlock(l) || itemPattern.MatchString(p.src[start:l.end]) {
			break
		}
		inner = append(inner, l)
	}
	p.blocks(inner, depth+1)
	return i
}

// isTable reports whether a line is the head of a table, with the rule below it.
func (p *markdownParser) isTable(head, rule span) bool {
	columns, start := p.indent(rule)
	text := p.src[start:rule.end]
	return columns < 4 && strings.Contains(text, "-") && strings.ContainsAny(text, "|:") && tableRule.MatchString(text) &&
		len(p.cells(head)) == len(p.cells(span{start: start, end: rule.end}))
}

// row adds each cell of a table row on its own, as nothing can span two cells. The
// page doesn't show cells beyond the width of the table.
func (p *markdownParser) row(l span, width int) {
	cells := p.cells(l)
	for _, cell := range cells[:min(len(cells), width)] {
		p.leaves = append(p.leaves, leaf{lines: []span{cell}})
	}
}

func (p *markdownParser) cells(l span) []span {
	_, start := p.indent(l)
	end := start + len(strings.TrimRight(p.src[start:l.end], " \t"))
	if start < end && p.src[start] == '|' {
		start++
	}
	var cells []span
	from := start
	for i := start; i < end; i++ {
		switch p.src[i] {
		case '\\':
			i++
		case '|':
			cells = append(cells, span{start: from, end: i})
			from = i + 1
		}
	}
	if from < end {
		cells = append(cells, span{start: from, end: end})
	}
	return cells
}

// Text within a block

var (
	entityPattern   = regexp.MustCompile(`^&(?:#\d{1,7}|#[xX][0-9a-fA-F]{1,6}|[a-zA-Z][a-zA-Z0-9]{1,31});`)
	urlPattern      = regexp.MustCompile(`^(?:https?://|www\.)[a-zA-Z0-9-][^\s<]*`)
	autolinkPattern = regexp.MustCompile(`^<[a-zA-Z][a-zA-Z0-9+.-]{1,31}:[^\s<>]*>`)
	breakPattern    = regexp.MustCompile(`^<[bB][rR][ \t]*/?>`)

	// What the page accepts as a link and as a picture. It shows the source of
	// all others as text.
	linkPattern    = regexp.MustCompile(`^(?i:https?://[^/\\]|mailto:)|^#/issues(?:[/?]|$)`)
	picturePattern = regexp.MustCompile(`^(?i:https?://[^/\\])|^/api/media/[1-9]\d*$`)
)

// node is a part of a line: a finished piece, or a run of *, _ or ~ that may turn
// out to be only text.
type node struct {
	piece
	mark        byte
	left        int  // Marks that aren't used, and so are text
	opens, used bool // used is whether the style changes here
	before      bool // The unused marks come before the change
}

// inliner reads the text of one block.
type inliner struct {
	p     *markdownParser
	text  string
	at    []int         // Where each byte of text is in the source
	ticks map[int][]int // Where runs of ` start, by their length
	close map[int]int   // The ] for each [ that can start a link
	nodes []node
	run   strings.Builder // Text that isn't in nodes yet
	marks map[byte][]int  // Open runs in nodes, by their mark
}

func (p *markdownParser) inline(lines []span) {
	var text []byte
	var at []int
	for i, l := range lines {
		if i > 0 {
			text, at = append(text, '\n'), append(at, l.start)
		}
		for j := l.start; j < l.end; j++ {
			text, at = append(text, p.src[j]), append(at, j)
		}
	}
	p.out.pieces = append(p.out.pieces, p.read(string(text), at)...)
}

func (p *markdownParser) read(text string, at []int) []piece {
	r := &inliner{p: p, text: text, at: at, ticks: map[int][]int{}, close: map[int]int{}, marks: map[byte][]int{}}
	r.pair()
	for i := 0; i < len(text); {
		i = r.next(i)
	}
	r.flush()
	var pieces []piece
	var run strings.Builder
	flush := func() {
		if run.Len() > 0 {
			pieces = append(pieces, piece{pieceText, run.String()})
			run.Reset()
		}
	}
	for _, n := range r.nodes {
		switch {
		case n.mark != 0:
			if n.used && !n.before {
				flush()
			}
			run.WriteString(strings.Repeat(string(n.mark), n.left))
			if n.used {
				flush()
			}
		case n.kind == pieceText:
			run.WriteString(n.text)
		default:
			flush()
			pieces = append(pieces, n.piece)
		}
	}
	flush()
	return pieces
}

// pair finds the runs of ` and the brackets that belong together, so that no part
// of a long text has to be searched twice.
func (r *inliner) pair() {
	for i := 0; i < len(r.text); i++ {
		if r.text[i] == '`' {
			n := r.count(i)
			r.ticks[n] = append(r.ticks[n], i)
			i += n - 1
		}
	}
	// Like the page, this allows brackets in the label of a link, but no further
	// ones in those.
	type bracket struct{ at, height int }
	var open []bracket
	for i := 0; i < len(r.text); i++ {
		switch r.text[i] {
		case '\\':
			i++
		case '`':
			if end, n := r.codeEnd(i); end > 0 {
				i = end + n - 1
			} else {
				i += n - 1
			}
		case '[':
			open = append(open, bracket{i, 0})
		case ']':
			if len(open) > 0 {
				last := open[len(open)-1]
				open = open[:len(open)-1]
				if last.height < 2 {
					r.close[last.at] = i
				}
				if len(open) > 0 {
					outer := &open[len(open)-1]
					outer.height = max(outer.height, last.height+1)
				}
			}
		}
	}
}

// count returns how often the character at i is repeated.
func (r *inliner) count(i int) int {
	n := 1
	for i+n < len(r.text) && r.text[i+n] == r.text[i] {
		n++
	}
	return n
}

// codeEnd returns where the ` run that closes the one at i starts, or 0, and the
// length of both.
func (r *inliner) codeEnd(i int) (end, n int) {
	n = r.count(i)
	starts := r.ticks[n]
	if j, _ := slices.BinarySearch(starts, i+n); j < len(starts) {
		return starts[j], n
	}
	return 0, n
}

func (r *inliner) flush() {
	if r.run.Len() > 0 {
		r.nodes = append(r.nodes, node{piece: piece{pieceText, r.run.String()}})
		r.run.Reset()
	}
}

func (r *inliner) add(kind pieceKind, text string) {
	r.flush()
	r.nodes = append(r.nodes, node{piece: piece{kind, text}})
}

// next reads what is at i and returns where it ends.
func (r *inliner) next(i int) int {
	rest := r.text[i:]
	switch c := rest[0]; c {
	case '\n':
		r.add(pieceBreak, "")
		return i + 1
	case '\\':
		if len(rest) > 1 && isPunctuation(rest[1]) {
			r.run.WriteByte(rest[1])
			return i + 2
		}
		if strings.HasPrefix(rest, "\\\n") {
			return i + 1 // A line break, which the page doesn't show as a character.
		}
	case '`':
		end, n := r.codeEnd(i)
		if end == 0 {
			r.run.WriteString(rest[:n])
			return i + n
		}
		r.add(pieceCode, r.text[i+n:end])
		return end + n
	case '!', '[':
		if end := r.link(i); end > 0 {
			return end
		}
		if strings.HasPrefix(rest, "![") {
			r.run.WriteString("![")
			return i + 2
		}
	case '<':
		if m := breakPattern.FindString(rest); m != "" {
			r.add(pieceBreak, "")
			return i + len(m)
		}
		if m := autolinkPattern.FindString(rest); m != "" {
			if linkPattern.MatchString(m[1:]) {
				r.add(pieceLink, m[1:len(m)-1])
			} else {
				r.run.WriteString(m)
			}
			return i + len(m)
		}
	case '&':
		if m := entityPattern.FindString(rest); m != "" {
			r.run.WriteString(html.UnescapeString(m))
			return i + len(m)
		}
	case 'h', 'w':
		if r.startsURL(i) {
			if m := trimURL(urlPattern.FindString(rest)); m != "" {
				r.add(pieceLink, m)
				return i + len(m)
			}
		}
	case '*', '_', '~':
		n := r.count(i)
		r.emphasis(c, i, n)
		return i + n
	}
	r.run.WriteByte(rest[0])
	return i + 1
}

func isPunctuation(c byte) bool {
	return '!' <= c && c <= '/' || ':' <= c && c <= '@' || '[' <= c && c <= '`' || '{' <= c && c <= '~'
}

// startsURL reports whether a plain address can start at i, which depends on the
// character before it.
func (r *inliner) startsURL(i int) bool {
	if strings.HasPrefix(r.text[i:], "www.") {
		return i == 0 || strings.IndexByte(" \t\n*_~(", r.text[i-1]) >= 0
	}
	return strings.HasPrefix(r.text[i:], "http") && (i == 0 || !isLetter(r.text[i-1]))
}

// trimURL removes what belongs to the sentence around a plain address.
func trimURL(url string) string {
	for url != "" {
		last := url[len(url)-1]
		if !strings.ContainsRune(`?!.,:;*_'"~)`, rune(last)) ||
			last == ')' && strings.Count(url, "(") >= strings.Count(url, ")") {
			break
		}
		url = url[:len(url)-1]
	}
	return url
}

// link reads a link or picture. It returns 0 if there is none at i.
func (r *inliner) link(i int) int {
	from, picture := i, r.text[i] == '!'
	if picture {
		from++
	}
	end, ok := r.close[from]
	if !ok || r.text[from] != '[' {
		return 0
	}
	inner := address{from + 1, end}
	after, target, href := end+1, address{}, ""
	if a, next, ok := readTarget(r.text, end+1); ok {
		after, target = next, a
		href = unescape(r.text[a.start:a.end])
	} else {
		name := r.text[inner.start:inner.end]
		if close, ok := r.close[end+1]; ok {
			after = close + 1
			if close > end+2 {
				name = r.text[end+2 : close]
			}
		}
		if len(r.p.defs) == 0 || len(name) > 999 {
			return 0
		}
		if href, ok = r.p.defs[label(name)]; !ok {
			return 0
		}
	}
	if target.end > target.start {
		r.p.out.addresses = append(r.p.out.addresses, address{r.at[target.start], r.at[target.end-1] + 1})
	}

	// A link can have pictures in it, which also have addresses.
	var text strings.Builder
	for _, piece := range r.p.read(r.text[inner.start:inner.end], r.at[inner.start:inner.end]) {
		text.WriteString(piece.text)
	}
	switch {
	case picture && picturePattern.MatchString(href):
		r.add(piecePicture, text.String())
	case !picture && linkPattern.MatchString(href):
		r.add(pieceLink, text.String())
	default:
		r.run.WriteString(r.text[i:after])
	}
	return after
}

// readTarget reads "(address "title")" at i. It returns where the address is and
// where the whole ends.
func readTarget(text string, i int) (a address, end int, ok bool) {
	if i >= len(text) || text[i] != '(' {
		return a, 0, false
	}
	skip := func() {
		for i < len(text) && strings.IndexByte(" \t\n", text[i]) >= 0 {
			i++
		}
	}
	i++
	skip()
	if i < len(text) && text[i] == '<' {
		n := strings.IndexAny(text[i+1:], "<>\n")
		if n < 0 || text[i+1+n] != '>' {
			return a, 0, false
		}
		a = address{i + 1, i + 1 + n}
		i += n + 2
	} else {
		a.start = i
		for depth := 0; i < len(text) && text[i] > ' '; i++ {
			if text[i] == '\\' && i+1 < len(text) && isPunctuation(text[i+1]) {
				i++
			} else if text[i] == '(' {
				if depth++; depth > 32 {
					return a, 0, false
				}
			} else if text[i] == ')' {
				if depth--; depth < 0 {
					break
				}
			}
		}
		i = min(i, len(text))
		a.end = i
	}
	before := i
	skip()
	if i > before && i < len(text) && strings.IndexByte(`"'(`, text[i]) >= 0 {
		quote := text[i]
		if quote == '(' {
			quote = ')'
		}
		for i++; i < len(text) && text[i] != quote; i++ {
			if text[i] == '\\' {
				i++
			}
		}
		i++
		skip()
	}
	if i >= len(text) || text[i] != ')' {
		return a, 0, false
	}
	return a, i + 1, true
}

var escapePattern = regexp.MustCompile("\\\\([!-/:-@\\[-`{-~])")

func unescape(s string) string {
	return html.UnescapeString(escapePattern.ReplaceAllString(s, "$1"))
}

// label is the form in which labels of definitions are compared.
func label(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// emphasis reads a run of n marks. If it ends a style, it finds the start of it.
func (r *inliner) emphasis(mark byte, i, n int) {
	before, _ := utf8.DecodeLastRuneInString(r.text[:i])
	after, _ := utf8.DecodeRuneInString(r.text[i+n:])
	space := func(c rune, none bool) bool { return none || isSpace(c) }
	noBefore, noAfter := i == 0, i+n == len(r.text)
	spaceBefore, spaceAfter := space(before, noBefore), space(after, noAfter)
	signBefore, signAfter := !noBefore && isSign(before), !noAfter && isSign(after)
	opens := !spaceAfter && (!signAfter || spaceBefore || signBefore)
	closes := !spaceBefore && (!signBefore || spaceAfter || signAfter)
	if mark == '_' { // Not within words, such as snake_case.
		opens, closes = opens && (!closes || signBefore), closes && (!opens || signAfter)
	}
	if mark == '~' && n > 2 {
		opens, closes = false, false
	}
	r.flush()
	r.nodes = append(r.nodes, node{mark: mark, left: n, opens: opens})
	current := len(r.nodes) - 1
	end := &r.nodes[current]
	for closes && end.left > 0 {
		open := r.marks[mark]
		if len(open) == 0 {
			break
		}
		at := open[len(open)-1]
		start := &r.nodes[at]
		if mark == '~' && start.left != end.left ||
			mark != '~' && (start.opens && opens) && (start.left+end.left)%3 == 0 && end.left%3 != 0 {
			break
		}
		used := min(start.left, end.left, 2)
		start.left -= used
		end.left -= used
		start.used, start.before, end.used = true, true, true
		// Runs between the two can't cross this style any more.
		for m, list := range r.marks {
			for len(list) > 0 && (list[len(list)-1] > at || list[len(list)-1] == at && start.left == 0) {
				list = list[:len(list)-1]
			}
			r.marks[m] = list
		}
	}
	if opens && end.left > 0 {
		r.marks[mark] = append(r.marks[mark], current)
	}
}

// Files of a new issue

var uploadPattern = regexp.MustCompile(`^upload:(\d{1,9})$`)

// uploads replaces upload:1 with the first of the urls, and so on, wherever it is
// the address of a link or picture.
func (c *checker) uploads(text string, urls []string) string {
	var b strings.Builder
	done := 0
	for _, a := range parseMarkdown(text).addresses {
		m := uploadPattern.FindStringSubmatch(text[a.start:a.end])
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		if n < 1 || n > len(urls) {
			c.fail("The description uses %s, but there are %d files.", m[0], len(urls))
			return text
		}
		b.WriteString(text[done:a.start])
		b.WriteString(urls[n-1])
		done = a.end
	}
	return b.String() + text[done:]
}

// Issue numbers

// mentions returns the numbers that the page shows as links to issues, in order
// and without duplicates.
func mentions(text string) []int64 {
	numbers := []int64{}
	if !strings.Contains(text, "#") && !strings.Contains(text, "&") {
		return numbers
	}
	for _, piece := range parseMarkdown(text).pieces {
		if piece.kind != pieceText {
			continue
		}
		for _, n := range issueNumbers(piece.text) {
			if !slices.Contains(numbers, n) {
				numbers = append(numbers, n)
			}
		}
	}
	return numbers
}

// issueNumbers finds each #42 that is a word of its own. It is ISSUE_REF in
// web/src/lib/markdown.ts, which uses what Go's regular expressions don't have.
func issueNumbers(text string) (numbers []int64) {
	for i := 0; i < len(text); i++ {
		if text[i] != '#' {
			continue
		}
		if before, size := utf8.DecodeLastRuneInString(text[:i]); size > 0 && !isSpace(before) && !strings.ContainsRune(`([{,;:"'/–—-`, before) {
			continue
		}
		end := i + 1
		for end < len(text) && isDigit(text[end]) {
			end++
		}
		if digits := end - i - 1; digits < 1 || digits > 5 || text[i+1] == '0' {
			continue
		}
		after := text[end:min(end+2, len(text))] + "  "
		if isWord(after[0]) || after[0] == '#' ||
			strings.IndexByte(".,-", after[0]) >= 0 && isDigit(after[1]) || after[0] == '-' && isWord(after[1]) {
			continue
		}
		n, _ := strconv.ParseInt(text[i+1:end], 10, 64)
		numbers = append(numbers, n)
	}
	return numbers
}

func isSign(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) }

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

func isWord(c byte) bool { return isDigit(c) || isLetter(c) || c == '_' }

// isSpace is \s in JavaScript, without \v and \f, which the page doesn't show.
func isSpace(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\r', '\u00a0', '\u1680', '\u2028', '\u2029', '\u202f', '\u205f', '\u3000', '\ufeff':
		return true
	}
	return '\u2000' <= r && r <= '\u200a'
}
