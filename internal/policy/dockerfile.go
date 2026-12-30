package policy

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Base is an image a Dockerfile builds from: a FROM that names an image, not
// an earlier stage or scratch.
type Base struct {
	// Image is the reference, its build arguments filled in.
	Image string
	// Line is the FROM's line in the file.
	Line int
}

// stage is one FROM of a Dockerfile and what it uses.
type stage struct {
	name string
	base string
	line int
	// uses are the stages it reads: its FROM's, COPY --from's and RUN
	// --mount from's, by name or index.
	uses []string
}

// Bases are the images a build of content builds from: the FROMs of target
// ("" the last stage) and of every stage it uses, in file order. The build
// arguments args fill the FROMs' ${NAME}s, over the ARG defaults before the
// first FROM.
func Bases(content []byte, target string, args [][2]string) ([]Base, error) {
	given := map[string]string{}
	for _, kv := range args {
		given[kv[0]] = kv[1]
	}
	global := map[string]string{}
	var stages []stage
	for _, in := range instructions(content) {
		switch in.name {
		case "ARG":
			if len(stages) > 0 {
				continue // a stage's ARG is in its scope only, not FROM's
			}
			for _, w := range words(in.args) {
				name, def, hasDef := strings.Cut(w, "=")
				switch v, ok := given[name]; {
				case ok:
					global[name] = v
				case hasDef:
					global[name] = expand(def, global)
				default:
					global[name] = ""
				}
			}
		case "FROM":
			s, err := from(in, global)
			if err != nil {
				return nil, err
			}
			stages = append(stages, s)
		case "COPY", "ADD", "RUN":
			if len(stages) == 0 {
				continue
			}
			last := &stages[len(stages)-1]
			last.uses = append(last.uses, readsFrom(in)...)
		}
	}
	if len(stages) == 0 {
		return nil, errors.New("no FROM")
	}
	end := len(stages) - 1
	if target != "" {
		if end = stageIndex(stages, target, len(stages)); end < 0 {
			return nil, fmt.Errorf("no stage %q", target)
		}
	}
	reached := map[int]bool{}
	var walk func(i int)
	walk = func(i int) {
		if reached[i] {
			return
		}
		reached[i] = true
		for _, u := range stages[i].uses {
			if j := stageIndex(stages, u, i); j >= 0 {
				walk(j)
			}
		}
	}
	walk(end)
	var out []Base
	for i, s := range stages {
		if !reached[i] || stageIndex(stages, s.base, i) >= 0 || strings.EqualFold(s.base, "scratch") {
			continue
		}
		out = append(out, Base{Image: s.base, Line: s.line})
	}
	return out, nil
}

// from is the stage a FROM starts: FROM [--platform=…] image [AS name].
func from(in instruction, global map[string]string) (stage, error) {
	ws := fromWords(in)
	if len(ws) == 0 {
		return stage{}, fmt.Errorf("line %d: FROM names no image", in.line)
	}
	s := stage{base: expand(ws[0], global), line: in.line}
	if len(ws) >= 3 && strings.EqualFold(ws[1], "AS") {
		s.name = ws[2]
	}
	s.uses = []string{s.base}
	return s, nil
}

// readsFrom are the stages or images an instruction reads: COPY and ADD
// --from=, RUN --mount=…,from=.
func readsFrom(in instruction) []string {
	var out []string
	for _, w := range words(in.args) {
		if !strings.HasPrefix(w, "--") {
			break
		}
		if v, ok := strings.CutPrefix(w, "--from="); ok {
			out = append(out, v)
		}
		if v, ok := strings.CutPrefix(w, "--mount="); ok {
			for _, kv := range strings.Split(v, ",") {
				if f, ok := strings.CutPrefix(kv, "from="); ok {
					out = append(out, f)
				}
			}
		}
	}
	return out
}

// stageIndex is the stage ref names among stages[:before], by name or
// index; -1 when it names none.
func stageIndex(stages []stage, ref string, before int) int {
	if n, err := strconv.Atoi(ref); err == nil {
		if n >= 0 && n < before {
			return n
		}
		return -1
	}
	for i := 0; i < before; i++ {
		if stages[i].name != "" && strings.EqualFold(stages[i].name, ref) {
			return i
		}
	}
	return -1
}

// instruction is one instruction of a Dockerfile, its continued lines
// joined.
type instruction struct {
	name string
	args string
	line int
}

