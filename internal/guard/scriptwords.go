package guard

import (
	"bytes"
	"path/filepath"
	"regexp"
	"strings"
)

// scriptWords splits a shell's -c line into its simple commands, word by
// word, as the shell would: ShellCommands, which the evidence loop matches a
// test run with, reads a command line through it. It was written for the
// argv trigger, removed with the work box (ADR 65, amended 2026-12-10). A
// line it cannot split (an unclosed quote) is read as one word.

// shells are the programs whose -c argument is a command line.
var shells = map[string]bool{"bash": true, "sh": true, "zsh": true, "dash": true, "ksh": true}

// scriptCommand is one simple command of a -c line as ShellCommands reads
// it: its words, assignments before the program included, the files its
// redirections name, whether it runs inside a command substitution, and
// whether its output goes into a pipe.
type scriptCommand struct {
	words   []string
	targets []string
	sub     bool
	piped   bool
}

var assignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// keywords open a compound command; the word after one is a program.
var keywords = map[string]bool{"if": true, "then": true, "elif": true, "else": true, "do": true, "while": true, "until": true, "!": true, "{": true}

// program is the index of a command's program among words: the first word
// that is not an assignment or a keyword, or len(words) when there is none.
func program(words []string) int {
	for i, w := range words {
		if !assignment.MatchString(w) && !keywords[w] {
			return i
		}
	}
	return len(words)
}

// scriptWords splits a shell's -c line into its simple commands for the argv
// trigger. Unlike shellLine it reads lines with variables, substitutions,
// subshells, background jobs and redirections, since it only says which
// words a line holds, never that the line is safe: the inside of a $(...)
// or a backquoted command and of a subshell is a command of its own, a
// redirection's target is a file the command names, and a here-document's
// body is data, as it was when the whole line was one word. A backslash
// before a newline joins the lines, as in the shell. It reports false for a
// line it cannot split.
func scriptWords(line string) ([]scriptCommand, bool) {
	line = strings.ReplaceAll(line, "\\\n", "")
	var (
		out     []scriptCommand
		cur     scriptCommand
		word    strings.Builder
		in      bool
		target  bool     // the word being read is a redirection's target
		pending []string // the delimiters of here-documents whose bodies start at the next newline
		nesting []byte   // the open $( (s) and ( (p) around the command being read
		tick    bool     // inside a backquoted command
	)
	endWord := func() {
		if !in {
			return
		}
		if target {
			cur.targets = append(cur.targets, word.String())
			target = false
		} else {
			cur.words = append(cur.words, word.String())
		}
		word.Reset()
		in = false
	}
	endCommand := func() {
		endWord()
		if len(cur.words) > 0 || len(cur.targets) > 0 {
			cur.sub = tick || bytes.IndexByte(nesting, 's') >= 0
			out = append(out, cur)
		}
		cur = scriptCommand{}
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == '\'':
			j := strings.IndexByte(line[i+1:], '\'')
			if j < 0 {
				return nil, false
			}
			word.WriteString(line[i+1 : i+1+j])
			in = true
			i += j + 1
		case c == '"':
			j := i + 1
			for ; j < len(line) && line[j] != '"'; j++ {
				switch {
				case line[j] == '\\' && j+1 < len(line):
					j++
				case line[j] == '$' && j+1 < len(line) && line[j+1] == '(', line[j] == '`':
					// The shell runs a substitution inside double quotes
					// too: "$(ls /etc)" is a command of its own.
					from := j + 1
					if line[j] == '$' {
						from = j + 2
					}
					end := substEnd(line, from, line[j] == '`')
					if end < 0 {
						return nil, false
					}
					inner, ok := scriptWords(line[from:end])
					if !ok {
						return nil, false
					}
					for _, cmd := range inner {
						cmd.sub = true
						out = append(out, cmd)
					}
					j = end
				}
			}
			if j >= len(line) {
				return nil, false
			}
			for k := i + 1; k < j; k++ {
				if line[k] == '\\' && k+1 < j && strings.IndexByte("\"\\$`", line[k+1]) >= 0 {
					k++
				}
				word.WriteByte(line[k])
			}
			in = true
			i = j
		case c == '\\':
			if i+1 >= len(line) {
				return nil, false
			}
			word.WriteByte(line[i+1])
			in = true
			i++
		case c == ' ' || c == '\t':
			endWord()
		case c == '$' && i+1 < len(line) && line[i+1] == '(':
			endCommand()
			nesting = append(nesting, 's')
			i++
		case c == '&' && i+1 < len(line) && line[i+1] == '>':
			// &> and &>> send both streams to the file that follows.
			endWord()
			for i+1 < len(line) && line[i+1] == '>' {
				i++
			}
			target = true
		case c == '<' || c == '>':
			// Digits just before the operator are a file descriptor.
			if in && !target && strings.Trim(word.String(), "0123456789") == "" {
				word.Reset()
				in = false
			}
			endWord()
			if c == '<' && i+1 < len(line) && line[i+1] == '<' {
				if i+2 < len(line) && line[i+2] == '<' { // a here-string: the word after it is text
					i = wordEnd(line, i+3)
					continue
				}
				// A here-document: its delimiter follows, and its body
				// starts at the next newline.
				start := i + 2
				if start < len(line) && line[start] == '-' {
					start++
				}
				end := wordEnd(line, start)
				pending = append(pending, strings.Trim(strings.TrimSpace(line[start:end+1]), `'"\`))
				i = end
				continue
			}
			for i+1 < len(line) && (line[i+1] == '>' || line[i+1] == '<' || line[i+1] == '|') {
				i++
			}
			if i+1 < len(line) && line[i+1] == '&' {
				// >&2 and 2>&1 duplicate a descriptor, >&- closes one; any
				// other word is a file, as after &>: >&/path sends both
				// streams there.
				i++
				fd := false
				for i+1 < len(line) && strings.IndexByte("0123456789-", line[i+1]) >= 0 {
					i++
					fd = true
				}
				if fd {
					continue
				}
			}
			target = true
		case c == '|':
			// A pipe feeds the command before it, or the group a ) closed, to
			// the one after (|& with its error output too); || is an or-list,
			// which feeds nothing.
			if i+1 < len(line) && line[i+1] == '|' {
				i++
				endCommand()
				continue
			}
			if i+1 < len(line) && line[i+1] == '&' {
				i++
			}
			endCommand()
			if n := len(out); n > 0 {
				out[n-1].piped = true
			}
		case c == '\n' || c == ';' || c == '&' || c == '(' || c == ')' || c == '`':
			endCommand()
			switch {
			case c == '(':
				nesting = append(nesting, 'p')
			case c == ')' && len(nesting) > 0:
				nesting = nesting[:len(nesting)-1]
			case c == '`':
				tick = !tick
			}
			if c == '\n' {
				for _, delim := range pending {
					i = bodyEnd(line, i+1, delim)
				}
				pending = nil
			}
		default:
			word.WriteByte(c)
			in = true
		}
	}
	endCommand()
	return out, true
}

// substEnd returns the index that closes a substitution whose inside starts
// at start: the next backquote of a backquoted command (tick), else the
// matching ) of a $(; -1 when nothing closes it. Quotes and escapes inside a
// $( are skipped.
func substEnd(line string, start int, tick bool) int {
	if tick {
		for k := start; k < len(line); k++ {
			switch line[k] {
			case '\\':
				k++
			case '`':
				return k
			}
		}
		return -1
	}
	depth := 1
	for k := start; k < len(line); k++ {
		switch line[k] {
		case '\\':
			k++
		case '\'':
			j := strings.IndexByte(line[k+1:], '\'')
			if j < 0 {
				return -1
			}
			k += j + 1
		case '"':
			for k++; k < len(line) && line[k] != '"'; k++ {
				if line[k] == '\\' {
					k++
				}
			}
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return k
			}
		}
	}
	return -1
}

// wordEnd returns the index of the last character of the word that starts
// at or after start, past any blanks before it: a word ends at a blank, a
// newline or an operator.
func wordEnd(line string, start int) int {
	j := start
	for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
		j++
	}
	for j < len(line) && strings.IndexByte(" \t\n;|&<>()", line[j]) < 0 {
		j++
	}
	return j - 1
}

