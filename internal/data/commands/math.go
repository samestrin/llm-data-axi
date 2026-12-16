package commands

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/file"
	"github.com/expr-lang/expr/parser"
	"github.com/expr-lang/expr/parser/lexer"
	"github.com/samestrin/llm-data-axi/v2/pkg/output"
	"github.com/spf13/cobra"
)

var (
	mathJSON bool
	mathMin  bool
)

// newMathCmd creates the math command
func newMathCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "math <expression>",
		Short: "Evaluate mathematical expressions safely",
		Long: `Evaluate mathematical expressions safely using the expr library.

Supported operators:
  + - * / % ** (power)

Supported functions:
  abs, round, min, max, floor, ceil, sqrt, pow

Exact integers and float64:
  An expression built only from integers with + - * % ** (exponent >= 0)
  and / that divides evenly is computed exactly, at any size (an ** result
  is capped at 32768 bits). Anything else (a decimal, a function call, a
  negative exponent, or a / with a remainder anywhere in the expression)
  makes the whole expression float64, and a float64 result or integer
  operand beyond 2^53 is refused with exit 1 rather than rounded.
  Nothing else is evaluated: a comparison, ?:, a boolean, a string, a
  name or any other function (int(), len()) is refused with exit 1.
  Near 2^53, + and - are refused when the exact answer is not representable
  in float64, as is a large decimal literal float64 cannot represent exactly;
  these can lose information even when the final magnitude is within 2^53.

Note: For expressions starting with -, use quotes or = prefix:
  llm-data math "(-5 + 10)"
  llm-data math -- -5 + 10

Examples:
  llm-data math "2 + 2"
  llm-data math "round(10 / 3)"
  llm-data math "max(3, 7) ** 2" --json`,
		Args: cobra.MinimumNArgs(1),
		RunE: runMath,
	}

	cmd.Flags().BoolVar(&mathJSON, "json", false, "Output as JSON")
	cmd.Flags().BoolVar(&mathMin, "min", false, "Print just the value under --plain (no effect on TOON or --json)")

	return cmd
}

