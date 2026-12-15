package approval

import (
	"fmt"
	"os"
	"runtime"
	"strings"
)

// Shell parsing: the reviewer NEVER sees the raw command string.

// Segment is one shell command after the control-operator split (|; && || & newlines).
type Segment struct {
	Words        []string
	Op           string
	Substitution bool // a $(...) or `...` rides in this segment's words
}

// Parsed is the reviewer-visible command: the canonical rebuilt form plus its segments.
// ParseError non-nil means the text never parsed clean (an unclosed quote stays
// literal) - the caller treats that as would-interrupt, never as safe.
type Parsed struct {
	Canonical string
	Segments  []Segment
	ParseErr  error
	// Shell is the language the command was read in: the host shell's (shellPosix,
	// shellCmd, shellPowerShell). Empty means the POSIX default.
	Shell string
}

// envLookup resolves one variable name for expansion. The shell tool runs commands
// under the process environment, so "known vars" are exactly the ones the environment
// answers; unknown names stay visible (they may be the command's business - do not
// invent a value for them and never pass through the caller's shell semantics).
func envLookup(name string) (string, bool) { return os.LookupEnv(name) }

func Parse(command string) Parsed {
	tz := &tokenizer{out: make([]token, 0, 16)}
	if err := tz.run(command); err != nil {
		e := fmt.Errorf("shell parse: %w", err)
		// Fail visible: hand back the raw text as one segment.
		return Parsed{
			Canonical: command,
			Segments:  []Segment{{Words: []string{command}}},
			ParseErr:  e,
			Shell:     shellPosix,
		}
	}
	p := assemble(tz.out)
	p.Canonical = stringJoin(p.Segments)
	p.Shell = shellPosix
	return p
}

// Shell kinds the gate reads. The setting is a shell id (`shell` in config.yaml):
// "powershell" and "cmd" on Windows, anything else POSIX.
const (
	shellPosix      = "posix"
	shellCmd        = "cmd"
	shellPowerShell = "powershell"
)

// shellKind maps a shell setting to the language the gate parses. Empty means the
// platform default (cmd on Windows, sh elsewhere).
func shellKind(shell string) string {
	switch strings.ToLower(strings.TrimSpace(shell)) {
	case shellPowerShell, "pwsh":
		return shellPowerShell
	case shellCmd:
		return shellCmd
	case "":
		if runtime.GOOS == "windows" {
			return shellCmd
		}
		return shellPosix
	}
	return shellPosix
}

// ParseFor parses a command in the language of the host's shell. On Windows the
// backslash is a path separator (never an escape), PowerShell's backtick is the escape
// char and $(...) its subexpression; a POSIX command parses as before.
func ParseFor(shell, command string) Parsed {
	kind := shellKind(shell)
	if kind == shellPosix {
		return Parse(command)
	}
	tz := &tokenizer{out: make([]token, 0, 16)}
	if err := tz.runWindows(command, kind == shellPowerShell); err != nil {
		e := fmt.Errorf("shell parse: %w", err)
		return Parsed{
			Canonical: command,
			Segments:  []Segment{{Words: []string{command}}},
			ParseErr:  e,
			Shell:     kind,
		}
	}
	p := assemble(tz.out)
	p.Canonical = stringJoin(p.Segments)
	p.Shell = kind
	return p
}

func assemble(toks []token) Parsed {
	p := Parsed{Segments: make([]Segment, 0, 4)}
	cur := Segment{}
	for _, t := range toks {
		if t.op {
			if len(cur.Words) > 0 || cur.Op != "" {
				p.Segments = append(p.Segments, cur)
			}
			if len(p.Segments) > 0 {
				// trailing op becomes the PREVIOUS segment's chain
				p.Segments[len(p.Segments)-1].Op = t.text
			}
			cur = Segment{}
			continue
		}
		cur.Words = append(cur.Words, t.text)
		if t.subst {
			cur.Substitution = true
		}
	}
	if len(cur.Words) > 0 {
		p.Segments = append(p.Segments, cur)
	}
	return p
}

func stringJoin(segs []Segment) string {
	var sb strings.Builder
	for i, s := range segs {
		if i > 0 {
			op := segs[i-1].Op
			if op == "" {
				op = ";"
			}
			sb.WriteString(" " + op + " ")
		}
		for j, w := range s.Words {
			if j > 0 {
				sb.WriteString(" ")
			}
			sb.WriteString(w)
		}
	}
	return sb.String()
}

type token struct {
	text  string
	op    bool // a control operator (| ; && || & ( ))
	subst bool // carries an unexpanded $(...) or `...`
}

