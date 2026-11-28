package scim

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	maxFilterLen   = 2048
	maxFilterDepth = 20
)

// Filter is a parsed SCIM filter expression (RFC 7644 §3.4.2.2).
type Filter interface {
	Match(res map[string]any) bool
}

// ParseFilter parses a SCIM filter. Errors are *Error{400, "invalidFilter"}.
func ParseFilter(s string) (Filter, error) {
	f, err := parseFilter(s, "")
	if err != nil {
		return nil, Errorf(400, "invalidFilter", "%s", err.Error())
	}
	return f, nil
}

// SimpleEq returns (attr, value, true) when f is exactly `attr eq "string"`
// on a core-schema attribute. attr is lower-cased with any URN prefix removed.
func SimpleEq(f Filter) (attr, value string, ok bool) {
	c, isCmp := f.(*cmpFilter)
	if !isCmp || c.op != "eq" || c.path.schema != "" {
		return "", "", false
	}
	v, isStr := c.val.(string)
	if !isStr {
		return "", "", false
	}
	return strings.ToLower(strings.Join(c.path.names, ".")), v, true
}

// parseError is an internal error carrying only a message; callers wrap it
// into the right *Error (invalidFilter or invalidPath).
type parseError string

func (e parseError) Error() string { return string(e) }

func perr(format string, a ...any) error {
	return parseError(fmt.Sprintf(format, a...))
}

// attrPath is an attribute path with an optional extension schema container.
// schema is "" for core attributes and the extension URN otherwise.
type attrPath struct {
	schema string
	names  []string
}

func hasURNPrefix(s string) bool {
	return len(s) >= 4 && strings.EqualFold(s[:4], "urn:")
}

func isCoreSchema(urn string) bool {
	return strings.EqualFold(urn, SchemaUser) || strings.EqualFold(urn, SchemaGroup)
}

func parseAttrPath(s string) (attrPath, error) {
	var p attrPath
	rest := s
	if hasURNPrefix(s) {
		i := strings.LastIndexByte(s, ':')
		urn := s[:i]
		rest = s[i+1:]
		switch {
		case isCoreSchema(urn):
		case strings.EqualFold(urn, SchemaEnterprise):
			p.schema = SchemaEnterprise
		default:
			p.schema = urn
		}
	}
	if rest == "" {
		return p, perr("invalid attribute path %q", s)
	}
	for _, n := range strings.Split(rest, ".") {
		if !validAttrName(n) {
			return p, perr("invalid attribute path %q", s)
		}
		p.names = append(p.names, n)
	}
	return p, nil
}

func validAttrName(n string) bool {
	if n == "" {
		return false
	}
	for i := 0; i < len(n); i++ {
		c := n[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		case i == 0 && c == '$':
		case i > 0 && (c >= '0' && c <= '9' || c == '-' || c == '_'):
		default:
			return false
		}
	}
	return true
}

// ---- lexer ----

type tokKind int

const (
	tkEOF tokKind = iota
	tkLParen
	tkRParen
	tkLBrack
	tkRBrack
	tkString
	tkNumber
	tkWord
)

type token struct {
	kind tokKind
	text string
	str  string
	num  float64
	pos  int
}

func isWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		c == '_' || c == '-' || c == '.' || c == ':' || c == '$'
}