func runMath(cmd *cobra.Command, args []string) error {
	expression := strings.Join(args, " ")

	// expr uses ^ for power operations.
	expression = strings.ReplaceAll(expression, "**", "^")

	// Define environment with math functions
	env := map[string]interface{}{
		"abs": func(x float64) float64 {
			if x < 0 {
				return -x
			}
			return x
		},
		"round": math.Round,
		"floor": math.Floor,
		"ceil":  math.Ceil,
		"sqrt":  math.Sqrt,
		"pow":   math.Pow,
		"min": func(args ...float64) float64 {
			if len(args) == 0 {
				return 0
			}
			m := args[0]
			for _, v := range args[1:] {
				if v < m {
					m = v
				}
			}
			return m
		},
		"max": func(args ...float64) float64 {
			if len(args) == 0 {
				return 0
			}
			m := args[0]
			for _, v := range args[1:] {
				if v > m {
					m = v
				}
			}
			return m
		},
	}

	// expr's parser reads an integer literal as an int64, so a literal
	// outside int64 is replaced by a name only the exact evaluator resolves.
	parsed, literals := replaceBigIntegerLiterals(expression)
	tree, err := parser.Parse(parsed)
	if err != nil {
		return fmt.Errorf("invalid expression: %v", callersSnippet(err, expression, literals))
	}
	// Only arithmetic is checked for exactness below. Any other construct (a
	// ternary, a comparison, int()) would reach expr.Run unchecked, where an
	// integer is an int64 that wraps, so it is refused before anything runs.
	if construct := unsupportedMathConstruct(tree.Node, literals); construct != "" {
		return fmt.Errorf("math: %s: %s is not supported: math takes numbers, + - * / %% ** and %s", expression, construct, strings.Join(mathHelpers, ", "))
	}
	if err := checkFloatLiteralExactness(expression); err != nil {
		return err
	}

	var result any
	integer, exact, err := exactInteger(tree.Node, expression, literals)
	if err != nil {
		return err
	}
	if exact {
		result = integer
	} else {
		if err := checkFloatOperands(tree.Node, expression, literals); err != nil {
			return err
		}
		// Disable builtins that conflict with Go 1.24's new builtin
		// functions. The patch hands expr the exact value of each integer
		// sub-expression, which expr would otherwise recompute in float64:
		// 2**60 - (2**60 - 1) is 0 there, not 1.
		program, err := expr.Compile(parsed,
			expr.Env(env),
			expr.Patch(exactOperandPatcher{expression: expression, literals: literals}),
			expr.DisableBuiltin("min"),
			expr.DisableBuiltin("max"),
			expr.DisableBuiltin("ceil"),
			expr.DisableBuiltin("floor"),
			expr.DisableBuiltin("abs"),
			expr.DisableBuiltin("round"),
		)
		if err != nil {
			return fmt.Errorf("invalid expression: %v", callersSnippet(err, expression, literals))
		}
		result, err = expr.Run(program, env)
		if err != nil {
			return fmt.Errorf("evaluation error: %v", err)
		}
	}

	// A non-finite result is not an answer. Every format reports it as the
	// same error, before any of them runs: JSON cannot encode it, so --json
	// printed an empty line and exited 0, and plain printed `RESULT: +Inf`.
	if f, ok := result.(float64); ok {
		if err := nonFiniteResult(expression, f); err != nil {
			return err
		}
		if math.Abs(f) > mathMaxExactInteger {
			return fmt.Errorf("math: %s: float64 result exceeds the 2^53 exact-integer limit", expression)
		}
	}

	// Format result value
	var resultStr string
	switch v := result.(type) {
	case float64:
		if v == float64(int64(v)) {
			resultStr = fmt.Sprintf("%d", int64(v))
		} else {
			resultStr = fmt.Sprintf("%.6g", v)
		}
	case int:
		resultStr = fmt.Sprintf("%d", v)
	case int64:
		resultStr = fmt.Sprintf("%d", v)
	case *big.Int:
		resultStr = v.String()
	default:
		resultStr = fmt.Sprintf("%v", v)
	}

	// AXI first. This command prints its JSON by hand rather than through an
	// output.Formatter, so without this branch it would ACCEPT --axi (a
	// persistent root flag) and silently emit JSON — a consumer parsing TOON
	// would get JSON with no error and exit 0.
	if GlobalAXIOutput {
		axiResult := result
		if integer, ok := result.(*big.Int); ok && !integer.IsInt64() && !integer.IsUint64() {
			// The shared AXI projection falls through to float64 outside both machine ranges.
			axiResult = integer.String()
		}
		return output.EncodeAXI(cmd.OutOrStdout(), map[string]interface{}{
			"expression": expression,
			"result":     axiResult,
		})
	}
	// Output based on format flags
	if mathJSON {
		output := map[string]interface{}{
			"expression": expression,
			"result":     result,
		}
		return printJSONLine(cmd.OutOrStdout(), "math: "+expression, output)
	} else if mathMin {
		fmt.Fprintln(cmd.OutOrStdout(), resultStr)
	} else {
		fmt.Fprintf(cmd.OutOrStdout(), "RESULT: %s\n", resultStr)
	}

	return nil
}

const (
	mathMaxExactInteger       = 1 << 53
	mathMaxExactFractionalSum = 1 << 51
	mathMaxExactPowerBits     = 32768
)

// mathHelpers are the functions math documents. A call to anything else is
// refused, including expr's own builtins such as int() and len().
var mathHelpers = []string{"abs", "round", "min", "max", "floor", "ceil", "sqrt", "pow"}