type tokenizer struct {
	out []token
}

const (
	modeNormal = iota
	modeSingle // inside '...'
	modeDouble // inside "..."
)

// posixState carries the POSIX tokeniser's cursor so each concern lives in its own
// method: run dispatches, each helper advances i and rewrites cur/mode.
type posixState struct {
	tz    *tokenizer
	rs    []rune
	i     int
	mode  int
	cur   *token
	words []token
}

func (s *posixState) flush() {
	if s.cur.text != "" {
		s.words = append(s.words, *s.cur)
		*s.cur = token{}
	}
}

func (s *posixState) emitOp(op string) {
	s.flush()
	s.tz.out = append(s.tz.out, s.words...)
	s.words = nil
	s.tz.out = append(s.tz.out, token{op: true, text: op})
}

func (tz *tokenizer) run(input string) error {
	s := &posixState{tz: tz, rs: []rune(input), cur: &token{}}
	for s.i < len(s.rs) {
		r := s.rs[s.i]
		switch {
		case r == '\\' && s.mode != modeSingle && s.i+1 < len(s.rs):
			s.cur.text += string(s.rs[s.i+1])
			s.i += 2
		case r == '\'' || r == '"':
			s.quote(r)
		case s.mode == modeNormal && (r == '|' || r == ';' || r == '&'):
			if err := s.controlOp(); err != nil {
				return err
			}
		case s.mode == modeNormal && (r == '(' || r == ')'):
			if err := s.paren(); err != nil {
				return err
			}
		case r == '\n' && s.mode == modeNormal:
			s.newline()
		case r == ' ' || r == '	' || r == '\r':
			s.space(r)
		case r == '~' && s.mode == modeNormal && s.cur.text == "":
			s.tilde()
		case r == '$' && s.mode != modeSingle:
			s.dollar()
		case r == '`' && s.mode != modeSingle:
			s.backtick()
		default:
			s.cur.text += string(r)
			s.i++
		}
	}
	if s.mode != modeNormal {
		return fmt.Errorf("unterminated %s quote", map[int]string{modeSingle: "single", modeDouble: "double"}[s.mode])
	}
	s.flush()
	tz.out = append(tz.out, s.words...)
	return nil
}

func (s *posixState) quote(r rune) {
	target, other := modeSingle, modeDouble
	if r == '"' {
		target, other = modeDouble, modeSingle
	}
	switch s.mode {
	case target:
		s.mode = modeNormal
	case other:
		s.cur.text += string(r)
	default:
		s.mode = target
	}
	s.i++
}

// controlOp classifies a control operator or fd-prefixed redirect. fd-prefixed redirect
// forms (2>, 2>>, 2>&1, &>) are classified BEFORE control operators: '&' inside a
// redirect is never a background operator.
func (s *posixState) controlOp() error {
	r := s.rs[s.i]
	if r == '&' {
		switch {
		case isRedirectOpForm(s.cur.text):
			s.cur.text += "&"
			s.i++
			for s.i < len(s.rs) && s.rs[s.i] >= '0' && s.rs[s.i] <= '9' {
				s.cur.text += string(s.rs[s.i])
				s.i++
			}
			return nil
		case s.cur.text == "" && s.i+1 < len(s.rs) && s.rs[s.i+1] == '>':
			s.cur.text = "&>"
			s.i += 2
			if s.i < len(s.rs) && s.rs[s.i] == '>' {
				s.cur.text = "&>>"
				s.i++
			}
			return nil
		}
	}
	if isRedirectOpForm(s.cur.text) || isDupAwaiting(s.cur.text) {
		// Fail visible: a control operator arriving while a redirect token still awaits its
		// operand (2>, >>, 2>&) cannot be classified - never fold or reshape it silently.
		return fmt.Errorf("unclassified redirect shape near %q", s.cur.text)
	}
	if s.i+1 < len(s.rs) && s.rs[s.i+1] == r && (r == '|' || r == '&') {
		s.emitOp(string(r) + string(s.rs[s.i+1]))
		s.i += 2
		return nil
	}
	s.emitOp(string(r))
	s.i++
	return nil
}

func (s *posixState) paren() error {
	if isRedirectOpForm(s.cur.text) || isDupAwaiting(s.cur.text) {
		return fmt.Errorf("unclassified redirect shape near %q", s.cur.text)
	}
	s.emitOp(string(s.rs[s.i]))
	s.i++
	return nil
}

