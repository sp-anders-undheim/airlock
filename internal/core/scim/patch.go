package scim

import (
	"bytes"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// PatchOp is one operation of a SCIM PATCH request (RFC 7644 §3.5.2).
type PatchOp struct {
	Op    string          `json:"op"`
	Path  string          `json:"path,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
}

// ParsePatch parses a PatchOp request body. JSON keys are matched
// case-insensitively. Errors are *Error{400, "invalidSyntax"}.
func ParsePatch(body []byte) ([]PatchOp, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil || top == nil {
		return nil, Errorf(400, "invalidSyntax", "request body is not a JSON object")
	}
	if raw, ok := rawKey(top, "schemas"); ok {
		var schemas []string
		if err := json.Unmarshal(raw, &schemas); err != nil {
			return nil, Errorf(400, "invalidSyntax", "schemas must be an array of strings")
		}
		if !slices.ContainsFunc(schemas, func(s string) bool { return strings.EqualFold(s, SchemaPatchOp) }) {
			return nil, Errorf(400, "invalidSyntax", "schemas must contain %s", SchemaPatchOp)
		}
	}
	raw, ok := rawKey(top, "Operations")
	if !ok {
		return nil, Errorf(400, "invalidSyntax", "missing Operations")
	}
	var rawOps []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &rawOps); err != nil {
		return nil, Errorf(400, "invalidSyntax", "Operations must be an array of objects")
	}
	if len(rawOps) == 0 {
		return nil, Errorf(400, "invalidSyntax", "Operations is empty")
	}
	if len(rawOps) > maxPatchOps {
		return nil, Errorf(400, "invalidSyntax", "too many operations (max %d)", maxPatchOps)
	}
	ops := make([]PatchOp, 0, len(rawOps))
	for i, m := range rawOps {
		if m == nil {
			return nil, Errorf(400, "invalidSyntax", "operation %d is not an object", i)
		}
		var op PatchOp
		if r, ok := rawKey(m, "op"); !ok || json.Unmarshal(r, &op.Op) != nil {
			return nil, Errorf(400, "invalidSyntax", "operation %d: op must be a string", i)
		}
		if !validOp(op.Op) {
			return nil, Errorf(400, "invalidSyntax", "operation %d: unknown op %q", i, op.Op)
		}
		if r, ok := rawKey(m, "path"); ok && string(r) != "null" {
			if json.Unmarshal(r, &op.Path) != nil {
				return nil, Errorf(400, "invalidSyntax", "operation %d: path must be a string", i)
			}
		}
		if r, ok := rawKey(m, "value"); ok {
			op.Value = slices.Clone(r)
		}
		ops = append(ops, op)
	}
	return ops, nil
}

func rawKey(m map[string]json.RawMessage, name string) (json.RawMessage, bool) {
	if v, ok := m[name]; ok {
		return v, true
	}
	for k, v := range m {
		if strings.EqualFold(k, name) {
			return v, true
		}
	}
	return nil, false
}

func validOp(op string) bool {
	switch strings.ToLower(op) {
	case "add", "replace", "remove":
		return true
	}
	return false
}

// ApplyPatch applies ops to res. It is atomic: on error res is unchanged.
// Errors are *Error with scimType invalidSyntax (unknown op), invalidPath,
// noTarget, invalidValue or mutability.
func ApplyPatch(res map[string]any, ops []PatchOp) error {
	if res == nil {
		return Errorf(500, "", "nil resource")
	}
	work := deepCopy(res).(map[string]any)
	for i, op := range ops {
		if err := applyOp(work, op); err != nil {
			if e, ok := err.(*Error); ok && len(ops) > 1 {
				e.Detail = "operation " + strconv.Itoa(i) + ": " + e.Detail
			}
			return err
		}
	}
	clear(res)
	maps.Copy(res, work)
	return nil
}

func deepCopy(v any) any {
	switch x := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, e := range x {
			m[k] = deepCopy(e)
		}
		return m
	case []any:
		s := make([]any, len(x))
		for i, e := range x {
			s[i] = deepCopy(e)
		}
		return s
	}
	return v
}

func applyOp(res map[string]any, o PatchOp) error {
	op := strings.ToLower(o.Op)
	if !validOp(op) {
		return Errorf(400, "invalidSyntax", "unknown op %q", o.Op)
	}
	var val any
	hasVal := len(bytes.TrimSpace(o.Value)) > 0
	if hasVal {
		if err := json.Unmarshal(o.Value, &val); err != nil {
			return Errorf(400, "invalidValue", "value is not valid JSON")
		}
	}
	path := strings.TrimSpace(o.Path)
	if op == "remove" {
		if path == "" {
			return Errorf(400, "noTarget", "remove requires a path")
		}
		pp, err := parsePatchPath(path)
		if err != nil {
			return err
		}
		return removeAt(res, pp, val)
	}
	if !hasVal {
		return Errorf(400, "invalidValue", "%s requires a value", op)
	}
	if path == "" {
		m, ok := val.(map[string]any)
		if !ok {
			return Errorf(400, "invalidValue", "%s without path requires an object value", op)
		}
		return applyNoPath(res, op, m)
	}
	pp, err := parsePatchPath(path)
	if err != nil {
		return err
	}
	if val == nil {
		return removeAt(res, pp, nil)
	}
	return setAt(res, pp, op, val)
}

// patchPath is a parsed PATCH path: attrPath, an optional value filter and
// an optional sub-attribute after the filter. container is set when the path
// names an extension schema itself.
type patchPath struct {
	attrPath
	container bool
	filter    Filter
	sub       string
}

func parsePatchPath(s string) (patchPath, error) {
	var pp patchPath
	if len(s) > 2*maxFilterLen {
		return pp, Errorf(400, "invalidPath", "path too long")
	}
	if hasURNPrefix(s) && !strings.ContainsRune(s, '[') {
		if isCoreSchema(s) {
			return pp, Errorf(400, "invalidPath", "invalid path %q", s)
		}
		if strings.EqualFold(s, SchemaEnterprise) {
			pp.schema, pp.container = SchemaEnterprise, true
			return pp, nil
		}
	}
	attr := s
	if i := strings.IndexByte(s, '['); i >= 0 {
		j := closingBracket(s, i)
		if j < 0 {
			return pp, Errorf(400, "invalidPath", "unbalanced brackets in path %q", s)
		}
		attr = s[:i]
		if rest := s[j+1:]; rest != "" {
			if rest[0] != '.' || !validAttrName(rest[1:]) {
				return pp, Errorf(400, "invalidPath", "invalid path %q", s)
			}
			pp.sub = rest[1:]
		}
		ap, err := parseAttrPath(attr)
		if err != nil {
			return pp, Errorf(400, "invalidPath", "%s", err.Error())
		}
		pp.attrPath = ap
		f, err := parseFilter(s[i+1:j], strings.ToLower(strings.Join(ap.names, ".")))
		if err != nil {
			return pp, Errorf(400, "invalidPath", "invalid filter in path: %s", err.Error())
		}
		pp.filter = f
	} else {
		ap, err := parseAttrPath(attr)
		if err != nil {
			return pp, Errorf(400, "invalidPath", "%s", err.Error())
		}
		pp.attrPath = ap
	}
	if pp.schema == "" {
		switch strings.ToLower(pp.names[0]) {
		case "id", "meta", "schemas":
			return pp, Errorf(400, "mutability", "attribute %q is read-only", pp.names[0])
		}
	}
	return pp, nil
}

// closingBracket returns the index of the ']' matching the '[' at open,
// skipping quoted strings, or -1.
func closingBracket(s string, open int) int {
	depth := 0
	inStr := false
	for i := open; i < len(s); i++ {
		c := s[i]
		switch {
		case inStr && c == '\\':
			i++
		case c == '"':
			inStr = !inStr
		case inStr:
		case c == '[':
			depth++
		case c == ']':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func applyNoPath(res map[string]any, op string, value map[string]any) error {
	for _, k := range slices.Sorted(maps.Keys(value)) {
		v := value[k]
		if hasURNPrefix(k) && (isCoreSchema(k) || strings.EqualFold(k, SchemaEnterprise)) {
			vm, ok := v.(map[string]any)
			if !ok {
				return Errorf(400, "invalidValue", "value of %q must be an object", k)
			}
			if isCoreSchema(k) {
				if err := applyNoPath(res, op, vm); err != nil {
					return err
				}
				continue
			}
			if err := setAt(res, patchPath{attrPath: attrPath{schema: SchemaEnterprise}, container: true}, op, vm); err != nil {
				return err
			}
			continue
		}
		pp, err := parsePatchPath(k)
		if err != nil {
			return err
		}
		if v == nil {
			err = removeAt(res, pp, nil)
		} else {
			err = setAt(res, pp, op, v)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// multiValued lists the (lower-cased) multi-valued attributes of the core
// User and Group schemas, so that a first "add" creates an array.
var multiValued = map[string]bool{
	"emails": true, "phonenumbers": true, "ims": true, "photos": true, "addresses": true,
	"groups": true, "entitlements": true, "roles": true, "x509certificates": true, "members": true,
}

// canonicalNames gives the canonical spelling used when creating a missing
// attribute from a path written in another case.
var canonicalNames = map[string]string{}

func init() {
	for _, n := range []string{"userName", "displayName", "externalId", "active", "name", "formatted",
		"givenName", "familyName", "middleName", "emails", "phoneNumbers", "members", "value", "display",
		"type", "primary", "title", "nickName", "preferredLanguage", "locale", "timezone",
		"department", "employeeNumber", "costCenter", "organization", "division", "manager"} {
		canonicalNames[strings.ToLower(n)] = n
	}
}

func canonical(name string) string {
	if c, ok := canonicalNames[strings.ToLower(name)]; ok {
		return c
	}
	return name
}

// keyFor returns the existing key matching name case-insensitively, or the
// canonical spelling of name.
func keyFor(m map[string]any, name string) (string, bool) {
	if k, ok := lookupKey(m, name); ok {
		return k, true
	}
	return canonical(name), false
}

// normalize turns "true"/"false" strings into booleans for the attributes
// active and primary, recursively.
func normalize(name string, v any) any {
	switch x := v.(type) {
	case string:
		if n := strings.ToLower(name); n == "active" || n == "primary" {
			if b, ok := parseBool(x); ok {
				return b
			}
		}
	case map[string]any:
		for k, e := range x {
			x[k] = normalize(k, e)
		}
	case []any:
		for i, e := range x {
			x[i] = normalize(name, e)
		}
	}
	return v
}

// parentMap walks to the map holding the last attribute of p, creating
// intermediate objects when create is set. It returns nil when a parent is
// missing and create is false.
func parentMap(res map[string]any, p attrPath, create bool) (map[string]any, error) {
	m := res
	walk := func(name string) error {
		k, ok := keyFor(m, name)
		if !ok {
			if !create {
				m = nil
				return nil
			}
			nm := map[string]any{}
			m[k] = nm
			m = nm
			return nil
		}
		next, ok := m[k].(map[string]any)
		if !ok {
			return Errorf(400, "invalidPath", "attribute %q is not an object", name)
		}
		m = next
		return nil
	}
	if p.schema != "" {
		if err := walk(p.schema); err != nil || m == nil {
			return m, err
		}
	}
	for _, n := range p.names[:len(p.names)-1] {
		if err := walk(n); err != nil || m == nil {
			return m, err
		}
	}
	return m, nil
}

func setAt(res map[string]any, pp patchPath, op string, val any) error {
	if pp.container {
		vm, ok := val.(map[string]any)
		if !ok {
			return Errorf(400, "invalidValue", "value for %s must be an object", pp.schema)
		}
		for _, k := range slices.Sorted(maps.Keys(vm)) {
			sub, err := parseAttrPath(k)
			if err != nil || sub.schema != "" {
				return Errorf(400, "invalidPath", "invalid attribute %q in %s", k, pp.schema)
			}
			sub.schema = pp.schema
			if err := setAt(res, patchPath{attrPath: sub}, op, vm[k]); err != nil {
				return err
			}
		}
		return nil
	}
	parent, err := parentMap(res, pp.attrPath, true)
	if err != nil {
		return err
	}
	name := pp.names[len(pp.names)-1]
	if pp.filter != nil {
		return setFiltered(parent, name, pp, op, val)
	}
	return setValue(parent, name, op, val)
}

func setValue(m map[string]any, name, op string, val any) error {
	val = normalize(name, val)
	k, exists := keyFor(m, name)
	switch cur := m[k].(type) {
	case []any:
		if op == "add" {
			m[k] = appendUnique(cur, asList(val))
		} else {
			m[k] = appendUnique(nil, asList(val))
		}
		return nil
	case map[string]any:
		vm, ok := val.(map[string]any)
		if !ok {
			return Errorf(400, "invalidValue", "attribute %q requires an object value", name)
		}
		mergeInto(cur, vm)
		return nil
	}
	if !exists || m[k] == nil {
		if multiValued[strings.ToLower(name)] {
			m[k] = appendUnique(nil, asList(val))
			return nil
		}
	}
	m[k] = val
	return nil
}

func setFiltered(parent map[string]any, name string, pp patchPath, op string, val any) error {
	k, exists := keyFor(parent, name)
	var arr []any
	if exists && parent[k] != nil {
		a, ok := parent[k].([]any)
		if !ok {
			return Errorf(400, "invalidPath", "attribute %q is not multi-valued", name)
		}
		arr = a
	}
	if pp.sub != "" {
		val = normalize(pp.sub, val)
	} else {
		val = normalize(name, val)
	}
	vm, isMap := val.(map[string]any)
	if pp.sub == "" && !isMap {
		return Errorf(400, "invalidValue", "value for %q must be an object", name)
	}
	matched := false
	for _, e := range arr {
		em, ok := e.(map[string]any)
		if !ok || !pp.filter.Match(em) {
			continue
		}
		matched = true
		if pp.sub != "" {
			sk, _ := keyFor(em, pp.sub)
			em[sk] = deepCopy(val)
		} else {
			mergeInto(em, deepCopy(vm).(map[string]any))
		}
	}
	if matched {
		return nil
	}
	terms, ok := eqTerms(pp.filter)
	if !ok {
		if op == "add" && pp.sub == "" {
			parent[k] = appendUnique(arr, []any{vm})
			return nil
		}
		return Errorf(400, "noTarget", "no %q element matches the path filter", name)
	}
	elem := map[string]any{}
	for tk, tv := range terms {
		elem[canonical(tk)] = normalize(tk, tv)
	}
	if pp.sub != "" {
		sk, _ := keyFor(elem, pp.sub)
		elem[sk] = val
	} else {
		mergeInto(elem, vm)
	}
	parent[k] = append(arr, elem)
	return nil
}

func removeAt(res map[string]any, pp patchPath, val any) error {
	if pp.container {
		if k, ok := lookupKey(res, pp.schema); ok {
			delete(res, k)
		}
		return nil
	}
	parent, err := parentMap(res, pp.attrPath, false)
	if err != nil || parent == nil {
		return err
	}
	name := pp.names[len(pp.names)-1]
	k, exists := lookupKey(parent, name)
	if !exists {
		return nil
	}
	arr, isArr := parent[k].([]any)
	if pp.filter != nil {
		if !isArr {
			if parent[k] == nil {
				return nil
			}
			return Errorf(400, "invalidPath", "attribute %q is not multi-valued", name)
		}
		out := make([]any, 0, len(arr))
		for _, e := range arr {
			if em, ok := e.(map[string]any); ok && pp.filter.Match(em) {
				if pp.sub == "" {
					continue
				}
				if sk, ok := lookupKey(em, pp.sub); ok {
					delete(em, sk)
				}
			}
			out = append(out, e)
		}
		parent[k] = out
		return nil
	}
	if val != nil && isArr {
		rm := asList(val)
		out := make([]any, 0, len(arr))
		for _, e := range arr {
			if !slices.ContainsFunc(rm, func(r any) bool { return sameElem(e, r) }) {
				out = append(out, e)
			}
		}
		parent[k] = out
		return nil
	}
	delete(parent, k)
	return nil
}

func asList(v any) []any {
	if l, ok := v.([]any); ok {
		return l
	}
	return []any{v}
}

// sameElem reports whether two multi-valued elements are the same: equal
// "value" sub-attributes when both have one, else deep equality.
func sameElem(a, b any) bool {
	am, aok := a.(map[string]any)
	bm, bok := b.(map[string]any)
	if aok && bok {
		av, aok := lookup(am, "value")
		bv, bok := lookup(bm, "value")
		if aok && bok {
			return reflect.DeepEqual(av, bv)
		}
	}
	return reflect.DeepEqual(a, b)
}

func appendUnique(list, add []any) []any {
	if list == nil {
		list = []any{}
	}
	for _, a := range add {
		if !slices.ContainsFunc(list, func(e any) bool { return sameElem(e, a) }) {
			list = append(list, a)
		}
	}
	return list
}

// mergeInto copies src's keys into dst, matching existing keys
// case-insensitively.
func mergeInto(dst, src map[string]any) {
	for k, v := range src {
		dk, _ := keyFor(dst, k)
		dst[dk] = v
	}
}