// unsupportedMathConstruct names the outermost construct in node that math
// does not evaluate, or returns "". The walk descends only into kinds
// mathConstruct allows, so a kind it does not know is refused, never skipped.
func unsupportedMathConstruct(node ast.Node, literals map[string]*big.Int) string {
	construct, allowed := mathConstruct(node, literals)
	if !allowed {
		return construct
	}
	var children []ast.Node
	switch n := node.(type) {
	case *ast.UnaryNode:
		children = []ast.Node{n.Node}
	case *ast.BinaryNode:
		children = []ast.Node{n.Left, n.Right}
	case *ast.CallNode:
		children = n.Arguments
	case *ast.BuiltinNode:
		children = n.Arguments
	}
	for _, child := range children {
		if construct := unsupportedMathConstruct(child, literals); construct != "" {
			return construct
		}
	}
	return ""
}

// mathConstruct decides one node, not its children: allowed, or the name of
// the construct for the error. Number literals, unary + and -, the six
// arithmetic operators and calls to mathHelpers are allowed, as are the
// names replaceBigIntegerLiterals gave to integer literals outside int64.
func mathConstruct(node ast.Node, literals map[string]*big.Int) (string, bool) {
	switch n := node.(type) {
	case *ast.IntegerNode, *ast.FloatNode:
		return "", true
	case *ast.UnaryNode:
		switch n.Operator {
		case "-", "+":
			return "", true
		}
		return "the " + n.Operator + " operator", false
	case *ast.BinaryNode:
		switch n.Operator {
		case "+", "-", "*", "/", "%", "^":
			return "", true
		}
		return "the " + n.Operator + " operator", false
	case *ast.CallNode:
		callee, ok := n.Callee.(*ast.IdentifierNode)
		if !ok {
			return "a method call", false
		}
		if slices.Contains(mathHelpers, callee.Value) {
			return "", true
		}
		return "the function " + callee.Value + "()", false
	case *ast.BuiltinNode:
		if slices.Contains(mathHelpers, n.Name) {
			return "", true
		}
		return "the function " + n.Name + "()", false
	case *ast.NilNode:
		return "nil", false
	case *ast.IdentifierNode:
		if _, ok := literals[n.Value]; ok {
			return "", true
		}
		return "the name " + n.Value, false
	case *ast.BoolNode:
		return fmt.Sprintf("the boolean %v", n.Value), false
	case *ast.StringNode:
		return "a string", false
	case *ast.ConstantNode:
		return "a constant", false
	case *ast.ChainNode:
		return "?. optional chaining", false
	case *ast.MemberNode:
		return "member access", false
	case *ast.SliceNode:
		return "a slice", false
	case *ast.ClosureNode:
		return "a closure", false
	case *ast.PointerNode:
		return "the # pointer", false
	case *ast.VariableDeclaratorNode:
		return "let", false
	case *ast.ConditionalNode:
		return "the ?: conditional", false
	case *ast.ArrayNode:
		return "an array", false
	case *ast.MapNode, *ast.PairNode:
		return "a map", false
	}
	return fmt.Sprintf("%T", node), false
}

func exactInteger(node ast.Node, expression string, literals map[string]*big.Int) (*big.Int, bool, error) {
	switch n := node.(type) {
	case *ast.IntegerNode:
		return big.NewInt(int64(n.Value)), true, nil
	case *ast.IdentifierNode:
		if value, ok := literals[n.Value]; ok {
			return value, true, nil
		}
	case *ast.UnaryNode:
		value, exact, err := exactInteger(n.Node, expression, literals)
		if err != nil || !exact {
			return nil, false, err
		}
		switch n.Operator {
		case "-":
			return new(big.Int).Neg(value), true, nil
		case "+":
			return value, true, nil
		}
	case *ast.BinaryNode:
		left, exact, err := exactInteger(n.Left, expression, literals)
		if err != nil || !exact {
			return nil, false, err
		}
		right, exact, err := exactInteger(n.Right, expression, literals)
		if err != nil || !exact {
			return nil, false, err
		}
		switch n.Operator {
		case "+":
			return new(big.Int).Add(left, right), true, nil
		case "-":
			return new(big.Int).Sub(left, right), true, nil
		case "*":
			return new(big.Int).Mul(left, right), true, nil
		case "/":
			if right.Sign() == 0 {
				return nil, false, nil
			}
			quotient, remainder := new(big.Int), new(big.Int)
			quotient.QuoRem(left, right, remainder)
			if remainder.Sign() != 0 {
				return nil, false, nil
			}
			return quotient, true, nil
		case "%":
			if right.Sign() == 0 {
				return nil, false, nil
			}
			return new(big.Int).Rem(left, right), true, nil
		case "^":
			if right.Sign() < 0 {
				return nil, false, nil
			}
			value, err := exactPower(left, right, expression)
			return value, err == nil, err
		}
	}
	return nil, false, nil
}