func (s *posixState) newline() {
	s.flush()
	if len(s.words) > 0 || s.cur.text != "" {
		s.tz.out = append(s.tz.out, s.words...)
		s.words = nil
		s.tz.out = append(s.tz.out, token{op: true, text: ";"})
	}
	s.i++
}

func (s *posixState) space(r rune) {
	if s.mode == modeNormal {
		s.flush()
	} else {
		s.cur.text += string(r)
	}
	s.i++
}

func (s *posixState) tilde() {
	if s.i+1 < len(s.rs) && isUserWord(s.rs[s.i+1]) {
		s.cur.text += "~"
		s.i++
		return
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		s.cur.text += "~"
	} else {
		s.cur.text += home
	}
	s.i++
}

func (s *posixState) dollar() {
	rs := s.rs
	i := s.i
	next := ""
	if i+1 < len(rs) {
		next = string(rs[i+1])
	}
	switch {
	case next == "(" || next == "{":
		sub, ni, err := scanSub(rs, i, s.mode)
		if err != nil {
			// a $( that never closes stays literal text to word end.
			s.cur.text += string(rs[i:])
			s.cur.subst = true
			s.i = len(rs)
			return
		}
		s.cur.text += sub
		s.cur.subst = true
		s.i = ni
	case i+1 < len(rs) && isNameStart(rs[i+1]):
		j := i + 1
		for j < len(rs) && isNameRune(rs[j]) {
			j++
		}
		name := string(rs[i+1 : j])
		if v, ok := envLookup(name); ok {
			s.cur.text += v
		} else {
			s.cur.text += "$" + name
		}
		s.i = j
	default:
		s.cur.text += "$"
		s.i++
		if s.i < len(rs) && rs[s.i] != '"' && rs[s.i] != ' ' {
			s.cur.text += string(rs[s.i])
			s.i++
		}
	}
}

// backtick keeps a backtick substitution visible to its closing pair.
func (s *posixState) backtick() {
	rs := s.rs
	i := s.i
	end := -1
	for j := i + 1; j < len(rs); j++ {
		if rs[j] == '`' {
			end = j
			break
		}
	}
	if end < 0 {
		s.cur.text += string(rs[i:])
		s.cur.subst = true
		s.i = len(rs)
		return
	}
	s.cur.text += string(rs[i : end+1])
	s.cur.subst = true
	s.i = end + 1
}

// runWindows tokenises a command in the Windows shells' language: the backslash is a
// path separator (never an escape), PowerShell's backtick is the escape char (cmd's
// caret), and a PowerShell $(...) is the one subexpression that runs code. Quotes,
// pipes and the control operators split the same way as POSIX so the rule set reads
// the command's shape.
func (tz *tokenizer) runWindows(input string, ps bool) error {
	cur := &token{}
	var words []token
	flush := func() {
		if cur.text != "" {
			words = append(words, *cur)
			*cur = token{}
		}
	}
	consumeWord := func() { flush() }
	emitOp := func(op string) {
		consumeWord()
		tz.out = append(tz.out, words...)
		words = nil
		tz.out = append(tz.out, token{op: true, text: op})
	}
	mode := modeNormal
	escape := '^'
	if ps {
		escape = '`'
	}
	rs := []rune(input)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case ps && mode == modeNormal && r == '@':
			if body, end, ok, closed := psHereString(rs, i); ok {
				if !closed {
					return fmt.Errorf("unterminated here-string")
				}
				cur.text += body
				i = end - 1
				continue
			}
			cur.text += "@"
		case r == escape && mode != modeSingle && i+1 < len(rs):
			cur.text += string(rs[i+1])
			i++
		case r == '\'':
			if mode == modeSingle {
				mode = modeNormal
			} else if mode == modeNormal {
				mode = modeSingle
			} else {
				cur.text += "'"
			}
		case r == '"':
			if mode == modeDouble {
				mode = modeNormal
			} else if mode == modeNormal {
				mode = modeDouble
			} else {
				cur.text += "\""
			}
		case ps && mode != modeSingle && r == '$':
			if i+1 < len(rs) && rs[i+1] == '(' {
				sub, ni, err := scanSub(rs, i, mode)
				if err != nil {
					cur.text += string(rs[i:])
					cur.subst = true
					i = len(rs)
					continue
				}
				cur.text += sub
				cur.subst = true
				i = ni - 1
				continue
			}
			cur.text += "$"
		case mode == modeNormal && (r == '|' || r == ';' || r == '&'):
			if i+1 < len(rs) && rs[i+1] == r && (r == '|' || r == '&') {
				emitOp(string(r) + string(rs[i+1]))
				i++
				continue
			}
			emitOp(string(r))
		case mode == modeNormal && (r == '(' || r == ')'):
			emitOp(string(r))
		case r == '\n' && mode == modeNormal:
			consumeWord()
			if len(words) > 0 || cur.text != "" {
				tz.out = append(tz.out, words...)
				words = nil
				tz.out = append(tz.out, token{op: true, text: ";"})
			}
		case r == ' ' || r == '\t' || r == '\r':
			if mode == modeNormal {
				consumeWord()
			} else {
				cur.text += string(r)
			}
		default:
			cur.text += string(r)
		}
	}
	if mode != modeNormal {
		return fmt.Errorf("unterminated %s quote", map[int]string{modeSingle: "single", modeDouble: "double"}[mode])
	}
	consumeWord()
	tz.out = append(tz.out, words...)
	return nil
}