// bodyEnd returns the index of the newline that ends a here-document's
// closing line, the body starting at start, or the last index of line when
// no line closes it.
func bodyEnd(line string, start int, delim string) int {
	pos := start
	for pos < len(line) {
		next := len(line)
		if end := strings.IndexByte(line[pos:], '\n'); end >= 0 {
			next = pos + end
		}
		if strings.TrimSpace(line[pos:next]) == delim {
			return min(next, len(line)-1)
		}
		pos = next + 1
	}
	return len(line) - 1
}

// ShellCommands is the simple commands a command line runs, each as its
// words from the program on, joined by single spaces: the inside of a shell's
// -c line read as scriptWords reads it, so a quoted pattern, a here-document's
// body and a redirection's target are no command, and the commands inside a
// substitution are left out. argv that is no -c line is one command. The
// evidence loop matches the commands a report cites against these (ADR 32,
// amended 2026-10-16): read by its plain words, every line of a heredoc and
// every word after a | inside a grep pattern had counted as a program run.
// A line scriptWords cannot split gives nil.
func ShellCommands(argv []string) []string {
	if len(argv) == 0 {
		return nil
	}
	if len(argv) < 3 || !shells[filepath.Base(argv[0])] || argv[1] != "-c" {
		return []string{strings.Join(argv, " ")}
	}
	cmds, ok := scriptWords(argv[2])
	if !ok {
		return nil
	}
	var out []string
	for _, c := range cmds {
		if c.sub {
			continue
		}
		if p := program(c.words); p < len(c.words) {
			out = append(out, strings.Join(c.words[p:], " "))
		}
	}
	return out
}