func exactPower(base, exponent *big.Int, expression string) (*big.Int, error) {
	if base.IsInt64() {
		switch base.Int64() {
		case 0:
			if exponent.Sign() == 0 {
				return big.NewInt(1), nil
			}
			return big.NewInt(0), nil
		case 1:
			return big.NewInt(1), nil
		case -1:
			if exponent.Bit(0) == 0 {
				return big.NewInt(1), nil
			}
			return big.NewInt(-1), nil
		}
	}
	if !powerFitsBitLimit(base, exponent, mathMaxExactPowerBits) {
		return nil, fmt.Errorf("math: %s: exact ** result exceeds the 32768-bit limit", expression)
	}
	return new(big.Int).Exp(base, exponent, nil), nil
}

func powerFitsBitLimit(base, exponent *big.Int, limit int) bool {
	factor := new(big.Int).Abs(base)
	result := big.NewInt(1)
	for i := exponent.BitLen() - 1; i >= 0; i-- {
		result.Mul(result, result)
		if result.BitLen() > limit {
			return false
		}
		if exponent.Bit(i) == 1 {
			result.Mul(result, factor)
			if result.BitLen() > limit {
				return false
			}
		}
	}
	return true
}

func checkFloatOperands(node ast.Node, expression string, literals map[string]*big.Int) error {
	if value, exact, err := exactInteger(node, expression, literals); err != nil {
		return err
	} else if exact {
		if !value.IsInt64() || value.Int64() < -mathMaxExactInteger || value.Int64() > mathMaxExactInteger {
			return fmt.Errorf("math: %s: integer operand %s exceeds the 2^53 exact-integer limit", expression, value.String())
		}
		return nil
	}

	switch n := node.(type) {
	case *ast.UnaryNode:
		return checkFloatOperands(n.Node, expression, literals)
	case *ast.BinaryNode:
		if err := checkFloatOperands(n.Left, expression, literals); err != nil {
			return err
		}
		if err := checkFloatOperands(n.Right, expression, literals); err != nil {
			return err
		}
		if n.Operator == "+" || n.Operator == "-" {
			return checkLargeFloatSum(n.Operator, n.Left, n.Right, expression, literals)
		}
		return nil
	case *ast.CallNode:
		for _, argument := range n.Arguments {
			if err := checkFloatOperands(argument, expression, literals); err != nil {
				return err
			}
		}
	case *ast.BuiltinNode:
		for _, argument := range n.Arguments {
			if err := checkFloatOperands(argument, expression, literals); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkLargeFloatSum compares an addition or subtraction's exact rational
// answer with the nearest float64 when both operands are statically known.
// Above 2^51, an unknown float64 sub-expression is refused too: the command
// cannot prove that evaluating it and then adding it preserves the answer.
func checkLargeFloatSum(operator string, left, right ast.Node, expression string, literals map[string]*big.Int) error {
	leftValue, leftKnown, err := exactMathOperand(left, expression, literals)
	if err != nil {
		return err
	}
	rightValue, rightKnown, err := exactMathOperand(right, expression, literals)
	if err != nil {
		return err
	}
	large := containsLargeFloat64(left) || containsLargeFloat64(right) ||
		exactMathOperandIsLarge(leftValue) || exactMathOperandIsLarge(rightValue)
	if !large {
		return nil
	}
	if leftKnown && rightKnown {
		result := new(big.Rat)
		if operator == "-" {
			result.Sub(leftValue, rightValue)
		} else {
			result.Add(leftValue, rightValue)
		}
		if _, exact := result.Float64(); !exact {
			return fmt.Errorf("math: %s: addition or subtraction above 2^51 is not exact in float64", expression)
		}
		return nil
	}
	return fmt.Errorf("math: %s: addition or subtraction above 2^51 cannot be proven exact in float64", expression)
}

// exactMathOperand returns an operand's exact mathematical value when it can
// be derived. known reports whether operation-by-operation float64 evaluation
// is also proven to reach that value; an unknown operand retains its magnitude
// so the large-sum guard cannot be bypassed by adding zero.
func exactMathOperand(node ast.Node, expression string, literals map[string]*big.Int) (*big.Rat, bool, error) {
	if integer, exact, err := exactInteger(node, expression, literals); err != nil || exact {
		if exact {
			return new(big.Rat).SetInt(integer), true, nil
		}
		return nil, false, err
	}
	switch n := node.(type) {
	case *ast.FloatNode:
		value := new(big.Rat).SetFloat64(n.Value)
		if value == nil {
			return nil, false, nil
		}
		return value, true, nil
	case *ast.UnaryNode:
		value, known, err := exactMathOperand(n.Node, expression, literals)
		if err != nil || value == nil {
			return nil, false, err
		}
		if n.Operator == "-" {
			value.Neg(value)
		}
		return value, known, nil
	case *ast.BinaryNode:
		if n.Operator == "^" {
			// exactInteger took integer powers; what is left, such as 2.0^53,
			// expr evaluates with math.Pow, the same as the pow helper.
			return exactMathCall("pow", []ast.Node{n.Left, n.Right}, expression, literals)
		}
		left, leftKnown, err := exactMathOperand(n.Left, expression, literals)
		if err != nil || left == nil {
			return nil, false, err
		}
		right, rightKnown, err := exactMathOperand(n.Right, expression, literals)
		if err != nil || right == nil {
			return nil, false, err
		}
		value := new(big.Rat)
		switch n.Operator {
		case "+":
			value.Add(left, right)
		case "-":
			value.Sub(left, right)
		case "*":
			value.Mul(left, right)
		case "/":
			if right.Sign() == 0 {
				return nil, false, nil
			}
			value.Quo(left, right)
		default:
			return nil, false, nil
		}
		if !leftKnown || !rightKnown || !exactMathBinaryMatchesFloat64(n.Operator, left, right, value) {
			return value, false, nil
		}
		return value, true, nil
	case *ast.CallNode:
		if callee, ok := n.Callee.(*ast.IdentifierNode); ok {
			return exactMathCall(callee.Value, n.Arguments, expression, literals)
		}
	case *ast.BuiltinNode:
		return exactMathCall(n.Name, n.Arguments, expression, literals)
	}
	return nil, false, nil
}

// exactMathBinaryMatchesFloat64 rejects an exact rational intermediate when
// expr's operation-by-operation float64 evaluation would round any operand or
// the result. The large-sum guard must compare the answer expr will print,
// rather than a different all-rational evaluation of the same syntax.
func exactMathBinaryMatchesFloat64(operator string, left, right, exact *big.Rat) bool {
	leftFloat, leftExact := left.Float64()
	rightFloat, rightExact := right.Float64()
	exactFloat, resultExact := exact.Float64()
	if !leftExact || !rightExact || !resultExact {
		return false
	}
	var actual float64
	switch operator {
	case "+":
		actual = leftFloat + rightFloat
	case "-":
		actual = leftFloat - rightFloat
	case "*":
		actual = leftFloat * rightFloat
	case "/":
		actual = leftFloat / rightFloat
	}
	return actual == exactFloat
}

func exactMathCall(name string, arguments []ast.Node, expression string, literals map[string]*big.Int) (*big.Rat, bool, error) {
	switch name {
	case "abs", "round", "floor", "ceil", "sqrt":
		if len(arguments) != 1 {
			return nil, false, nil
		}
	case "pow":
		if len(arguments) != 2 {
			return nil, false, nil
		}
	case "min", "max":
	default:
		return nil, false, nil
	}
	values := make([]*big.Rat, len(arguments))
	floats := make([]float64, len(arguments))
	allKnown := true
	for i, argument := range arguments {
		value, known, err := exactMathOperand(argument, expression, literals)
		if err != nil || value == nil {
			return nil, false, err
		}
		values[i] = value
		floats[i], _ = value.Float64()
		allKnown = allKnown && known
	}
	value := exactMathHelper(name, values)
	if value == nil {
		// Only a root or power can lack an exact value. Its float64 result
		// still carries the magnitude the large-sum guard needs: pow(4,26.5)
		// is 2^53. A non-finite result has none and stays nil.
		approximate := math.Sqrt(floats[0])
		if name == "pow" {
			approximate = math.Pow(floats[0], floats[1])
		}
		return new(big.Rat).SetFloat64(approximate), false, nil
	}
	// expr evaluates the helper in float64, so the exact value is the printed
	// one only when float64 can hold it: pow(99,9) is not 99^9 there. Agreeing
	// with math.Pow is not enough, since a correctly rounded result agrees
	// with the nearest float rather than the exact value. Every helper here
	// returns a representable exact result unchanged from known arguments.
	_, representable := value.Float64()
	return value, allKnown && representable, nil
}

// exactMathHelper computes a helper over exact arguments. A nil value means
// the exact answer cannot be derived, such as an irrational root.
func exactMathHelper(name string, values []*big.Rat) *big.Rat {
	switch name {
	case "abs":
		return new(big.Rat).Abs(values[0])
	case "pow":
		return exactMathPower(values[0], values[1])
	case "round":
		return exactMathRound(values[0])
	case "floor":
		return exactMathFloor(values[0])
	case "ceil":
		return exactMathCeil(values[0])
	case "sqrt":
		return exactMathSqrt(values[0])
	case "min", "max":
		if len(values) == 0 {
			return big.NewRat(0, 1)
		}
		result := values[0]
		for _, value := range values[1:] {
			comparison := value.Cmp(result)
			if (name == "min" && comparison < 0) || (name == "max" && comparison > 0) {
				result = value
			}
		}
		return result
	}
	return nil
}

func exactMathFloor(value *big.Rat) *big.Rat {
	integer, remainder := new(big.Int), new(big.Int)
	integer.QuoRem(value.Num(), value.Denom(), remainder)
	if remainder.Sign() < 0 {
		integer.Sub(integer, big.NewInt(1))
	}
	return new(big.Rat).SetInt(integer)
}

func exactMathCeil(value *big.Rat) *big.Rat {
	integer, remainder := new(big.Int), new(big.Int)
	integer.QuoRem(value.Num(), value.Denom(), remainder)
	if remainder.Sign() > 0 {
		integer.Add(integer, big.NewInt(1))
	}
	return new(big.Rat).SetInt(integer)
}

// exactMathRound applies math.Round's half-away-from-zero rule without a
// float64 conversion of the operand.
func exactMathRound(value *big.Rat) *big.Rat {
	absolute := new(big.Rat).Abs(value)
	integer, remainder := new(big.Int), new(big.Int)
	integer.QuoRem(absolute.Num(), absolute.Denom(), remainder)
	if new(big.Int).Lsh(remainder, 1).Cmp(absolute.Denom()) >= 0 {
		integer.Add(integer, big.NewInt(1))
	}
	if value.Sign() < 0 {
		integer.Neg(integer)
	}
	return new(big.Rat).SetInt(integer)
}

// exactMathSqrt knows perfect squares, including rational ones. Any other root
// remains unknown and is handled by the large-sum guard or ordinary evaluation.
func exactMathSqrt(value *big.Rat) *big.Rat {
	if value.Sign() < 0 {
		return nil
	}
	numerator, denominator := new(big.Int).Sqrt(value.Num()), new(big.Int).Sqrt(value.Denom())
	if new(big.Int).Mul(numerator, numerator).Cmp(value.Num()) != 0 ||
		new(big.Int).Mul(denominator, denominator).Cmp(value.Denom()) != 0 {
		return nil
	}
	return new(big.Rat).SetFrac(numerator, denominator)
}

// exactMathPower computes only a bounded integer exponent. Anything else stays
// unknown to the conservative guard and to expr's ordinary float64 evaluation.
func exactMathPower(base, exponent *big.Rat) *big.Rat {
	if !exponent.IsInt() || !exponent.Num().IsInt64() {
		return nil
	}
	power := exponent.Num().Int64()
	if power < -mathMaxExactPowerBits || power > mathMaxExactPowerBits || (power < 0 && base.Sign() == 0) {
		return nil
	}
	if power == 0 {
		return big.NewRat(1, 1)
	}
	absolute := power
	if absolute < 0 {
		absolute = -absolute
	}
	numerator := new(big.Int).Exp(base.Num(), big.NewInt(absolute), nil)
	denominator := new(big.Int).Exp(base.Denom(), big.NewInt(absolute), nil)
	if power < 0 {
		numerator, denominator = denominator, numerator
	}
	return new(big.Rat).SetFrac(numerator, denominator)
}

func exactMathOperandIsLarge(value *big.Rat) bool {
	return value != nil && new(big.Rat).Abs(value).Cmp(big.NewRat(mathMaxExactFractionalSum, 1)) >= 0
}

func containsLargeFloat64(node ast.Node) bool {
	if value, ok := node.(*ast.FloatNode); ok {
		return math.Abs(value.Value) >= mathMaxExactFractionalSum
	}
	var children []ast.Node
	switch n := node.(type) {
	case *ast.UnaryNode:
		children = []ast.Node{n.Node}
	case *ast.BinaryNode:
		children = []ast.Node{n.Left, n.Right}
	case *ast.CallNode:
		children = n.Arguments
	case *ast.BuiltinNode:
		children = n.Arguments
	}
	return slices.ContainsFunc(children, containsLargeFloat64)
}

// checkFloatLiteralExactness catches a large decimal literal rounded by expr's
// parser before evaluation. Small decimals keep their established behavior;
// near the integer boundary an inexact source value is refused rather than
// participating in arithmetic as a different number.
func checkFloatLiteralExactness(expression string) error {
	tokens, err := lexer.Lex(file.NewSource(expression))
	if err != nil {
		return nil // the parser reports the syntax error with its source snippet
	}
	for _, token := range tokens {
		if token.Kind != lexer.Number || !strings.ContainsAny(token.Value, ".eE") {
			continue
		}
		text := strings.ReplaceAll(token.Value, "_", "")
		exact, ok := new(big.Rat).SetString(text)
		if !ok {
			continue
		}
		value, err := strconv.ParseFloat(text, 64)
		if err != nil || math.Abs(value) < mathMaxExactFractionalSum {
			continue
		}
		actual := new(big.Rat).SetFloat64(value)
		if actual == nil || exact.Cmp(actual) != 0 {
			return fmt.Errorf("math: %s: decimal operand %s is not exact in float64 near 2^53", expression, token.Value)
		}
	}
	return nil
}

// exactOperandPatcher replaces each integer sub-expression of a float64
// expression with its exact value. checkFloatOperands has already refused
// one beyond 2^53, so every value it writes is exact in float64; a value it
// skips (an int64-overflowing child of an allowed sub-expression, such as
// 2**64 in 2**64 - 2**64) is replaced when its parent is.
type exactOperandPatcher struct {
	expression string
	literals   map[string]*big.Int
}

func (p exactOperandPatcher) Visit(node *ast.Node) {
	value, exact, err := exactInteger(*node, p.expression, p.literals)
	if err != nil || !exact || !value.IsInt64() {
		return
	}
	if v := value.Int64(); v >= -mathMaxExactInteger && v <= mathMaxExactInteger {
		*node = &ast.IntegerNode{Value: int(v)}
	}
}

// replaceBigIntegerLiterals returns expression with each integer literal
// that expr's parser cannot read as an int64 replaced by a name, and the
// literal's value under that name. Each name is padded with _ to its
// literal's length, so an error's line and column are the same in both. It
// reads the literals with expr's own
// lexer and expr's own rules (_ separators, 0x 0o 0b prefixes, a leading 0
// still decimal), so it replaces exactly the literals the parser would
// refuse. The names start with a prefix that occurs nowhere in expression,
// so no name the caller wrote can resolve to a literal.
func replaceBigIntegerLiterals(expression string) (string, map[string]*big.Int) {
	source := file.NewSource(expression)
	tokens, err := lexer.Lex(source)
	if err != nil {
		return expression, nil
	}
	prefix := "mathBigLiteral"
	for strings.Contains(expression, prefix) {
		prefix += "_"
	}
	// A token's location is a line and a rune column, so the rewrite works
	// on the runes of the source the lexer read.
	runes := []rune(source.Content())
	lineStarts := []int{0}
	for i, r := range runes {
		if r == '\n' {
			lineStarts = append(lineStarts, i+1)
		}
	}
	var literals map[string]*big.Int
	var rewritten strings.Builder
	next := 0
	for _, token := range tokens {
		if token.Kind != lexer.Number {
			continue
		}
		value, ok := bigIntegerLiteral(token.Value)
		if !ok || token.Line < 1 || token.Line > len(lineStarts) {
			continue
		}
		start := lineStarts[token.Line-1] + token.Column
		end := start + len([]rune(token.Value))
		if start < next || end > len(runes) || string(runes[start:end]) != token.Value {
			continue
		}
		if literals == nil {
			literals = map[string]*big.Int{}
		}
		name := fmt.Sprintf("%s%d", prefix, len(literals))
		if pad := end - start - len(name); pad > 0 {
			name += strings.Repeat("_", pad)
		}
		literals[name] = value
		rewritten.WriteString(string(runes[next:start]))
		rewritten.WriteString(name)
		next = end
	}
	if literals == nil {
		return expression, nil
	}
	rewritten.WriteString(string(runes[next:]))
	return rewritten.String(), literals
}

// callersSnippet rebinds an expr error found in the rewritten expression to
// the caller's expression, so its snippet shows what the caller wrote, not
// the names replaceBigIntegerLiterals gave the big literals.
func callersSnippet(err error, expression string, literals map[string]*big.Int) error {
	var exprErr *file.Error
	if literals != nil && errors.As(err, &exprErr) {
		return exprErr.Bind(file.NewSource(expression))
	}
	return err
}

// bigIntegerLiteral reads a number token the way expr's parser does and
// returns its value when it is an integer the parser refuses for being
// outside int64. A float, an int64 or a malformed literal is not one.
func bigIntegerLiteral(token string) (*big.Int, bool) {
	value := strings.ReplaceAll(token, "_", "")
	lower := strings.ToLower(value)
	base := 10
	switch {
	case strings.HasPrefix(lower, "0x"):
		base = 0
	case strings.ContainsAny(lower, ".e"):
		return nil, false
	case strings.HasPrefix(lower, "0b"), strings.HasPrefix(lower, "0o"):
		base = 0
	}
	if _, err := strconv.ParseInt(value, base, 64); err == nil {
		return nil, false
	}
	integer, ok := new(big.Int).SetString(value, base)
	if !ok {
		return nil, false
	}
	return integer, true
}

// nonFiniteResult names why v is not a finite number, or returns nil. An
// infinity comes from a division by zero or from overflowing a float64.
func nonFiniteResult(expression string, v float64) error {
	switch {
	case math.IsNaN(v):
		return fmt.Errorf("math: %s: result is NaN: not a number", expression)
	case math.IsInf(v, 0):
		return fmt.Errorf("math: %s: result is %v: division by zero or overflow", expression, v)
	}
	return nil
}