// psHereString reads one PowerShell here-string starting at rs[i] (`@'` or `@"` at the
// end of a line). The literal body runs to a line that starts with the matching quote and
// '@' and holds nothing else, as PowerShell's terminator rule requires. Nothing inside
// the body is code: quotes, newlines and comment slashes stay text. An unterminated
// here-string consumes the rest of the input and reports closed=false so the tokeniser
// fails visible instead of flipping into a quote state the body opened.
func psHereString(rs []rune, i int) (body string, end int, ok, closed bool) {
	if i+2 >= len(rs) || rs[i] != '@' || (rs[i+1] != '\'' && rs[i+1] != '"') {
		return "", 0, false, false
	}
	if rs[i+2] != '\n' && rs[i+2] != '\r' {
		return "", 0, false, false
	}
	quote := rs[i+1]
	start := i + 3
	if rs[i+2] == '\r' && start < len(rs) && rs[start] == '\n' {
		start++
	}
	for k := start; k < len(rs); {
		atLineStart := k == start || rs[k-1] == '\n'
		if atLineStart && k+1 < len(rs) && rs[k] == quote && rs[k+1] == '@' && blankRestOfLine(rs, k+2) {
			return string(rs[start:k]), k + 2, true, true
		}
		for k < len(rs) && rs[k] != '\n' {
			k++
		}
		if k < len(rs) {
			k++
		}
	}
	return string(rs[start:]), len(rs), true, false
}

// blankRestOfLine reports whether only spaces, tabs or a carriage return follow a
// here-string terminator before the line ends.
func blankRestOfLine(rs []rune, k int) bool {
	for ; k < len(rs) && rs[k] != '\n'; k++ {
		if rs[k] != ' ' && rs[k] != '	' && rs[k] != '\r' {
			return false
		}
	}
	return true
}

// psHereStringPlaceholder replaces a here-string body in the text-level checks: one word
// with no separator, so the fence and the read proof see the argument and not its text.
const psHereStringPlaceholder = "herestring"

// maskPSHereStrings replaces every PowerShell here-string with an opaque word so the
// text-level fence and the read proof never read its body as code.
func maskPSHereStrings(command string) string {
	rs := []rune(command)
	var b strings.Builder
	for i := 0; i < len(rs); {
		if _, end, ok, _ := psHereString(rs, i); ok {
			b.WriteString(psHereStringPlaceholder)
			i = end
			continue
		}
		b.WriteRune(rs[i])
		i++
	}
	return b.String()
}

func isRedirectOpForm(w string) bool {
	switch strings.TrimLeft(w, "0123456789") {
	case ">", ">>", "<":
		return true
	}
	return false
}

// isDupAwaiting reports an fd-dup redirect whose '&' was consumed but whose operand
// never arrived (2>&, <&).
func isDupAwaiting(w string) bool {
	switch strings.TrimLeft(w, "0123456789") {
	case ">&", "<&":
		return true
	}
	return false
}

func isUserWord(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-'
}

func isNameStart(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_'
}

func isNameRune(r rune) bool {
	return isNameStart(r) || r >= '0' && r <= '9'
}

func scanSub(rs []rune, i int, mode int) (string, int, error) {
	if rs[i+1] == '{' {
		for j := i + 2; j < len(rs); j++ {
			if rs[j] == '}' {
				return string(rs[i : j+1]), j + 1, nil
			}
		}
		return "", 0, fmt.Errorf("unterminated ${")
	}
	depth := 0
	for j := i + 1; j < len(rs); j++ {
		switch rs[j] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return string(rs[i : j+1]), j + 1, nil
			}
		}
	}
	return "", 0, fmt.Errorf("unterminated $( (")
}
