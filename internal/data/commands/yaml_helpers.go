package commands

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
	"github.com/goccy/go-yaml/token"
	"github.com/gofrs/flock"
	"github.com/samestrin/llm-data-axi/v2/pkg/output"
	"github.com/spf13/cobra"
)

// invalidArrayIndex is a sentinel value for parseArrayIndex when input is not a valid integer.
// We use -999 because -1, -2, etc. are valid negative indices for accessing array elements from the end.
const invalidArrayIndex = -999

// yamlWriteLock serialises writers of filePath and returns the function that
// releases the lock. Only writes lock: every write replaces the file by an
// atomic rename, so a reader sees the old file or the new one and never a
// torn one, and get, multiget and --dry-run used to leave a 0-byte
// <file>.lock behind (even "..lock" for `yaml get --file .`) while the README
// said only set and multiset write.
//
// The lock file is removed on release, while it is still held, so a finished
// write leaves nothing behind. A waiter may then hold a lock on a file that is
// no longer at the path, so after locking it checks that the path still names
// the file it locked and starts over when it does not. Windows refuses to
// remove a file another process has open; there the removal is best effort.
func yamlWriteLock(filePath string) (func(), error) {
	lockPath := resolveYAMLTarget(filePath) + ".lock"
	for attempt := 0; attempt < 100; attempt++ {
		fl := flock.New(lockPath)
		if err := fl.Lock(); err != nil {
			return nil, fmt.Errorf("failed to acquire lock: %w", err)
		}
		held, heldErr := fl.Stat()
		onDisk, diskErr := os.Stat(lockPath)
		if heldErr == nil && diskErr == nil && os.SameFile(held, onDisk) {
			return func() {
				_ = os.Remove(lockPath)
				_ = fl.Unlock()
			}, nil
		}
		_ = fl.Unlock()
	}
	return nil, fmt.Errorf("failed to acquire lock: %s kept being replaced", lockPath)
}

// resolveYAMLTarget returns the file a write to filePath must change. A
// symlink is followed to its target: renaming the temp file over the link
// replaced the link with a regular file and left the target unchanged, while
// the run reported "set". A path that does not resolve is returned as is.
func resolveYAMLTarget(filePath string) string {
	if resolved, err := filepath.EvalSymlinks(filePath); err == nil {
		return resolved
	}
	return filePath
}

// validateKeyPath refuses a key that names no value. parseDotPath skips empty
// segments, so "" and "a..b" used to be written as the document root or as
// a.b, and set reported "status: set" with exit 0 having written nothing the
// caller asked for. An escaped dot (\.) is part of a segment, and a segment
// may follow a bracketed index directly ("items[0].name").
func validateKeyPath(key string) error {
	invalid := func(reason string) error {
		return &output.UsageError{Msg: fmt.Sprintf("invalid key %q: %s", key, reason)}
	}
	if strings.TrimSpace(key) == "" {
		return invalid("a key cannot be empty")
	}
	segmentEmpty := true
	for i := 0; i < len(key); i++ {
		switch ch := key[i]; {
		case ch == '\\' && i+1 < len(key) && key[i+1] == '.':
			segmentEmpty = false
			i++
		case ch == '.':
			if segmentEmpty {
				return invalid("empty segment; use one dot between names")
			}
			segmentEmpty = true
		case ch == '[':
			end := strings.IndexByte(key[i:], ']')
			if end < 0 {
				return invalid("unclosed [")
			}
			if strings.TrimSpace(key[i+1:i+end]) == "" {
				return invalid("empty index []")
			}
			i += end
			segmentEmpty = false
		default:
			segmentEmpty = false
		}
	}
	if segmentEmpty {
		return invalid("empty segment; a key cannot end with a dot")
	}
	return nil
}

var yamlBareTagEOFRE = regexp.MustCompile(`!![^\s]+\s*$`)

type yamlLastNodeVisitor struct {
	last ast.Node
}

func (v *yamlLastNodeVisitor) Visit(node ast.Node) ast.Visitor {
	if node != nil {
		v.last = node
	}
	return v
}

func yamlNeedsEOFTerminator(content []byte, node ast.Node) bool {
	if !yamlBareTagEOFRE.Match(content) {
		return false
	}
	visitor := &yamlLastNodeVisitor{}
	ast.Walk(visitor, node)
	_, isNull := visitor.last.(*ast.NullNode)
	return isNull
}

// readYAMLAsMap reads a YAML file and returns it as a nested map. Scalar
// values come from the source token rather than YAML's typed decode so get
// can report the spelling that is actually in the file.
func readYAMLAsMap(filePath string) (map[string]interface{}, error) {
	content, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}

	file, err := parser.ParseBytes(content, 0)
	if err != nil {
		return nil, fmt.Errorf("invalid YAML: %w", err)
	}
	// goccy drops a bare tag at EOF when the file has no line ending. Reparse
	// only that shape with a terminator; adding it to a block scalar would
	// change the scalar's value.
	if len(content) > 0 && !bytes.HasSuffix(content, []byte("\n")) && len(file.Docs) > 0 && file.Docs[0].Body != nil && yamlNeedsEOFTerminator(content, file.Docs[0].Body) {
		file, err = parser.ParseBytes(append(content, '\n'), 0)
		if err != nil {
			return nil, fmt.Errorf("invalid YAML: %w", err)
		}
	}
	if len(file.Docs) == 0 || file.Docs[0].Body == nil {
		return make(map[string]interface{}), nil
	}

	value, err := yamlASTValue(file.Docs[0].Body)
	if err != nil {
		return nil, fmt.Errorf("invalid YAML: %w", err)
	}
	if value == nil {
		return make(map[string]interface{}), nil
	}
	data, ok := value.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("invalid YAML: document root is not a mapping")
	}
	return data, nil
}

const yamlMaxDetachedContainers = 100000

// detachYAMLContainers returns a copy of value in which no map or slice
// is shared between two references.
//
// readYAMLAsMap resolves every alias of an anchor to the one cached
// expansion, which is the right shape for a read but the wrong shape for a
// write: a setValueAtPath through one alias would otherwise mutate the
// anchor and every other alias of it, and the file write below would
// persist that change under keys the caller never named. Copying each
// reference afresh — deliberately without memoisation, so a shared DAG
// becomes independent containers — is what breaks the sharing. The expanded
// form can be exponentially larger than the source, so the copy refuses to
// exceed yamlMaxDetachedContainers instead of exhausting CPU and memory.
func detachYAMLContainers(value interface{}, remaining *int) (interface{}, error) {
	switch v := value.(type) {
	case map[string]interface{}:
		if *remaining == 0 {
			return nil, fmt.Errorf("YAML alias expansion exceeds %d containers", yamlMaxDetachedContainers)
		}
		*remaining--
		copied := make(map[string]interface{}, len(v))
		for key, item := range v {
			detached, err := detachYAMLContainers(item, remaining)
			if err != nil {
				return nil, err
			}
			copied[key] = detached
		}
		return copied, nil
	case []interface{}:
		if *remaining == 0 {
			return nil, fmt.Errorf("YAML alias expansion exceeds %d containers", yamlMaxDetachedContainers)
		}
		*remaining--
		copied := make([]interface{}, len(v))
		for i, item := range v {
			detached, err := detachYAMLContainers(item, remaining)
			if err != nil {
				return nil, err
			}
			copied[i] = detached
		}
		return copied, nil
	default:
		return v, nil
	}
}

// detachYAMLRootMap is detachYAMLContainers for the document root, which
// readYAMLAsMap has already established is a mapping.
func detachYAMLRootMap(data map[string]interface{}) (map[string]interface{}, error) {
	remaining := yamlMaxDetachedContainers
	detached, err := detachYAMLContainers(data, &remaining)
	if err != nil {
		return nil, err
	}
	return detached.(map[string]interface{}), nil
}

// yamlASTValue retains untagged scalar source tokens in maps and sequences.
// JSON numbers become json.Number (whose marshaler keeps their exact spelling),
// YAML-only numeric forms become a marked yamlOnlyNumber, and other plain
// scalars become strings.
//
// yamlAnchorTracker follows the anchors of one read. Aliases are resolved
// by walking the anchored node, so the walk needs two more facts than the
// anchor table itself: which anchors are currently being expanded, so a
// self-recursive alias such as `a: &a {b: *a}` is cut off instead of
// recursing until the stack is exhausted, and which anchors have finished
// expanding, so a chain that aliases an earlier anchor twice at every level
// (`a: &a [_]`, `b: &b [*a,*a]`, `c: &c [*b,*b]`, ...) reuses one expansion
// per anchor instead of exponentially re-walking the whole chain.
type yamlAnchorTracker struct {
	anchors   map[string]ast.Node
	resolved  map[string]interface{}
	resolving map[string]int
}