// instructions are content's instructions: comments and blank lines left
// out, lines ending in a backslash joined to the next.
func instructions(content []byte) []instruction {
	var out []instruction
	var cur strings.Builder
	start, n := 0, 0
	sc := bufio.NewScanner(bytes.NewReader(content))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if cur.Len() == 0 {
			start = n
		}
		if body, more := strings.CutSuffix(line, `\`); more {
			cur.WriteString(body + " ")
			continue
		}
		cur.WriteString(line)
		name, args, _ := strings.Cut(cur.String(), " ")
		out = append(out, instruction{name: strings.ToUpper(name), args: strings.TrimSpace(args), line: start})
		cur.Reset()
	}
	return out
}

// words splits s on spaces, keeping quoted parts whole and unquoted.
func words(s string) []string {
	var out []string
	var w strings.Builder
	quote, in := rune(0), false
	for _, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '"' || r == '\''):
			quote, in = r, true
		case quote == 0 && (r == ' ' || r == '\t'):
			if in {
				out = append(out, w.String())
				w.Reset()
				in = false
			}
		default:
			w.WriteRune(r)
			in = true
		}
	}
	if in {
		out = append(out, w.String())
	}
	return out
}

// expand fills s's $NAME, ${NAME}, ${NAME:-word} and ${NAME:+word} from
// vars; a name it doesn't have is empty.
func expand(s string, vars map[string]string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '$' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		if s[i+1] == '{' {
			end := strings.IndexByte(s[i:], '}')
			if end < 0 {
				b.WriteString(s[i:])
				break
			}
			b.WriteString(braced(s[i+2:i+end], vars))
			i += end
			continue
		}
		j := i + 1
		for j < len(s) && (s[j] == '_' || s[j] >= 'A' && s[j] <= 'Z' || s[j] >= 'a' && s[j] <= 'z' || j > i+1 && s[j] >= '0' && s[j] <= '9') {
			j++
		}
		if j == i+1 {
			b.WriteByte('$')
			continue
		}
		b.WriteString(vars[s[i+1:j]])
		i = j - 1
	}
	return b.String()
}

// braced is ${expr}'s value: NAME, NAME:-word (word when NAME is empty) or
// NAME:+word (word when it isn't).
func braced(expr string, vars map[string]string) string {
	if name, word, ok := strings.Cut(expr, ":-"); ok {
		if v := vars[name]; v != "" {
			return v
		}
		return expand(word, vars)
	}
	if name, word, ok := strings.Cut(expr, ":+"); ok {
		if vars[name] != "" {
			return expand(word, vars)
		}
		return ""
	}
	return vars[expr]
}

// Given is the image a Dockerfile of one FROM delivers as it is: an
// imported service's.
type Given struct {
	// Image is the reference, its build arguments filled in.
	Image string
	// Name is it without its tag or digest; Tag and Digest are its own,
	// Digest "" when it names none.
	Name, Tag, Digest string
	// Line is the FROM's line in the file.
	Line int
}

// ImageOnly is the image content delivers: content must be one FROM with
// no stage name, with at most comments and ARGs before it, which args
// fill over their defaults. The FROM must name a tag, which is what the
// GitOps repository is given; a digest, when it names one, is what's
// delivered.
func ImageOnly(content []byte, args [][2]string) (Given, error) {
	var froms []instruction
	for _, in := range instructions(content) {
		switch {
		case in.name == "FROM":
			froms = append(froms, in)
		case in.name == "ARG" && len(froms) == 0:
		default:
			return Given{}, fmt.Errorf("line %d is %s: an image delivered as it is is one FROM, with ARGs before it", in.line, in.name)
		}
	}
	if len(froms) != 1 {
		return Given{}, fmt.Errorf("%d FROMs: an image delivered as it is is one FROM", len(froms))
	}
	if ws := fromWords(froms[0]); len(ws) > 1 {
		return Given{}, fmt.Errorf("line %d: FROM %s: a stage name is for a build", froms[0].line, strings.Join(ws, " "))
	}
	bases, err := Bases(content, "", args)
	if err != nil {
		return Given{}, err
	}
	g := Given{Image: bases[0].Image, Line: bases[0].Line}
	rest, digest, _ := strings.Cut(g.Image, "@")
	g.Name, g.Digest = rest, digest
	if i := strings.LastIndex(rest, ":"); i > strings.LastIndex(rest, "/") {
		g.Name, g.Tag = rest[:i], rest[i+1:]
	}
	if g.Tag == "" {
		return Given{}, fmt.Errorf("line %d: FROM %s names no tag: the tag is what the GitOps repository is given", g.Line, g.Image)
	}
	return g, nil
}

// fromWords are a FROM's words, its --flags left out.
func fromWords(in instruction) []string {
	var ws []string
	for _, w := range words(in.args) {
		if !strings.HasPrefix(w, "--") {
			ws = append(ws, w)
		}
	}
	return ws
}