func lex(s string) ([]token, error) {
	var toks []token
	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '(' || c == ')' || c == '[' || c == ']':
			k := map[byte]tokKind{'(': tkLParen, ')': tkRParen, '[': tkLBrack, ']': tkRBrack}[c]
			toks = append(toks, token{kind: k, text: string(c), pos: i})
			i++
		case c == '"':
			j := i + 1
			for ; j < len(s); j++ {
				if s[j] == '\\' {
					j++
					continue
				}
				if s[j] == '"' {
					break
				}
			}
			if j >= len(s) {
				return nil, perr("unterminated string at offset %d", i)
			}
			var v string
			if err := json.Unmarshal([]byte(s[i:j+1]), &v); err != nil {
				return nil, perr("invalid string at offset %d", i)
			}
			toks = append(toks, token{kind: tkString, text: s[i : j+1], str: v, pos: i})
			i = j + 1
		case c == '-' || c >= '0' && c <= '9':
			j := i + 1
			for j < len(s) && strings.IndexByte("0123456789.eE+-", s[j]) >= 0 {
				j++
			}
			f, err := strconv.ParseFloat(s[i:j], 64)
			if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
				return nil, perr("invalid number %q at offset %d", s[i:j], i)
			}
			toks = append(toks, token{kind: tkNumber, text: s[i:j], num: f, pos: i})
			i = j
		case isWordByte(c):
			j := i
			for j < len(s) && isWordByte(s[j]) {
				j++
			}
			toks = append(toks, token{kind: tkWord, text: s[i:j], pos: i})
			i = j
		default:
			return nil, perr("unexpected character %q at offset %d", c, i)
		}
	}
	return append(toks, token{kind: tkEOF, pos: len(s)}), nil
}

// ---- parser ----

var compareOps = map[string]bool{
	"eq": true, "ne": true, "co": true, "sw": true, "ew": true,
	"gt": true, "ge": true, "lt": true, "le": true,
}

type parser struct {
	toks  []token
	i     int
	depth int
}

func parseFilter(s, parent string) (Filter, error) {
	if len(s) > maxFilterLen {
		return nil, perr("filter longer than %d bytes", maxFilterLen)
	}
	if strings.TrimSpace(s) == "" {
		return nil, perr("empty filter")
	}
	toks, err := lex(s)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks}
	f, err := p.parseOr(parent)
	if err != nil {
		return nil, err
	}
	if t := p.peek(); t.kind != tkEOF {
		return nil, perr("unexpected %q at offset %d", t.text, t.pos)
	}
	return f, nil
}

func (p *parser) peek() token { return p.toks[p.i] }

func (p *parser) next() token {
	t := p.toks[p.i]
	if t.kind != tkEOF {
		p.i++
	}
	return t
}

func (p *parser) keyword(kw string) bool {
	t := p.peek()
	return t.kind == tkWord && strings.EqualFold(t.text, kw)
}

func (p *parser) enter() error {
	p.depth++
	if p.depth > maxFilterDepth {
		return perr("filter nested deeper than %d levels", maxFilterDepth)
	}
	return nil
}

func (p *parser) expect(k tokKind, what string) error {
	if t := p.next(); t.kind != k {
		if t.kind == tkEOF {
			return perr("expected %s at end of filter", what)
		}
		return perr("expected %s at offset %d, got %q", what, t.pos, t.text)
	}
	return nil
}

func (p *parser) parseOr(parent string) (Filter, error) {
	l, err := p.parseAnd(parent)
	if err != nil {
		return nil, err
	}
	for p.keyword("or") {
		p.next()
		r, err := p.parseAnd(parent)
		if err != nil {
			return nil, err
		}
		l = &orFilter{l, r}
	}
	return l, nil
}

func (p *parser) parseAnd(parent string) (Filter, error) {
	l, err := p.parseUnary(parent)
	if err != nil {
		return nil, err
	}
	for p.keyword("and") {
		p.next()
		r, err := p.parseUnary(parent)
		if err != nil {
			return nil, err
		}
		l = &andFilter{l, r}
	}
	return l, nil
}

func (p *parser) parseUnary(parent string) (Filter, error) {
	negate := false
	if p.keyword("not") && p.toks[p.i+1].kind == tkLParen {
		p.next()
		negate = true
	}
	if p.peek().kind != tkLParen {
		if negate {
			return nil, perr("expected '(' after not")
		}
		return p.parseAttrExpr(parent)
	}
	p.next()
	if err := p.enter(); err != nil {
		return nil, err
	}
	f, err := p.parseOr(parent)
	if err != nil {
		return nil, err
	}
	if err := p.expect(tkRParen, "')'"); err != nil {
		return nil, err
	}
	p.depth--
	if negate {
		return &notFilter{f}, nil
	}
	return f, nil
}