// expandAnchor walks node as anchor name's definition and records the
// finished expansion for reuse by later aliases. A later definition of the
// same name overwrites the record, so an alias after it resolves to the
// newer expansion; the exception is a redefinition that is itself still
// being expanded, which resolveAlias's in-progress guard cuts off to nil
// rather than letting a `*name` inside it see the stale earlier record.
func (t *yamlAnchorTracker) expandAnchor(name string, node ast.Node) (interface{}, error) {
	t.resolving[name]++
	value, err := yamlASTValueTracked(node, t)
	t.resolving[name]--
	if err != nil {
		return nil, err
	}
	t.resolved[name] = value
	return value, nil
}

// resolveAlias returns the value the alias names. An anchor whose expansion
// is still on the stack resolves to nil, the same cut-off goccy's own typed
// decoder applies to a self-recursive alias, so `a: &a {b: *a}` reads as
// {a: {b: null}} rather than walking `a` inside `a` forever. The
// in-progress guard is checked before the completed cache: a redefinition
// such as `first: &x old` then `second: &x {self: *x}` would otherwise
// resolve the inner `*x` to the stale `old` recorded from `first`, when
// the cut-off requires the same nil a self-recursive alias gets.
func (t *yamlAnchorTracker) resolveAlias(name string) (interface{}, error) {
	if t.resolving[name] > 0 {
		return nil, nil
	}
	if value, done := t.resolved[name]; done {
		return value, nil
	}
	node, defined := t.anchors[name]
	if !defined {
		return nil, fmt.Errorf("cannot find anchor by alias name %s", name)
	}
	return t.expandAnchor(name, node)
}

func yamlASTValue(node ast.Node) (interface{}, error) {
	return yamlASTValueTracked(node, &yamlAnchorTracker{
		anchors:   make(map[string]ast.Node),
		resolved:  make(map[string]interface{}),
		resolving: make(map[string]int),
	})
}

func yamlASTValueTracked(node ast.Node, t *yamlAnchorTracker) (interface{}, error) {
	switch n := node.(type) {
	case *ast.DocumentNode:
		return yamlASTValueTracked(n.Body, t)
	case *ast.MappingNode:
		result := make(map[string]interface{}, len(n.Values))
		var merges []ast.Node
		for _, entry := range n.Values {
			if entry.Key.IsMergeKey() {
				merges = append(merges, entry.Value)
				continue
			}
			key, keyErr := yamlMappingKeyString(entry.Key, t)
			if keyErr != nil {
				return nil, keyErr
			}
			// A repeated explicit key must not overwrite the earlier
			// definition: the typed decode this reader replaced failed the
			// whole read on a duplicate, and last-write-wins hides the first
			// value behind a successful result. The keys are compared after
			// decoding, so a tagged key such as `!!str a` counts as the same
			// key as the plain `a` beside it, the way the typed decoder's
			// duplicate check did. Merge keys are collected separately below,
			// so an explicit key and a merge of the same name are still the
			// override YAML defines, not a duplicate.
			if _, exists := result[key]; exists {
				return nil, fmt.Errorf("mapping key %q already defined", key)
			}
			value, err := yamlASTValueTracked(entry.Value, t)
			if err != nil {
				return nil, err
			}
			result[key] = value
		}
		for _, merge := range merges {
			value, err := yamlASTValueTracked(merge, t)
			if err != nil {
				return nil, err
			}
			if err := yamlMergeMapping(result, value); err != nil {
				return nil, err
			}
		}
		return result, nil
	case *ast.SequenceNode:
		result := make([]interface{}, len(n.Values))
		for i, item := range n.Values {
			value, err := yamlASTValueTracked(item, t)
			if err != nil {
				return nil, err
			}
			result[i] = value
		}
		return result, nil
	case *ast.AnchorNode:
		name := n.Name.GetToken().Value
		t.anchors[name] = n.Value
		return t.expandAnchor(name, n.Value)
	case *ast.AliasNode:
		return t.resolveAlias(n.Value.GetToken().Value)
	case *ast.TagNode:
		value, err := yamlASTValueTracked(n.Value, t)
		if err != nil {
			return nil, err
		}
		return yamlApplyTag(n.Start.Value, n, value)
	case *ast.LiteralNode:
		return n.Value.GetValue(), nil
	case ast.ScalarNode:
		return yamlScalarValue(n), nil
	default:
		return nil, fmt.Errorf("unsupported YAML node %T", node)
	}
}

// yamlMappingKeyString decodes a mapping key to the string the mapping is
// keyed by. A plain string key keeps its source spelling, but every other
// scalar key must be decoded to its YAML value the way the typed decoder this
// reader replaced keyed its maps. Otherwise a plain `0x10` is stored under
// that source text instead of `16`, while a key written in syntax the plain
// string branch cannot see — an explicit `?` key, a tagged key such as
// `!!str "explicit"`, an anchored key, or an alias key such as `? *a` — is
// stored under its source text (`!!str "explicit"`, `? *a`) and `yaml get`
// reports key-not-found for a document that defines the key.
func yamlMappingKeyString(node ast.Node, t *yamlAnchorTracker) (string, error) {
	switch n := node.(type) {
	case *ast.MappingKeyNode:
		return yamlMappingKeyString(n.Value, t)
	case *ast.StringNode:
		return fmt.Sprint(n.GetValue()), nil
	case *ast.LiteralNode:
		return yamlMappingKeyText(n.Value.GetValue(), node)
	case *ast.TagNode:
		value, err := yamlASTValueTracked(node, t)
		if err != nil {
			return "", err
		}
		return yamlMappingKeyText(value, node)
	case *ast.AnchorNode:
		name := n.Name.GetToken().Value
		t.anchors[name] = n.Value
		if _, scalar := n.Value.(ast.ScalarNode); scalar {
			return yamlMappingKeyString(n.Value, t)
		}
		value, err := yamlASTValueTracked(node, t)
		if err != nil {
			return "", err
		}
		return yamlMappingKeyText(value, node)
	case *ast.AliasNode:
		name := n.Value.GetToken().Value
		if anchored, defined := t.anchors[name]; defined {
			if _, scalar := anchored.(ast.ScalarNode); scalar {
				return yamlMappingKeyString(anchored, t)
			}
		}
		value, err := yamlASTValueTracked(node, t)
		if err != nil {
			return "", err
		}
		return yamlMappingKeyText(value, node)
	case ast.ScalarNode:
		return yamlMappingKeyText(n.GetValue(), node)
	default:
		return node.String(), nil
	}
}

// yamlMappingKeyText converts a decoded key value to the string a
// map[string]interface{} is keyed by. Null, numbers and bools are valid
// mapping keys, so they are stringified the way the typed decoder this
// reader replaced keyed them: nil reads as `null`, the spelling a plain
// `? ~` key already reads as, and numbers and bools keep their value. A
// mapping or a sequence is refused — the typed decoder refused those too
// ("found an invalid key for this map") — rather than stringified into a
// key no YAML caller would type.
func yamlMappingKeyText(value interface{}, node ast.Node) (string, error) {
	invalid := func() (string, error) {
		return "", fmt.Errorf("mapping key %s is not a string", node.String())
	}
	switch v := value.(type) {
	case nil:
		return "null", nil
	case string:
		return v, nil
	case json.Number:
		return v.String(), nil
	case yamlOnlyNumber:
		return string(v), nil
	case bool, int64, uint64, float64, time.Time:
		return fmt.Sprint(v), nil
	default:
		return invalid()
	}
}

