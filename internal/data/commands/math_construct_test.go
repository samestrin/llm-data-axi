package commands

import (
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/parser"
)

// mathErrorMessage checks stdout is an error payload in the given mode and
// returns its message, so a test can assert what the error names.
func mathErrorMessage(t *testing.T, mode, stdout string) string {
	t.Helper()
	switch mode {
	case "TOON":
		if !strings.HasPrefix(stdout, "error: true\n") {
			t.Errorf("not a TOON error: %q", stdout)
		}
	case "JSON":
		var payload struct {
			Error   bool   `json:"error"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
			t.Fatalf("stdout is not a JSON error payload: %v; stdout=%q", err, stdout)
		}
		if !payload.Error {
			t.Errorf("JSON error marker missing from %q", stdout)
		}
		return payload.Message
	case "plain":
		if !strings.HasPrefix(stdout, "Error: ") {
			t.Errorf("plain error prefix missing from %q", stdout)
		}
	}
	return stdout
}

// TestMathConstructsOutsideArithmeticAreRefused defends finding F1 of epic 36:
// a ternary, a comparison or int() fell to plain expr.Run, where an integer
// operand is an int64 that wraps, and printed a wrong number with exit 0. Each
// probe from the finding must exit 1 in every format, name the construct, and
// never print the wrong number.
func TestMathConstructsOutsideArithmeticAreRefused(t *testing.T) {
	for _, tc := range []struct {
		expression string
		construct  string
		wrong      string
	}{
		{expression: "true ? 9223372036854775807+1 : 0", construct: "?:", wrong: "-9223372036854775808"},
		{expression: "1<2 ? 9007199254740993*9007199254740993 : 0", construct: "?:", wrong: "18014398509481985"},
		{expression: "9223372036854775807+1 > 0 ? 1 : 0", construct: "?:", wrong: "result"},
		{expression: "9223372036854775807+1 > 0", construct: ">", wrong: "result"},
		{expression: "int(9007199254740993.0)", construct: "int()", wrong: "9007199254740992"},
	} {
		t.Run(tc.expression, func(t *testing.T) {
			for _, mode := range mathOutputModes {
				t.Run(mode.name, func(t *testing.T) {
					code, stdout, stderr := runCLI(t, mathModeArgs(tc.expression, mode.flag)...)
					if code != 1 {
						t.Errorf("exit %d, want 1; stdout=%q stderr=%q", code, stdout, stderr)
					}
					if stderr != "" {
						t.Errorf("stderr=%q, want empty", stderr)
					}
					message := mathErrorMessage(t, mode.name, stdout)
					for _, want := range []string{tc.expression, tc.construct, "not supported"} {
						if !strings.Contains(message, want) {
							t.Errorf("error does not name %q: %q", want, message)
						}
					}
					if strings.Contains(stdout, tc.wrong) || strings.Contains(stdout, "RESULT") {
						t.Errorf("a result was printed for a refused expression: %q", stdout)
					}
				})
			}
		})
	}
}

// mathNodeKinds lists every node kind in expr v1.15.7's ast package (ast/node.go)
// with a verdict. TestMathEveryExprNodeKindHasAVerdict pins the version, so an
// expr upgrade that adds a kind fails until someone decides what math does
// with it. An expression, where set, must parse to that kind at the root, and
// is run end to end.
var mathNodeKinds = []struct {
	node       ast.Node
	expression string
	allowed    bool
	construct  string
}{
	{node: &ast.NilNode{}, expression: "nil", construct: "nil"},
	{node: &ast.IdentifierNode{Value: "abs"}, expression: "abs", construct: "the name abs"},
	{node: &ast.IntegerNode{Value: 7}, expression: "7", allowed: true},
	{node: &ast.FloatNode{Value: 1.5}, expression: "1.5", allowed: true},
	{node: &ast.BoolNode{Value: true}, expression: "true", construct: "the boolean true"},
	{node: &ast.StringNode{Value: "a"}, expression: `"a"`, construct: "a string"},
	{node: &ast.ConstantNode{Value: 1}, construct: "a constant"},
	{node: &ast.UnaryNode{Operator: "-"}, expression: "-7", allowed: true},
	{node: &ast.UnaryNode{Operator: "+"}, expression: "+7", allowed: true},
	{node: &ast.UnaryNode{Operator: "!"}, expression: "!true", construct: "the ! operator"},
	{node: &ast.UnaryNode{Operator: "not"}, expression: "not true", construct: "the not operator"},
	{node: &ast.BinaryNode{Operator: "+"}, expression: "1 + 2", allowed: true},
	{node: &ast.BinaryNode{Operator: "-"}, expression: "1 - 2", allowed: true},
	{node: &ast.BinaryNode{Operator: "*"}, expression: "2 * 3", allowed: true},
	{node: &ast.BinaryNode{Operator: "/"}, expression: "6 / 3", allowed: true},
	{node: &ast.BinaryNode{Operator: "%"}, expression: "7 % 3", allowed: true},
	{node: &ast.BinaryNode{Operator: "^"}, expression: "2 ** 3", allowed: true},
	{node: &ast.BinaryNode{Operator: "<"}, expression: "1 < 2", construct: "the < operator"},
	{node: &ast.BinaryNode{Operator: "=="}, expression: "1 == 2", construct: "the == operator"},
	{node: &ast.BinaryNode{Operator: "and"}, expression: "true and false", construct: "the and operator"},
	{node: &ast.BinaryNode{Operator: "??"}, expression: "nil ?? 1", construct: "the ?? operator"},
	{node: &ast.BinaryNode{Operator: ".."}, expression: "1..3", construct: "the .. operator"},
	{node: &ast.ChainNode{}, expression: "abs?.x", construct: "?."},
	{node: &ast.MemberNode{}, expression: "[1][0]", construct: "member access"},
	{node: &ast.SliceNode{}, expression: "[1, 2][0:1]", construct: "a slice"},
	{node: &ast.CallNode{Callee: &ast.IdentifierNode{Value: "sqrt"}}, expression: "sqrt(4)", allowed: true},
	{node: &ast.CallNode{Callee: &ast.IdentifierNode{Value: "pow"}}, expression: "pow(2, 3)", allowed: true},
	{node: &ast.CallNode{Callee: &ast.IdentifierNode{Value: "foo"}}, expression: "foo(1)", construct: "the function foo()"},
	{node: &ast.CallNode{Callee: &ast.MemberNode{}}, expression: "[1].x(1)", construct: "a method call"},
	{node: &ast.BuiltinNode{Name: "abs"}, expression: "abs(-1)", allowed: true},
	{node: &ast.BuiltinNode{Name: "round"}, expression: "round(1.5)", allowed: true},
	{node: &ast.BuiltinNode{Name: "floor"}, expression: "floor(1.5)", allowed: true},
	{node: &ast.BuiltinNode{Name: "ceil"}, expression: "ceil(1.5)", allowed: true},
	{node: &ast.BuiltinNode{Name: "min"}, expression: "min(1, 2)", allowed: true},
	{node: &ast.BuiltinNode{Name: "max"}, expression: "max(1, 2)", allowed: true},
	{node: &ast.BuiltinNode{Name: "int"}, expression: "int(1.5)", construct: "the function int()"},
	{node: &ast.BuiltinNode{Name: "len"}, expression: "len([1])", construct: "the function len()"},
	{node: &ast.ClosureNode{}, construct: "a closure"},
	{node: &ast.PointerNode{}, construct: "the # pointer"},
	{node: &ast.VariableDeclaratorNode{}, expression: "let x = 1; x", construct: "let"},
	{node: &ast.ConditionalNode{}, expression: "true ? 1 : 2", construct: "the ?: conditional"},
	{node: &ast.ArrayNode{}, expression: "[1]", construct: "an array"},
	{node: &ast.MapNode{}, expression: "{a: 1}", construct: "a map"},
	{node: &ast.PairNode{}, construct: "a map"},
}

// TestMathEveryExprNodeKindHasAVerdict defends the F1 fix staying total: the
// walk must decide every node kind expr can produce, so no kind reaches
// expr.Run unchecked. It fails if the table misses a kind declared in expr
// v1.15.7 or if go.mod moves off v1.15.7 without this table being re-audited.
func TestMathEveryExprNodeKindHasAVerdict(t *testing.T) {
	goMod, err := os.ReadFile("../../../go.mod")
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	if !regexp.MustCompile(`(?m)^\s*github\.com/expr-lang/expr v1\.15\.7\s*$`).Match(goMod) {
		t.Fatalf("go.mod no longer pins github.com/expr-lang/expr v1.15.7: re-audit mathNodeKinds against the new ast/node.go, then update this check")
	}

	// The 21 node structs declared in expr v1.15.7 ast/node.go.
	want := []string{
		"NilNode", "IdentifierNode", "IntegerNode", "FloatNode", "BoolNode",
		"StringNode", "ConstantNode", "UnaryNode", "BinaryNode", "ChainNode",
		"MemberNode", "SliceNode", "CallNode", "BuiltinNode", "ClosureNode",
		"PointerNode", "ConditionalNode", "VariableDeclaratorNode", "ArrayNode",
		"MapNode", "PairNode",
	}
	covered := map[string]bool{}
	for _, row := range mathNodeKinds {
		covered[reflect.TypeOf(row.node).Elem().Name()] = true
	}
	for _, kind := range want {
		if !covered[kind] {
			t.Errorf("mathNodeKinds has no row for ast.%s", kind)
		}
	}
	if len(covered) != len(want) {
		t.Errorf("mathNodeKinds covers %d kinds, expr v1.15.7 declares %d", len(covered), len(want))
	}

	for _, row := range mathNodeKinds {
		name := reflect.TypeOf(row.node).Elem().Name()
		construct, allowed := mathConstruct(row.node, nil)
		if allowed != row.allowed {
			t.Errorf("%s %+v: allowed=%v, want %v", name, row.node, allowed, row.allowed)
		}
		if !row.allowed && !strings.Contains(construct, row.construct) {
			t.Errorf("%s: construct %q does not name %q", name, construct, row.construct)
		}

		if row.expression == "" {
			continue
		}
		expression := strings.ReplaceAll(row.expression, "**", "^")
		tree, err := parser.Parse(expression)
		if err != nil {
			t.Errorf("%q: parse: %v", row.expression, err)
			continue
		}
		if got := reflect.TypeOf(tree.Node); got != reflect.TypeOf(row.node) {
			t.Errorf("%q parses to %v at the root, want %v", row.expression, got, reflect.TypeOf(row.node))
		}

		code, stdout, stderr := runCLI(t, "math", "--plain", "--", row.expression)
		if row.allowed {
			if code != 0 || !strings.HasPrefix(stdout, "RESULT: ") {
				t.Errorf("%q: exit %d stdout=%q stderr=%q, want a result", row.expression, code, stdout, stderr)
			}
			continue
		}
		if code != 1 {
			t.Errorf("%q: exit %d, want 1; stdout=%q", row.expression, code, stdout)
		}
		for _, want := range []string{row.construct, "not supported"} {
			if !strings.Contains(stdout, want) {
				t.Errorf("%q: error does not name %q: %q", row.expression, want, stdout)
			}
		}
	}
}

// TestMathRefusesAConstructNestedInsideArithmetic defends the walk reaching
// every operand: a refused construct inside a helper argument or one side of
// an operator must be refused, not just one at the root.
func TestMathRefusesAConstructNestedInsideArithmetic(t *testing.T) {
	for _, tc := range []struct{ expression, construct string }{
		{"1 + (true ? 2 : 3)", "?:"},
		{"-(1 < 2 ? 1 : 0)", "?:"},
		{"abs(int(2.5))", "int()"},
		{"sqrt(len([1]))", "len()"},
		{"max(1, 2 == 2 ? 3 : 4)", "?:"},
	} {
		code, stdout, _ := runCLI(t, "math", "--plain", "--", tc.expression)
		if code != 1 || !strings.Contains(stdout, tc.construct) || !strings.Contains(stdout, "not supported") {
			t.Errorf("%q: exit %d stdout=%q, want a refusal naming %q", tc.expression, code, stdout, tc.construct)
		}
	}
}

// mathUnknownNode stands in for a node kind expr might add in a later
// version: embedding ast.Node satisfies the interface without being any kind
// mathConstruct knows.
type mathUnknownNode struct{ ast.Node }

// TestMathRefusesAnUnknownNodeKind defends the walk being total: a node kind
// mathConstruct does not recognise must be refused and named, never allowed
// through to expr.Run, whether it is the root or nested inside arithmetic.
func TestMathRefusesAnUnknownNodeKind(t *testing.T) {
	unknown := &mathUnknownNode{}
	construct, allowed := mathConstruct(unknown, nil)
	if allowed {
		t.Fatalf("mathConstruct allowed an unknown node kind")
	}
	if !strings.Contains(construct, "mathUnknownNode") {
		t.Errorf("construct %q does not name the unknown kind", construct)
	}
	for _, node := range []ast.Node{
		unknown,
		&ast.BinaryNode{Operator: "+", Left: &ast.IntegerNode{Value: 1}, Right: unknown},
		&ast.CallNode{Callee: &ast.IdentifierNode{Value: "abs"}, Arguments: []ast.Node{unknown}},
	} {
		if got := unsupportedMathConstruct(node, nil); !strings.Contains(got, "mathUnknownNode") {
			t.Errorf("unsupportedMathConstruct(%T) = %q, want the unknown kind refused", node, got)
		}
	}
}

// Defends exactMathCall's representability check. math.Pow(3,-1) rounds 1/3
// correctly, so comparing it with the nearest float64 would agree and mark the
// exact rational known; the large-sum guard would then reason about a value
// expr never computes. A representable result such as 2^-1 stays known.
func TestMathPowKnownOnlyWhenFloat64HoldsTheExactValue(t *testing.T) {
	for _, tc := range []struct {
		expression string
		known      bool
	}{
		{"pow(3,-1)", false},
		{"pow(1.1,2)", false},
		{"pow(2,-1)", true},
		{"pow(3,33)", true},
	} {
		tree, err := parser.Parse(tc.expression)
		if err != nil {
			t.Fatalf("%q: parse: %v", tc.expression, err)
		}
		value, known, err := exactMathOperand(tree.Node, tc.expression, nil)
		if err != nil || value == nil || known != tc.known {
			t.Errorf("%s: value=%v known=%v err=%v, want a value with known=%v", tc.expression, value, known, err, tc.known)
		}
	}
}