func (p *parser) parseAttrExpr(parent string) (Filter, error) {
	t := p.next()
	if t.kind != tkWord {
		if t.kind == tkEOF {
			return nil, perr("expected attribute path at end of filter")
		}
		return nil, perr("expected attribute path at offset %d, got %q", t.pos, t.text)
	}
	path, err := parseAttrPath(t.text)
	if err != nil {
		return nil, err
	}
	full := strings.ToLower(strings.Join(path.names, "."))
	if parent != "" {
		full = parent + "." + full
	}
	if p.peek().kind == tkLBrack {
		p.next()
		if err := p.enter(); err != nil {
			return nil, err
		}
		sub, err := p.parseOr(full)
		if err != nil {
			return nil, err
		}
		if err := p.expect(tkRBrack, "']'"); err != nil {
			return nil, err
		}
		p.depth--
		return &valuePathFilter{path: path, sub: sub}, nil
	}
	opTok := p.next()
	op := strings.ToLower(opTok.text)
	if opTok.kind != tkWord || (op != "pr" && !compareOps[op]) {
		if opTok.kind == tkEOF {
			return nil, perr("expected operator after %q", t.text)
		}
		return nil, perr("unknown operator %q at offset %d", opTok.text, opTok.pos)
	}
	last := strings.ToLower(path.names[len(path.names)-1])
	c := &cmpFilter{path: path, op: op,
		caseExact: last == "id" || last == "externalid" || full == "members.value" || full == "members"}
	if op == "pr" {
		return c, nil
	}
	v := p.next()
	switch {
	case v.kind == tkString:
		c.val = v.str
	case v.kind == tkNumber:
		c.val = v.num
	case v.kind == tkWord && strings.EqualFold(v.text, "true"):
		c.val = true
	case v.kind == tkWord && strings.EqualFold(v.text, "false"):
		c.val = false
	case v.kind == tkWord && strings.EqualFold(v.text, "null"):
		c.val = nil
	case v.kind == tkEOF:
		return nil, perr("expected value after %q", opTok.text)
	default:
		return nil, perr("invalid value %q at offset %d", v.text, v.pos)
	}
	return c, nil
}

// ---- evaluation ----

type andFilter struct{ l, r Filter }
type orFilter struct{ l, r Filter }
type notFilter struct{ f Filter }

func (f *andFilter) Match(res map[string]any) bool { return f.l.Match(res) && f.r.Match(res) }
func (f *orFilter) Match(res map[string]any) bool  { return f.l.Match(res) || f.r.Match(res) }
func (f *notFilter) Match(res map[string]any) bool { return !f.f.Match(res) }

type cmpFilter struct {
	path      attrPath
	op        string
	val       any
	caseExact bool
}

type valuePathFilter struct {
	path attrPath
	sub  Filter
}

func (f *valuePathFilter) Match(res map[string]any) bool {
	for _, v := range resolve(res, f.path) {
		if m, ok := v.(map[string]any); ok && f.sub.Match(m) {
			return true
		}
	}
	return false
}

func (f *cmpFilter) Match(res map[string]any) bool {
	vals := resolve(res, f.path)
	switch {
	case f.op == "pr":
		return anyPresent(vals)
	case f.val == nil:
		switch f.op {
		case "eq":
			return !anyPresent(vals)
		case "ne":
			return anyPresent(vals)
		}
		return false
	case f.op == "ne":
		for _, v := range vals {
			if compare(v, "eq", f.val, f.caseExact) {
				return false
			}
		}
		return true
	}
	for _, v := range vals {
		if compare(v, f.op, f.val, f.caseExact) {
			return true
		}
	}
	return false
}

// lookupKey finds a key case-insensitively (exact match preferred).
func lookupKey(m map[string]any, name string) (string, bool) {
	if _, ok := m[name]; ok {
		return name, true
	}
	for k := range m {
		if strings.EqualFold(k, name) {
			return k, true
		}
	}
	return "", false
}