func yamlMergeMapping(result map[string]interface{}, value interface{}) error {
	switch v := value.(type) {
	case map[string]interface{}:
		for key, merged := range v {
			if _, exists := result[key]; !exists {
				result[key] = merged
			}
		}
		return nil
	case []interface{}:
		for _, item := range v {
			if err := yamlMergeMapping(result, item); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("YAML merge value must be a mapping or sequence of mappings, got %T", value)
	}
}

// yamlIntTagValue reads a !!int scalar exactly. goccy's decode into an int64
// accepted an out-of-range or fractional value through a float conversion,
// so !!int 18446744073709551616 read as -9223372036854775808 and !!int 3.7
// as 3. The spellings it read correctly still read: _ separators, a sign,
// 0x 0o 0b, a leading 0 before octal digits as octal (017 is 15, 08 is 8),
// and a decimal or exponent form whose value is an integer (1e3 is 1000).
func yamlIntTagValue(text string) (*big.Int, bool) {
	digits := strings.ReplaceAll(text, "_", "")
	sign := ""
	if digits != "" && (digits[0] == '+' || digits[0] == '-') {
		sign, digits = digits[:1], digits[1:]
	}
	lower := strings.ToLower(digits)
	base := 0
	switch {
	case strings.HasPrefix(lower, "0x"), strings.HasPrefix(lower, "0o"), strings.HasPrefix(lower, "0b"):
		base = 0
	case len(digits) > 1 && digits[0] == '0' && strings.Trim(digits, "01234567") == "":
		digits, base = "0o"+digits[1:], 0
	default:
		// big.Rat also reads a second sign and a/b, which no integer spells.
		if digits == "" || !strings.ContainsRune("0123456789.", rune(digits[0])) || strings.Contains(digits, "/") {
			return nil, false
		}
		value, ok := new(big.Rat).SetString(digits)
		if !ok || !value.IsInt() {
			return nil, false
		}
		integer := new(big.Int).Set(value.Num())
		if sign == "-" {
			integer.Neg(integer)
		}
		return integer, true
	}
	integer, ok := new(big.Int).SetString(digits, base)
	if !ok {
		return nil, false
	}
	if sign == "-" {
		integer.Neg(integer)
	}
	return integer, true
}

func yamlApplyTag(tag string, node *ast.TagNode, value interface{}) (interface{}, error) {
	switch tag {
	case "!!map":
		if _, ok := value.(map[string]interface{}); !ok {
			return nil, fmt.Errorf("YAML !!map value is not a mapping")
		}
		return value, nil
	case "!!seq":
		if _, ok := value.([]interface{}); !ok {
			return nil, fmt.Errorf("YAML !!seq value is not a sequence")
		}
		return value, nil
	case "!!str":
		if literal, ok := node.Value.(*ast.LiteralNode); ok {
			return literal.Value.GetValue(), nil
		}
		text, ok := yamlTagScalarText(node.Value)
		if !ok {
			return nil, fmt.Errorf("YAML !!str value is not a scalar")
		}
		return text, nil
	case "!!int":
		text, ok := yamlTagScalarText(node.Value)
		if !ok {
			return nil, fmt.Errorf("YAML !!int value is not a scalar")
		}
		integer, ok := yamlIntTagValue(strings.TrimSpace(text))
		if !ok {
			return nil, fmt.Errorf("invalid !!int value %s", node.Value.String())
		}
		switch {
		case integer.IsInt64():
			return integer.Int64(), nil
		case integer.IsUint64():
			return integer.Uint64(), nil
		}
		// Beyond both machine ranges, as an untagged integer is read.
		return json.Number(integer.String()), nil
	case "!!bool":
		text, ok := yamlTagScalarText(node.Value)
		if !ok {
			return nil, fmt.Errorf("YAML !!bool value is not a scalar")
		}
		text = strings.TrimSpace(text)
		if text == "" || text == "~" || strings.EqualFold(text, "null") {
			return nil, fmt.Errorf("invalid !!bool value %s: null or empty content", node.Value.String())
		}
		var boolean bool
		if err := yaml.Unmarshal([]byte(text), &boolean); err != nil {
			return nil, fmt.Errorf("invalid !!bool value %s: %w", node.Value.String(), err)
		}
		return boolean, nil
	case "!!null":
		text, ok := yamlTagScalarText(node.Value)
		if !ok {
			return nil, fmt.Errorf("YAML !!null value is not a scalar")
		}
		var null interface{}
		if err := yaml.Unmarshal([]byte(text), &null); err != nil || null != nil {
			return nil, fmt.Errorf("invalid !!null value %s", node.Value.String())
		}
		return nil, nil
	case "!!float":
		text, ok := yamlTagScalarText(node.Value)
		if !ok {
			return nil, fmt.Errorf("YAML !!float value is not a scalar")
		}
		text = strings.TrimSpace(text)
		if text == "" || text == "~" || strings.EqualFold(text, "null") {
			return nil, fmt.Errorf("invalid !!float value %s: null or empty content", node.Value.String())
		}
		var f float64
		if err := yaml.Unmarshal([]byte(text), &f); err != nil {
			return nil, fmt.Errorf("invalid !!float value %s: %w", node.Value.String(), err)
		}
		return f, nil
	case "!!binary":
		text, ok := yamlTagScalarText(node.Value)
		if !ok {
			return nil, fmt.Errorf("YAML !!binary value is not a scalar")
		}
		text = strings.TrimSpace(text)
		decoded, err := yamlDecodeBinary(text)
		if err != nil {
			return nil, fmt.Errorf("invalid !!binary value %s: %w", node.Value.String(), err)
		}
		return decoded, nil
	case "!!timestamp":
		text, ok := yamlTagScalarText(node.Value)
		if !ok {
			return nil, fmt.Errorf("YAML !!timestamp value is not a scalar")
		}
		text = strings.TrimSpace(text)
		ts, err := yamlDecodeTimestamp(text)
		if err != nil {
			return nil, fmt.Errorf("invalid !!timestamp value %s: %w", node.Value.String(), err)
		}
		return ts, nil
	default:
		// A custom tag, or a standard tag the typed decode accepted without
		// special handling: the value is returned as the traversal decoded
		// it, the way the previous reader unwrapped it. Refusing it here
		// rejected valid YAML on every reader.
		return value, nil
	}
}

// yamlDecodeBinary decodes a !!binary scalar's base64 text. Padded and
// unpadded spellings both decode; anything else is an error, rather than the
// partial bytes goccy's own decoder returns while reporting success.
func yamlDecodeBinary(text string) ([]byte, error) {
	if decoded, err := base64.StdEncoding.DecodeString(text); err == nil {
		return decoded, nil
	}
	return base64.RawStdEncoding.DecodeString(text)
}

// yamlDecodeTimestamp decodes a !!timestamp scalar with the same layouts
// goccy's typed decoder accepts. A parse failure must be told apart from a
// successfully parsed zero timestamp: 0001-01-01 is a valid timestamp that
// parses to Go's zero time, and goccy's own decode of unparseable text also
// returns the zero time with no error, so IsZero() cannot be the sentinel —
// the zero timestamp was refused as invalid.
var yamlTimestampFormats = []string{
	"2006-1-2T15:4:5.999999999Z07:00", // RFC3339Nano with short date fields.
	"2006-1-2t15:4:5.999999999Z07:00", // RFC3339Nano with short date fields and lower-case "t".
	"2006-1-2 15:4:5.999999999",       // space separated with no time zone.
	"2006-1-2",                        // date only.
}

func yamlDecodeTimestamp(text string) (time.Time, error) {
	for _, format := range yamlTimestampFormats {
		if ts, err := time.Parse(format, text); err == nil {
			return ts, nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not a timestamp", text)
}

func yamlTagScalarText(node ast.Node) (string, bool) {
	switch n := node.(type) {
	case *ast.LiteralNode:
		// A tagged block scalar's text is the literal's content. LiteralNode
		// also satisfies ScalarNode, so without this case the generic branch
		// below matched it and returned the block indicator token ("|"),
		// which made `!!binary |` fail with a base64 error on YAML the typed
		// decoder accepts. The content keeps its newlines: only the tag
		// branches that parse it trim what their parser needs.
		if n.Value == nil {
			return "", false
		}
		if text, ok := n.Value.GetValue().(string); ok {
			return text, true
		}
		return "", false
	case *ast.StringNode:
		if n.GetToken().Type == token.SingleQuoteType || n.GetToken().Type == token.DoubleQuoteType {
			return fmt.Sprint(n.GetValue()), true
		}
		return n.GetToken().Value, true
	case *ast.NullNode:
		if n.GetToken().Type == token.ImplicitNullType {
			return "", true
		}
		return n.GetToken().Value, true
	case ast.ScalarNode:
		return n.GetToken().Value, true
	default:
		return "", false
	}
}

// yamlTOONQuotePlaceholder builds the text a placeholder is expected to appear
// as in encoded TOON. It is a variable so a test can change the needle and
// prove an unrestored placeholder is caught.
var yamlTOONQuotePlaceholder = strconv.Quote

type yamlTOONNumberReplacement struct {
	quoted string
	raw    string
}

// encodeYAMLTOON uses the TOON encoder for all structure and quoting. Its JSON
// projection normalizes json.Number through float64, so numbers whose source
// spelling must survive are carried through as unique quoted placeholders and
// restored after encoding. Placeholders are checked against keys and strings.
func encodeYAMLTOON(w io.Writer, key string, value interface{}) error {
	return encodeYAMLTOONValue(w, map[string]interface{}{"key": key, "value": value})
}

// encodeYAMLTOONValue is encodeYAMLTOON for any value read by readYAMLAsMap,
// such as multiget's map of keys to values.
func encodeYAMLTOONValue(w io.Writer, input interface{}) error {
	prefix := "llm-data-yaml-number"
	for yamlTOONHasStringPrefix(input, prefix) {
		prefix = "_" + prefix
	}
	var replacements []yamlTOONNumberReplacement
	projected := yamlTOONProjectNumbers(input, prefix, &replacements)
	var encoded bytes.Buffer
	if err := output.EncodeAXI(&encoded, projected); err != nil {
		return err
	}
	result := encoded.Bytes()
	// Each placeholder is unique, so it must be found exactly once. If the
	// encoder quoted it some other way, the number would print as the
	// placeholder text; refuse instead, before anything is written.
	for _, replacement := range replacements {
		if n := bytes.Count(result, []byte(replacement.quoted)); n != 1 {
			return fmt.Errorf("TOON number restore: placeholder %s found %d times in encoded output, want 1", replacement.quoted, n)
		}
		result = bytes.Replace(result, []byte(replacement.quoted), []byte(replacement.raw), 1)
	}
	_, err := w.Write(result)
	return err
}

func yamlTOONHasStringPrefix(value interface{}, prefix string) bool {
	switch v := value.(type) {
	case string:
		return strings.Contains(v, prefix)
	case map[string]interface{}:
		for key, item := range v {
			if strings.Contains(key, prefix) || yamlTOONHasStringPrefix(item, prefix) {
				return true
			}
		}
	case []interface{}:
		for _, item := range v {
			if yamlTOONHasStringPrefix(item, prefix) {
				return true
			}
		}
	}
	return false
}

func yamlTOONProjectNumbers(value interface{}, prefix string, replacements *[]yamlTOONNumberReplacement) interface{} {
	switch v := value.(type) {
	case json.Number:
		raw := v.String()
		if yamlTOONNumberCanStayBare(raw) {
			placeholder := fmt.Sprintf("%s:%d", prefix, len(*replacements))
			*replacements = append(*replacements, yamlTOONNumberReplacement{quoted: yamlTOONQuotePlaceholder(placeholder), raw: raw})
			return placeholder
		}
		if yamlTOONNumberFitsAMachineInteger(raw) {
			// Above 2^53 but inside int64 or uint64: go-axi's own exactify
			// step turns the number into its digits, so it crosses as a
			// json.Number and comes out quoted.
			return v
		}
		// Beyond both machine ranges: as a json.Number the encoder's
		// float64 fallback would round the digits away, so they cross as
		// text, which it quotes.
		return raw
	case map[string]interface{}:
		result := make(map[string]interface{}, len(v))
		for key, item := range v {
			result[key] = yamlTOONProjectNumbers(item, prefix, replacements)
		}
		return result
	case []interface{}:
		result := make([]interface{}, len(v))
		for i, item := range v {
			result[i] = yamlTOONProjectNumbers(item, prefix, replacements)
		}
		return result
	default:
		return value
	}
}

// yamlTOONNumberCanStayBare reports whether go-axi would preserve all the
// digits of an integer. Its documented TOON representation beyond 2^53 is a
// quoted string, which yaml get must keep. That includes integers beyond
// int64 and uint64: both machine parses fail there, which used to be taken
// as "safe" and restored the digits bare, so uint64 max + 1 was bare while
// uint64 max was quoted — an inconsistent boundary that was only correct
// by luck. A spelling no integer parser accepts, such as 1e3, is a float,
// which TOON emits bare.
func yamlTOONNumberCanStayBare(raw string) bool {
	if i, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return i <= 1<<53 && i >= -(1<<53)
	}
	if u, err := strconv.ParseUint(raw, 10, 64); err == nil {
		return u <= 1<<53
	}
	if _, ok := new(big.Int).SetString(raw, 10); ok {
		return false // an integer beyond both machine ranges is still above 2^53
	}
	return true
}

// yamlTOONNumberFitsAMachineInteger reports whether raw parses as an int64
// or a uint64. Above 2^53 such an integer still crosses to the encoder as a
// json.Number, whose exactify step turns it into its digits; one beyond both
// ranges cannot, because the encoder's float64 fallback would round it.
func yamlTOONNumberFitsAMachineInteger(raw string) bool {
	if _, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return true
	}
	_, err := strconv.ParseUint(raw, 10, 64)
	return err == nil
}

func yamlScalarValue(node ast.ScalarNode) interface{} {
	switch node.(type) {
	case *ast.NullNode:
		return nil
	case *ast.BoolNode, *ast.InfinityNode, *ast.NanNode:
		// Booleans and non-finite floats retain their types. In particular,
		// Inf and NaN must still make --json fail rather than silently turn
		// into strings that a caller would read as successful data.
		return node.GetValue()
	case *ast.StringNode:
		// Quoted strings stay strings even when their contents are numeric.
		if node.GetToken().Type == token.SingleQuoteType || node.GetToken().Type == token.DoubleQuoteType {
			return node.GetValue()
		}
	}

	raw := node.GetToken().Value
	var number json.Number
	if err := json.Unmarshal([]byte(raw), &number); err == nil {
		return number
	}
	// A number YAML can spell and JSON cannot (0x1F, 0777, 0b1010, 1_000,
	// .5): goccy's parser typed the token as a number, so it is marked. Reads
	// print the bare spelling exactly as the string it replaced printed, while
	// the write path marshals the raw token so the file keeps the number it
	// held instead of a quoted string. A plain scalar the parser did not type
	// as a number (0180, which is not valid octal) stays a string.
	switch node.(type) {
	case *ast.IntegerNode, *ast.FloatNode:
		return yamlOnlyNumber(raw)
	}
	return raw
}

// yamlRawNumber is a json.Number crossing into YAML output as a number.
// goccy marshals a json.Number as a quoted string, so the map-based write
// fallbacks re-typed every untouched number — `b: 2.0` came back as
// `b: "2.0"` — while the command reported success. Only a valid JSON number
// is emitted raw: the value came from the reader's own json.Number, but
// anything else that ever lands here is refused rather than written as
// whatever its bytes happen to spell.
type yamlRawNumber json.Number

func (n yamlRawNumber) MarshalYAML() ([]byte, error) {
	raw := string(n)
	var check json.Number
	if err := json.Unmarshal([]byte(raw), &check); err != nil {
		return nil, fmt.Errorf("YAML value %q is not a number", raw)
	}
	return []byte(raw), nil
}

// yamlOnlyNumber is a scalar the reader knows is a YAML number whose
// spelling JSON cannot represent: 0x1F, 0777, 0b1010, 1_000, .5. Reads print
// the bare spelling — a JSON document has no number form for these bytes, so
// they cross to --json and TOON exactly as the string they replaced did —
// while the write path marshals the raw token so the file keeps the number it
// held: writing it as a quoted string re-typed a number the file already had
// while the command reported success. Only a spelling YAML itself reads as a
// number is emitted raw: the value came from the reader's own marked token,
// but anything else that ever lands here is refused rather than written as
// whatever its bytes happen to spell.
type yamlOnlyNumber string

func (n yamlOnlyNumber) MarshalYAML() ([]byte, error) {
	raw := string(n)
	if !yamlIsNumberScalar(raw) {
		return nil, fmt.Errorf("YAML value %q is not a number", raw)
	}
	return []byte(raw), nil
}

// yamlIsNumberScalar reports whether raw is, in its entirety, a scalar
// goccy's parser types as a number — the same classification the reader
// uses to mark a yamlOnlyNumber, so a hex, octal, binary, underscored or
// leading-dot spelling is a number here and "0180", "true", a comment or
// any other trailing text are not.
func yamlIsNumberScalar(raw string) bool {
	file, err := parser.ParseBytes([]byte(raw), 0)
	if err != nil || len(file.Docs) == 0 || file.Docs[0].Body == nil {
		return false
	}
	body := file.Docs[0].Body
	switch body.(type) {
	case *ast.IntegerNode, *ast.FloatNode:
	default:
		return false
	}
	// The number the parser read must be the whole of raw: a comment or any
	// other trailing text parses fine above, but only raw's own bytes are
	// written out, so they must be exactly what YAML read as the number.
	return body.GetToken().Value == raw
}

// yamlWriteNumbers converts every json.Number in a value read by
// readYAMLAsMap into a yamlRawNumber, recursively, so writeYAMLFile rewrites
// untouched numbers as numbers with the spelling the file gave them. A
// yamlOnlyNumber already marshals its own raw token, so it crosses as is.
func yamlWriteNumbers(value interface{}) interface{} {
	switch v := value.(type) {
	case json.Number:
		return yamlRawNumber(v)
	case map[string]interface{}:
		result := make(map[string]interface{}, len(v))
		for key, item := range v {
			result[key] = yamlWriteNumbers(item)
		}
		return result
	case []interface{}:
		result := make([]interface{}, len(v))
		for i, item := range v {
			result[i] = yamlWriteNumbers(item)
		}
		return result
	default:
		return value
	}
}

func yamlHasNewlineMappingKey(value interface{}) bool {
	switch v := value.(type) {
	case map[string]interface{}:
		for key, item := range v {
			if strings.Contains(key, "\n") || yamlHasNewlineMappingKey(item) {
				return true
			}
		}
	case []interface{}:
		for _, item := range v {
			if yamlHasNewlineMappingKey(item) {
				return true
			}
		}
	}
	return false
}

// writeYAMLFile writes data to a YAML file atomically (temp file + rename)
func writeYAMLFile(filePath string, data interface{}) error {
	options := []yaml.EncodeOption{yaml.IndentSequence(true)}
	if yamlHasNewlineMappingKey(data) {
		// goccy emits a newline-containing map key as an invalid bare block
		// scalar. JSON is valid YAML and quotes that key unambiguously.
		options = append(options, yaml.JSON())
	}
	content, err := yaml.MarshalWithOptions(yamlWriteNumbers(data), options...)
	if err != nil {
		return fmt.Errorf("failed to marshal YAML: %w", err)
	}

	return writeYAMLFileRaw(filePath, content)
}

// writeYAMLFileRaw writes raw bytes to a YAML file atomically. A symlink is
// followed, so the link stays a link and its target gets the content, and an
// existing file keeps its mode: os.CreateTemp makes the temp file 0600, and
// renaming it over a 0644 config used to leave the config 0600.
func writeYAMLFileRaw(filePath string, content []byte) error {
	filePath = resolveYAMLTarget(filePath)
	// Write to temp file first
	dir := filepath.Dir(filePath)
	tmpFile, err := os.CreateTemp(dir, ".yaml-*.tmp")
	if err != nil {
		return fmt.Errorf("failed to create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()

	if _, err := tmpFile.Write(content); err != nil {
		tmpFile.Close()
		os.Remove(tmpPath)
		return fmt.Errorf("failed to write temp file: %w", err)
	}

	if err := tmpFile.Close(); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("failed to close temp file: %w", err)
	}

	if info, err := os.Stat(filePath); err == nil {
		if err := os.Chmod(tmpPath, info.Mode().Perm()); err != nil {
			os.Remove(tmpPath)
			return fmt.Errorf("failed to keep the file mode: %w", err)
		}
	}

	// Atomic rename
	if err := os.Rename(tmpPath, filePath); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("failed to rename temp file: %w", err)
	}

	return nil
}

// convertDotPathToYAMLPath converts dot notation (helper.llm) to YAML path syntax ($.helper.llm)
func convertDotPathToYAMLPath(dotPath string) string {
	// Handle empty path
	if dotPath == "" {
		return "$"
	}

	// Handle array indices - convert items[0] to items.0
	// The goccy/go-yaml path syntax uses $.key[0] for arrays
	return "$." + dotPath
}

// getValueAtPath retrieves a value from YAML data using dot notation
// Supports negative array indices: -1 = last, -2 = second to last, etc.
func getValueAtPath(data map[string]interface{}, dotPath string) (interface{}, bool) {
	parts := parseDotPath(dotPath)
	if len(parts) == 0 {
		return data, true
	}

	current := interface{}(data)
	for _, part := range parts {
		switch v := current.(type) {
		case map[string]interface{}:
			val, ok := v[part]
			if !ok {
				return nil, false
			}
			current = val
		case map[interface{}]interface{}:
			val, ok := v[part]
			if !ok {
				return nil, false
			}
			current = val
		case []interface{}:
			// Handle array index (including negative indices)
			idx := parseArrayIndex(part)
			if idx == invalidArrayIndex {
				// Not a valid index
				return nil, false
			}
			// Handle negative indices: -1 = last, -2 = second to last, etc.
			if idx < 0 {
				idx = len(v) + idx
			}
			if idx < 0 || idx >= len(v) {
				return nil, false
			}
			current = v[idx]
		default:
			return nil, false
		}
	}

	return current, true
}

func yamlDecodedMapFromAST(file *ast.File) (map[string]interface{}, bool) {
	parsed, err := parser.ParseBytes([]byte(file.String()), 0)
	if err != nil || len(parsed.Docs) == 0 || parsed.Docs[0].Body == nil {
		return nil, false
	}
	value, err := yamlASTValue(parsed.Docs[0].Body)
	if err != nil {
		return nil, false
	}
	data, ok := value.(map[string]interface{})
	return data, ok
}

// yamlRawWritePreservesMapping compares the complete decoded document around
// the edited paths. A raw render is safe only when every edited path survives
// and every other key and value is identical to the original mapping.
func yamlRawWritePreservesMapping(before map[string]interface{}, file *ast.File, editedPaths []string) bool {
	after, ok := yamlDecodedMapFromAST(file)
	if !ok {
		return false
	}
	for _, path := range editedPaths {
		if _, exists := getValueAtPath(after, path); !exists {
			return false
		}
	}
	beforeCopy, err := detachYAMLRootMap(before)
	if err != nil {
		return false
	}
	afterCopy, err := detachYAMLRootMap(after)
	if err != nil {
		return false
	}
	for _, path := range editedPaths {
		yamlDeleteDecodedPath(beforeCopy, path)
		yamlDeleteDecodedPath(afterCopy, path)
	}
	return reflect.DeepEqual(beforeCopy, afterCopy)
}

func yamlDeleteDecodedPath(data map[string]interface{}, dotPath string) {
	yamlDeleteDecodedParts(data, parseDotPath(dotPath))
}

func yamlDeleteDecodedParts(current interface{}, parts []string) bool {
	if len(parts) == 0 {
		return false
	}
	switch node := current.(type) {
	case map[string]interface{}:
		last := parts[len(parts)-1]
		if len(parts) == 1 {
			delete(node, last)
		} else if child, exists := node[parts[0]]; exists && yamlDeleteDecodedParts(child, parts[1:]) {
			delete(node, parts[0])
		}
		return len(node) == 0
	case []interface{}:
		index := parseArrayIndex(parts[0])
		if index < 0 {
			index = len(node) + index
		}
		if index < 0 || index >= len(node) {
			return false
		}
		if len(parts) == 1 {
			node[index] = nil
			return false
		}
		yamlDeleteDecodedParts(node[index], parts[1:])
	}
	return false
}

// yamlDecodedPathDiverges reports whether any prefix exists in the decoded
// mapping but not at the same path in the source tree. Inserting below that
// prefix would create a second source key for the same decoded key.
func yamlDecodedPathDiverges(file *ast.File, data map[string]interface{}, dotPath string) bool {
	segments, ok := splitKeySegments(dotPath)
	if !ok {
		return false
	}
	for length := 1; length <= len(segments); length++ {
		prefix := segments[:length]
		path := keySegmentPath(prefix)
		if path == nil {
			continue
		}
		if _, err := path.FilterFile(file); err == nil {
			continue
		}
		if yamlDecodedSegmentsExist(data, prefix) {
			return true
		}
	}
	return false
}

func yamlDecodedSegmentsExist(data map[string]interface{}, segments []keySegment) bool {
	var current interface{} = data
	for _, segment := range segments {
		if segment.isIndex {
			items, ok := current.([]interface{})
			if !ok {
				return false
			}
			index := segment.index
			if index < 0 || index >= len(items) {
				return false
			}
			current = items[index]
			continue
		}
		mapping, ok := current.(map[string]interface{})
		if !ok {
			return false
		}
		value, exists := mapping[segment.name]
		if !exists {
			return false
		}
		current = value
	}
	return true
}

// setValueAtPath sets a value in YAML data using dot notation, creating intermediate keys
// Supports array index traversal and setting values at array indices (including negative indices)
func setValueAtPath(data map[string]interface{}, dotPath string, value interface{}) error {
	parts := parseDotPath(dotPath)
	if len(parts) == 0 {
		return fmt.Errorf("empty path")
	}

	// Use interface{} to track current position (can be map or array)
	var currentVal interface{} = data
	var parentVal interface{}
	var parentKey string
	var parentIdx int = -1

	for i := 0; i < len(parts)-1; i++ {
		part := parts[i]

		switch curr := currentVal.(type) {
		case map[string]interface{}:
			if existing, ok := curr[part]; ok {
				if m, ok := existing.(map[string]interface{}); ok {
					parentVal = currentVal
					parentKey = part
					parentIdx = -1
					currentVal = m
				} else if m, ok := existing.(map[interface{}]interface{}); ok {
					// Convert to map[string]interface{}
					converted := make(map[string]interface{})
					for k, v := range m {
						if ks, ok := k.(string); ok {
							converted[ks] = v
						}
					}
					curr[part] = converted
					parentVal = currentVal
					parentKey = part
					parentIdx = -1
					currentVal = converted
				} else if arr, ok := existing.([]interface{}); ok {
					// Next part should be an array index
					parentVal = currentVal
					parentKey = part
					parentIdx = -1
					currentVal = arr
				} else {
					// Replace non-map value with a new map
					newMap := make(map[string]interface{})
					curr[part] = newMap
					parentVal = currentVal
					parentKey = part
					parentIdx = -1
					currentVal = newMap
				}
			} else {
				// Create intermediate map
				newMap := make(map[string]interface{})
				curr[part] = newMap
				parentVal = currentVal
				parentKey = part
				parentIdx = -1
				currentVal = newMap
			}

		case []interface{}:
			// Handle array index traversal
			idx := parseArrayIndex(part)
			if idx == invalidArrayIndex {
				return fmt.Errorf("invalid array index: %s", part)
			}
			// Handle negative indices
			if idx < 0 {
				idx = len(curr) + idx
			}
			if idx < 0 || idx >= len(curr) {
				return fmt.Errorf("array index out of bounds: %d (length: %d)", idx, len(curr))
			}

			elem := curr[idx]
			if m, ok := elem.(map[string]interface{}); ok {
				parentVal = currentVal
				parentIdx = idx
				parentKey = ""
				currentVal = m
			} else if m, ok := elem.(map[interface{}]interface{}); ok {
				// Convert to map[string]interface{}
				converted := make(map[string]interface{})
				for k, v := range m {
					if ks, ok := k.(string); ok {
						converted[ks] = v
					}
				}
				curr[idx] = converted
				parentVal = currentVal
				parentIdx = idx
				parentKey = ""
				currentVal = converted
			} else if arr, ok := elem.([]interface{}); ok {
				parentVal = currentVal
				parentIdx = idx
				parentKey = ""
				currentVal = arr
			} else {
				// Need to traverse further but hit a scalar - replace with map
				newMap := make(map[string]interface{})
				curr[idx] = newMap
				parentVal = currentVal
				parentIdx = idx
				parentKey = ""
				currentVal = newMap
			}

		default:
			return fmt.Errorf("cannot traverse path at %s", part)
		}
	}

	// Set the final value
	finalPart := parts[len(parts)-1]

	switch curr := currentVal.(type) {
	case map[string]interface{}:
		curr[finalPart] = value
	case []interface{}:
		idx := parseArrayIndex(finalPart)
		if idx == invalidArrayIndex {
			return fmt.Errorf("invalid array index: %s", finalPart)
		}
		// Handle negative indices
		if idx < 0 {
			idx = len(curr) + idx
		}
		if idx < 0 || idx >= len(curr) {
			return fmt.Errorf("array index out of bounds: %d (length: %d)", idx, len(curr))
		}
		curr[idx] = value
		// Update parent reference since slice assignment doesn't modify the original
		if parentVal != nil {
			if parentIdx >= 0 {
				parentVal.([]interface{})[parentIdx] = curr
			} else if parentKey != "" {
				parentVal.(map[string]interface{})[parentKey] = curr
			}
		}
	default:
		return fmt.Errorf("cannot set value at path")
	}

	return nil
}

// parseDotPath splits a dot-notation path into parts, handling escaped dots and bracket notation
// Supports: "a.b.c", "items[0].name", "items[-1]", "a\.b.c" (escaped dot), "a[0][1]" (nested arrays)
func parseDotPath(path string) []string {
	if path == "" {
		return nil
	}

	var parts []string
	current := strings.Builder{}

	for i := 0; i < len(path); i++ {
		ch := path[i]

		switch {
		case ch == '\\' && i+1 < len(path) && path[i+1] == '.':
			// Escaped dot - include literal dot
			current.WriteByte('.')
			i++

		case ch == '.':
			// Dot separator - flush current segment
			if current.Len() > 0 {
				parts = append(parts, current.String())
				current.Reset()
			}

		case ch == '[':
			// Array bracket - flush current segment if any, then parse index
			if current.Len() > 0 {
				parts = append(parts, current.String())
				current.Reset()
			}
			// Find closing bracket
			end := strings.Index(path[i:], "]")
			if end == -1 {
				// Malformed - treat as literal
				current.WriteByte(ch)
				continue
			}
			// Extract index (handles negative indices like -1)
			indexStr := path[i+1 : i+end]
			parts = append(parts, indexStr)
			i += end // Skip past closing bracket

		default:
			current.WriteByte(ch)
		}
	}

	// Flush final segment
	if current.Len() > 0 {
		parts = append(parts, current.String())
	}

	return parts
}

// parseArrayIndex parses an array index from a path part like "0", "[0]", "-1", or "[-1]"
// Returns invalidArrayIndex as a sentinel value for invalid input (since -1, -2, etc. are valid negative indices)
func parseArrayIndex(part string) int {
	// Remove brackets if present
	part = strings.TrimPrefix(part, "[")
	part = strings.TrimSuffix(part, "]")

	var idx int
	_, err := fmt.Sscanf(part, "%d", &idx)
	if err != nil {
		return invalidArrayIndex
	}
	return idx
}

// setValuePreservingComments modifies a YAML file while preserving comments
// Uses AST manipulation instead of map conversion
func setValuePreservingComments(filePath string, dotPath string, value interface{}) error {
	// Read the original file content
	content, err := os.ReadFile(filePath)
	if err != nil {
		return err
	}

	// Parse with comments
	file, err := parser.ParseBytes(content, parser.ParseComments)
	if err != nil {
		return fmt.Errorf("invalid YAML: %w", err)
	}
	// Replacement and tree insertion do not otherwise decode the mapping, so
	// validate it through the shared conversion before either path can write.
	var decoded map[string]interface{}
	if len(file.Docs) > 0 {
		body := file.Docs[0].Body
		if _, commentOnly := body.(*ast.CommentGroupNode); body != nil && !commentOnly {
			value, err := yamlASTValue(body)
			if err != nil {
				return fmt.Errorf("invalid YAML: %w", err)
			}
			decoded, _ = value.(map[string]interface{})
		}
	}

	// Check if path contains negative indices - if so, we need to resolve them first
	// since the yaml library doesn't support negative indices
	if hasNegativeIndex(dotPath) {
		// Read current data to resolve negative indices
		data, mapErr := readYAMLAsMap(filePath)
		if mapErr != nil {
			return mapErr
		}

		// Resolve negative indices in the path
		resolvedPath, resolveErr := resolveNegativeIndices(data, dotPath)
		if resolveErr != nil {
			return resolveErr
		}
		dotPath = resolvedPath
	}

	// Convert dot path to YAML path syntax
	yamlPath := convertDotPathToYAMLPath(dotPath)

	// Create path object
	path, err := yaml.PathString(yamlPath)
	if err != nil {
		return fmt.Errorf("invalid path %s: %w", dotPath, err)
	}

	// Check if the path exists in the AST
	var existingValue interface{}
	pathExistsErr := path.Read(file, &existingValue)

	// Create the replacement node
	valueBytes, err := yaml.Marshal(value)
	if err != nil {
		return fmt.Errorf("failed to marshal value: %w", err)
	}

	// If path exists, use AST replacement to preserve comments when the edited
	// tree still contains the decoded path. Otherwise fall through to the map
	// writer, which starts from the unchanged file on disk.
	if pathExistsErr == nil {
		err = replaceKeepingLineComment(file, path, strings.TrimSpace(string(valueBytes)))
		if err != nil {
			return fmt.Errorf("failed to replace value: %w", err)
		}
		if yamlRawWritePreservesMapping(decoded, file, []string{dotPath}) {
			return writeYAMLFileRaw(filePath, []byte(file.String()))
		}
	} else {
		// Path doesn't exist in the source tree. Insert it there only when every
		// decoded ancestor has the same source path; otherwise insertion would
		// create a duplicate at that ancestor or at the leaf itself.
		if !yamlDecodedPathDiverges(file, decoded, dotPath) {
			if handled, insertErr := insertKeyPreservingComments(filePath, file, dotPath, value, decoded); handled {
				return insertErr
			}
		}
	}

	// Fall back to the map-based approach for shapes the tree insert cannot
	// express, such as creating an element inside an array. This rewrites the
	// whole file, so comments and key order are lost.
	data, mapErr := readYAMLAsMap(filePath)
	if mapErr != nil {
		return mapErr
	}
	// Aliases in the decoded document share their anchor's expansion; detach
	// them so setting through one key cannot write through another.
	data, mapErr = detachYAMLRootMap(data)
	if mapErr != nil {
		return mapErr
	}
	if setErr := setValueAtPath(data, dotPath, value); setErr != nil {
		return setErr
	}
	return writeYAMLFile(filePath, data)
}

// replaceKeepingLineComment replaces the value at path and puts back the
// comment that was on the old value's line. ReplaceWithReader swaps the node,
// and the comment belongs to the node, so `port: 1 # keep` came back as
// `port: 2`. The comment is only put back on a scalar: on a block mapping or
// sequence it would no longer sit on the edited line.
func replaceKeepingLineComment(file *ast.File, path *yaml.Path, value string) error {
	var comment *ast.CommentGroupNode
	if old, err := path.FilterFile(file); err == nil && old != nil {
		comment = old.GetComment()
	}
	if err := path.ReplaceWithReader(file, strings.NewReader(value)); err != nil {
		return err
	}
	if comment == nil {
		return nil
	}
	replaced, err := path.FilterFile(file)
	if err != nil || replaced == nil {
		return nil
	}
	if _, scalar := replaced.(ast.ScalarNode); !scalar {
		return nil
	}
	return replaced.SetComment(comment)
}

// insertKeyPreservingComments adds a key that does not yet exist by merging it
// into its parent node, which leaves the rest of the document untouched.
//
// The caller's alternative is to decode the file into a map and re-encode it,
// which drops every comment and reorders the keys that were already there. That
// is why creating a key used to damage hand-maintained configuration files
// while replacing one did not.
//
// Returns handled=false when the path is not a plain map key or the raw render
// would change anything outside that path, so the caller can fall back.
func insertKeyPreservingComments(filePath string, file *ast.File, dotPath string, value interface{}, before map[string]interface{}) (bool, error) {
	if handled := mergeKeyIntoAST(file, dotPath, value); !handled {
		return false, nil
	}
	if !yamlRawWritePreservesMapping(before, file, []string{dotPath}) {
		return false, nil
	}
	return true, writeYAMLFileRaw(filePath, []byte(file.String()))
}

// mergeKeyIntoAST adds a key that does not yet exist to an already-parsed
// document, without writing anything. The deepest part of the path that
// exists must be a mapping (or an empty document); the levels below it are
// created as nested maps, appended after the keys already there. Returns false
// when the path cannot be built that way, such as an element inside an array
// or a key below a scalar, leaving those to the caller's map fallback.
//
// Only a key whose parent existed used to be merged; a missing parent, an
// escaped dot or a file holding only a comment went to the fallback, which
// re-encoded the whole file, dropping every comment and sorting the keys.
func mergeKeyIntoAST(file *ast.File, dotPath string, value interface{}) bool {
	segs, ok := splitKeySegments(dotPath)
	if !ok || len(segs) == 0 {
		return false
	}
	full := keySegmentPath(segs)
	if full == nil {
		return false
	}
	if _, err := full.FilterFile(file); err == nil {
		return false // not a new key
	}

	// The deepest existing level; 0 is the document root.
	depth := len(segs) - 1
	for ; depth > 0; depth-- {
		prefix := keySegmentPath(segs[:depth])
		if prefix == nil {
			return false
		}
		if _, err := prefix.FilterFile(file); err == nil {
			break
		}
	}
	rest := segs[depth:]
	for _, seg := range rest {
		if seg.isIndex {
			return false
		}
	}
	nested := value
	for i := len(rest) - 1; i >= 1; i-- {
		nested = map[string]interface{}{rest[i].name: nested}
	}

	// Marshalling a single-entry map quotes the key and the value correctly.
	fragment, err := yaml.Marshal(map[string]interface{}{rest[0].name: nested})
	if err != nil {
		return false
	}

	// An empty document, or one holding only comments, has no mapping to
	// merge into: append the fragment to its text, after the comments.
	if depth == 0 && len(file.Docs) == 1 {
		if _, isComment := file.Docs[0].Body.(*ast.CommentGroupNode); isComment || file.Docs[0].Body == nil {
			text := file.String()
			if text != "" && !strings.HasSuffix(text, "\n") {
				text += "\n"
			}
			parsed, parseErr := parser.ParseBytes([]byte(text+string(fragment)), parser.ParseComments)
			if parseErr != nil {
				return false
			}
			*file = *parsed
			return true
		}
	}

	return keySegmentPath(segs[:depth]).MergeFromReader(file, strings.NewReader(string(fragment))) == nil
}

// keySegment is one level of a key path: a map key, or an index from [n].
type keySegment struct {
	name    string
	index   int
	isIndex bool
}

// splitKeySegments splits a key path the way set reads it: dots separate map
// keys, "\." is a literal dot, and [n] is an array index. Unlike parseDotPath
// it keeps "items[0]" and "items.0" apart. Returns false for an index that is
// not a whole number.
func splitKeySegments(dotPath string) ([]keySegment, bool) {
	var segs []keySegment
	var current strings.Builder
	flush := func() {
		if current.Len() > 0 {
			segs = append(segs, keySegment{name: current.String()})
			current.Reset()
		}
	}
	for i := 0; i < len(dotPath); i++ {
		switch ch := dotPath[i]; {
		case ch == '\\' && i+1 < len(dotPath) && dotPath[i+1] == '.':
			current.WriteByte('.')
			i++
		case ch == '.':
			flush()
		case ch == '[':
			flush()
			end := strings.IndexByte(dotPath[i:], ']')
			if end < 0 {
				return nil, false
			}
			idx, err := strconv.Atoi(strings.TrimSpace(dotPath[i+1 : i+end]))
			if err != nil {
				return nil, false
			}
			segs = append(segs, keySegment{index: idx, isIndex: true})
			i += end
		default:
			current.WriteByte(ch)
		}
	}
	flush()
	return segs, true
}

// keySegmentPath builds the YAML path for segs; nil for a negative index,
// which has to be resolved against the data first. The builder quotes a key
// holding a dot, which a path string would read as two levels.
func keySegmentPath(segs []keySegment) *yaml.Path {
	b := (&yaml.PathBuilder{}).Root()
	for _, seg := range segs {
		if !seg.isIndex {
			b = b.Child(seg.name)
			continue
		}
		if seg.index < 0 {
			return nil
		}
		b = b.Index(uint(seg.index))
	}
	return b.Build()
}

// negativeIndex matches a negative array index, [-1] or .-1, in a key path.
var negativeIndex = regexp.MustCompile(`(^|[.\[])-\d+($|[.\]\[])`)

// hasNegativeIndex reports whether key needs resolving against the data. Any
// "-" used to count, so a hyphenated key such as my-key skipped the syntax
// tree in multiset and the whole file was re-encoded without its comments.
func hasNegativeIndex(key string) bool {
	return negativeIndex.MatchString(key)
}

// setValuesPreservingComments applies several keys to a file in one pass,
// editing the syntax tree so comments and key order survive, and writing once.
//
// It reports handled=false, having changed nothing, when any key cannot be
// expressed on the tree. The caller then takes its map-based path for the whole
// batch, which keeps the operation all-or-nothing.
func setValuesPreservingComments(filePath string, keys []string, values []interface{}) (bool, error) {
	if len(keys) == 0 || len(keys) != len(values) {
		return false, nil
	}
	if _, statErr := os.Stat(filePath); statErr != nil {
		return false, nil
	}

	content, err := os.ReadFile(filePath)
	if err != nil {
		return false, nil
	}
	file, err := parser.ParseBytes(content, parser.ParseComments)
	if err != nil {
		return false, nil
	}

	var data map[string]interface{}
	for i, key := range keys {
		// A negative index is resolved against the data first; the syntax
		// tree only takes positive ones.
		if hasNegativeIndex(key) {
			if data == nil {
				if data, err = readYAMLAsMap(filePath); err != nil {
					return false, nil
				}
			}
			if key, err = resolveNegativeIndices(data, key); err != nil {
				return false, nil
			}
		}

		yamlPath, pathErr := yaml.PathString(convertDotPathToYAMLPath(key))
		if pathErr != nil {
			return false, nil
		}

		var existing interface{}
		if yamlPath.Read(file, &existing) == nil {
			valueBytes, marshalErr := yaml.Marshal(values[i])
			if marshalErr != nil {
				return false, nil
			}
			if replaceKeepingLineComment(file, yamlPath, strings.TrimSpace(string(valueBytes))) != nil {
				return false, nil
			}
			continue
		}

		if data == nil {
			if data, err = readYAMLAsMap(filePath); err != nil {
				return false, nil
			}
		}
		if yamlDecodedPathDiverges(file, data, key) {
			return false, nil
		}
		if !mergeKeyIntoAST(file, key, values[i]) {
			return false, nil
		}
	}

	if data == nil {
		if data, err = readYAMLAsMap(filePath); err != nil {
			return false, nil
		}
	}
	if !yamlRawWritePreservesMapping(data, file, keys) {
		return false, nil
	}
	return true, writeYAMLFileRaw(filePath, []byte(file.String()))
}

// resolveNegativeIndices converts negative array indices to positive ones by examining the data
// For example: items[-1].name with a 3-element array becomes items[2].name
func resolveNegativeIndices(data map[string]interface{}, dotPath string) (string, error) {
	parts := parseDotPath(dotPath)
	if len(parts) == 0 {
		return dotPath, nil
	}

	current := interface{}(data)
	var resolvedParts []string

	for i, part := range parts {
		idx := parseArrayIndex(part)
		if idx != invalidArrayIndex && idx < 0 {
			// Negative index - need to resolve it
			arr, ok := current.([]interface{})
			if !ok {
				return "", fmt.Errorf("negative index %d used on non-array at %s", idx, strings.Join(parts[:i], "."))
			}
			resolvedIdx := len(arr) + idx
			if resolvedIdx < 0 || resolvedIdx >= len(arr) {
				return "", fmt.Errorf("array index out of bounds: %d (length: %d)", idx, len(arr))
			}
			resolvedParts = append(resolvedParts, fmt.Sprintf("[%d]", resolvedIdx))
			current = arr[resolvedIdx]
		} else {
			resolvedParts = append(resolvedParts, part)
			// Navigate to next level
			switch v := current.(type) {
			case map[string]interface{}:
				current = v[part]
			case map[interface{}]interface{}:
				current = v[part]
			case []interface{}:
				if idx != invalidArrayIndex && idx >= 0 && idx < len(v) {
					current = v[idx]
				}
			}
		}
	}

	// Reconstruct path - parts that are numeric should use bracket notation
	var result strings.Builder
	for i, part := range resolvedParts {
		if strings.HasPrefix(part, "[") {
			result.WriteString(part)
		} else {
			if i > 0 {
				result.WriteString(".")
			}
			result.WriteString(part)
		}
	}
	return result.String(), nil
}

// maxStdinSize is the maximum allowed size for stdin input (10MB)
// This prevents memory exhaustion from malicious or accidental large inputs
const maxStdinSize = 10 * 1024 * 1024

// refuseTerminalStdin fails when stdin is a terminal rather than a pipe or a
// file. Reading a terminal waits for the user to type, and a command that
// does that is a prompt in all but name. A reader that is not an *os.File (a
// test buffer) is never a terminal.
func refuseTerminalStdin(reader io.Reader) error {
	f, ok := reader.(*os.File)
	if !ok {
		return nil
	}
	stat, err := f.Stat()
	if err != nil {
		return fmt.Errorf("failed to stat stdin: %w", err)
	}
	if (stat.Mode() & os.ModeCharDevice) != 0 {
		return fmt.Errorf("no data piped to stdin (use 'echo value | command' or 'command < file')")
	}
	return nil
}

// readFromStdin reads all content from stdin, trimming trailing newline
// Uses cmd.InOrStdin() for testability - tests can use cmd.SetIn()
// Enforces a maximum size limit to prevent memory exhaustion
func readFromStdin(cmd *cobra.Command) (string, error) {
	reader := cmd.InOrStdin()
	if err := refuseTerminalStdin(reader); err != nil {
		return "", err
	}

	// Read with size limit to prevent memory exhaustion
	limitedReader := io.LimitReader(reader, maxStdinSize+1)
	content, err := io.ReadAll(limitedReader)
	if err != nil {
		return "", fmt.Errorf("error reading stdin: %w", err)
	}

	// Check if we hit the limit
	if len(content) > maxStdinSize {
		return "", fmt.Errorf("stdin input exceeds maximum size of %d bytes", maxStdinSize)
	}

	// Validate UTF-8 encoding to prevent YAML corruption from binary data
	if !utf8.Valid(content) {
		return "", fmt.Errorf("stdin input is not valid UTF-8 (binary data not supported for YAML values)")
	}

	// Trim trailing newline (common from echo)
	// Handle both Unix (\n) and Windows (\r\n) line endings
	result := strings.TrimSuffix(string(content), "\n")
	result = strings.TrimSuffix(result, "\r")
	return result, nil
}

// parseRequiredKeysFile reads keys from a file, one per line
// Supports # comments and skips empty lines
// Validates the file path to prevent path traversal attacks
func parseRequiredKeysFile(filePath string) ([]string, error) {
	// Clean the path to resolve any . or .. components
	cleanPath := filepath.Clean(filePath)

	// Resolve to absolute path
	absPath, err := filepath.Abs(cleanPath)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve file path: %w", err)
	}

	// Verify the file exists and is a regular file (not a symlink to something else)
	info, err := os.Lstat(absPath)
	if err != nil {
		return nil, fmt.Errorf("failed to stat required keys file: %w", err)
	}

	// Don't follow symlinks to prevent traversal via symlink
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("required keys file cannot be a symlink for security reasons")
	}

	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("required keys file must be a regular file")
	}

	file, err := os.Open(absPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open required keys file: %w", err)
	}
	defer file.Close()

	var keys []string
	scanner := bufio.NewScanner(file)
	// Increase buffer size to handle keys longer than default 64KB limit
	// YAML keys with long paths (e.g., deeply.nested.keys.with.many.segments)
	// may exceed the default scanner buffer
	const maxKeyLength = 256 * 1024 // 256KB should be more than enough for any key
	buf := make([]byte, maxKeyLength)
	scanner.Buffer(buf, maxKeyLength)
	for scanner.Scan() {
		line := scanner.Text()

		// Strip inline comments
		if idx := strings.Index(line, "#"); idx != -1 {
			line = line[:idx]
		}

		// Trim whitespace
		line = strings.TrimSpace(line)

		// Skip empty lines
		if line == "" {
			continue
		}

		keys = append(keys, line)
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("error reading required keys file: %w", err)
	}

	return keys, nil
}

// yamlUniqueStrings removes duplicates from a string slice while preserving order
// Used for deduplicating keys from multiple sources in yaml-multiget
func yamlUniqueStrings(input []string) []string {
	seen := make(map[string]bool)
	result := make([]string, 0, len(input))

	for _, s := range input {
		if !seen[s] {
			seen[s] = true
			result = append(result, s)
		}
	}

	return result
}

// dryRunChange represents a single key change for dry-run preview
type dryRunChange struct {
	Key      string      `json:"key"`
	OldValue interface{} `json:"old_value"`
	NewValue interface{} `json:"new_value"`
}

// yamlTOONDryRunChanges exposes the change fields to the recursive raw-number
// projection; the struct slice itself would otherwise pass through untouched.
func yamlTOONDryRunChanges(changes []dryRunChange) []interface{} {
	result := make([]interface{}, len(changes))
	for i, change := range changes {
		result[i] = map[string]interface{}{
			"key":       change.Key,
			"old_value": change.OldValue,
			"new_value": change.NewValue,
		}
	}
	return result
}

// outputDryRunPreview outputs a single change preview
func outputDryRunPreview(cmd *cobra.Command, filePath, key string, oldValue, newValue interface{}, jsonOutput, minOutput bool) error {
	if GlobalAXIOutput {
		return encodeYAMLTOONValue(cmd.OutOrStdout(), map[string]interface{}{
			"dry_run": true,
			"file":    filePath,
			"changes": yamlTOONDryRunChanges([]dryRunChange{{Key: key, OldValue: oldValue, NewValue: newValue}}),
		})
	}
	if jsonOutput {
		return outputDryRunJSON(cmd, filePath, []dryRunChange{{
			Key:      key,
			OldValue: oldValue,
			NewValue: newValue,
		}}, minOutput)
	}

	if minOutput {
		// Minimal: just key: old → new
		fmt.Fprintf(cmd.OutOrStdout(), "%s: %v → %v\n", key, formatDryRunValue(oldValue), formatDryRunValue(newValue))
		return nil
	}

	// Default text output
	fmt.Fprintln(cmd.OutOrStdout(), "DRY RUN - No changes written")
	fmt.Fprintf(cmd.OutOrStdout(), "File: %s\n", filePath)
	fmt.Fprintf(cmd.OutOrStdout(), "Key: %s\n", key)
	fmt.Fprintf(cmd.OutOrStdout(), "Old: %s\n", formatDryRunValue(oldValue))
	fmt.Fprintf(cmd.OutOrStdout(), "New: %s\n", formatDryRunValue(newValue))

	return nil
}