func lookup(m map[string]any, name string) (any, bool) {
	k, ok := lookupKey(m, name)
	if !ok {
		return nil, false
	}
	return m[k], true
}

// resolve returns all values at path, flattening multi-valued attributes.
func resolve(res map[string]any, p attrPath) []any {
	var root any = res
	if p.schema != "" {
		v, ok := lookup(res, p.schema)
		if !ok {
			return nil
		}
		root = v
	}
	cur := []any{root}
	for _, name := range p.names {
		var next []any
		for _, v := range cur {
			m, ok := v.(map[string]any)
			if !ok {
				continue
			}
			x, ok := lookup(m, name)
			if !ok {
				continue
			}
			if arr, ok := x.([]any); ok {
				next = append(next, arr...)
			} else {
				next = append(next, x)
			}
		}
		cur = next
	}
	return cur
}

func present(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

func anyPresent(vals []any) bool {
	for _, v := range vals {
		if present(v) {
			return true
		}
	}
	return false
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	}
	return 0, false
}

func parseBool(s string) (bool, bool) {
	switch {
	case strings.EqualFold(s, "true"):
		return true, true
	case strings.EqualFold(s, "false"):
		return false, true
	}
	return false, false
}

// compare evaluates `actual op expected` for every op except pr and ne.
func compare(actual any, op string, expected any, caseExact bool) bool {
	if m, ok := actual.(map[string]any); ok {
		v, ok := lookup(m, "value")
		if !ok {
			return false
		}
		actual = v
	}
	switch e := expected.(type) {
	case string:
		switch a := actual.(type) {
		case string:
			return compareStrings(a, op, e, caseExact)
		case bool:
			b, ok := parseBool(e)
			return op == "eq" && ok && a == b
		default:
			af, ok1 := toFloat(a)
			ef, ok2 := toFloat(e)
			return ok1 && ok2 && compareNumbers(af, op, ef)
		}
	case bool:
		switch a := actual.(type) {
		case bool:
			return op == "eq" && a == e
		case string:
			b, ok := parseBool(a)
			return op == "eq" && ok && b == e
		}
	case float64:
		af, ok := toFloat(actual)
		return ok && compareNumbers(af, op, e)
	}
	return false
}

func compareStrings(a, op, e string, caseExact bool) bool {
	if !caseExact {
		a, e = asciiLower(a), asciiLower(e)
	}
	switch op {
	case "eq":
		return a == e
	case "co":
		return strings.Contains(a, e)
	case "sw":
		return strings.HasPrefix(a, e)
	case "ew":
		return strings.HasSuffix(a, e)
	case "gt":
		return a > e
	case "ge":
		return a >= e
	case "lt":
		return a < e
	case "le":
		return a <= e
	}
	return false
}

func compareNumbers(a float64, op string, e float64) bool {
	switch op {
	case "eq":
		return a == e
	case "gt":
		return a > e
	case "ge":
		return a >= e
	case "lt":
		return a < e
	case "le":
		return a <= e
	}
	return false
}

// eqTerms returns the attribute values implied by a filter made only of
// `attr eq value` terms joined by "and" (used to create a missing element).
func eqTerms(f Filter) (map[string]any, bool) {
	switch x := f.(type) {
	case *cmpFilter:
		if x.op != "eq" || x.val == nil || x.path.schema != "" || len(x.path.names) != 1 {
			return nil, false
		}
		return map[string]any{x.path.names[0]: x.val}, true
	case *andFilter:
		l, ok := eqTerms(x.l)
		if !ok {
			return nil, false
		}
		r, ok := eqTerms(x.r)
		if !ok {
			return nil, false
		}
		for k, v := range r {
			l[k] = v
		}
		return l, true
	}
	return nil, false
}

// asciiLower folds only A–Z. Unicode case mapping would make distinct names equal ("K" Kelvin sign → "k",
// "İ" → "i"), so a filter could match another person's account.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}