// outputMultiDryRunPreview outputs multiple change previews
func outputMultiDryRunPreview(cmd *cobra.Command, filePath string, changes []dryRunChange, jsonOutput, minOutput bool) error {
	if GlobalAXIOutput {
		return encodeYAMLTOONValue(cmd.OutOrStdout(), map[string]interface{}{
			"dry_run": true,
			"file":    filePath,
			"changes": yamlTOONDryRunChanges(changes),
		})
	}
	if jsonOutput {
		return outputDryRunJSON(cmd, filePath, changes, minOutput)
	}

	if minOutput {
		for _, c := range changes {
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %v → %v\n", c.Key, formatDryRunValue(c.OldValue), formatDryRunValue(c.NewValue))
		}
		return nil
	}

	// Default text output
	fmt.Fprintln(cmd.OutOrStdout(), "DRY RUN - No changes written")
	fmt.Fprintf(cmd.OutOrStdout(), "File: %s\n", filePath)
	fmt.Fprintf(cmd.OutOrStdout(), "Changes (%d):\n", len(changes))
	for _, c := range changes {
		fmt.Fprintf(cmd.OutOrStdout(), "  %s:\n", c.Key)
		fmt.Fprintf(cmd.OutOrStdout(), "    Old: %v\n", formatDryRunValue(c.OldValue))
		fmt.Fprintf(cmd.OutOrStdout(), "    New: %v\n", formatDryRunValue(c.NewValue))
	}

	return nil
}

// outputDryRunJSON outputs dry-run preview as JSON
func outputDryRunJSON(cmd *cobra.Command, filePath string, changes []dryRunChange, minOutput bool) error {
	if minOutput {
		// Minimal JSON: just array of changes
		output := map[string]interface{}{
			"dry_run": true,
			"changes": changes,
		}
		return printJSONLine(cmd.OutOrStdout(), "dry run "+filePath, output)
	}

	// Full JSON with formatting
	output := map[string]interface{}{
		"dry_run": true,
		"file":    filePath,
		"changes": changes,
	}
	encoder := json.NewEncoder(cmd.OutOrStdout())
	encoder.SetIndent("", "  ")
	return encoder.Encode(output)
}

// formatDryRunValue formats a value for display (handles nil, etc.)
func formatDryRunValue(v interface{}) string {
	if v == nil {
		return "<not set>"
	}
	return fmt.Sprintf("%v", v)
}
