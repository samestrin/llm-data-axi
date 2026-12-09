package commands

import (
	"fmt"
	"math"
	"math/big"
	"strings"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/parser"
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

	// Compile and run expression
	// Disable builtins that conflict with Go 1.24's new builtin functions
	program, err := expr.Compile(expression,
		expr.Env(env),
		expr.DisableBuiltin("min"),
		expr.DisableBuiltin("max"),
		expr.DisableBuiltin("ceil"),
		expr.DisableBuiltin("floor"),
		expr.DisableBuiltin("abs"),
		expr.DisableBuiltin("round"),
	)
	if err != nil {
		return fmt.Errorf("invalid expression: %v", err)
	}

	tree, err := parser.Parse(expression)
	if err != nil {
		return fmt.Errorf("invalid expression: %v", err)
	}

	var result any
	integer, exact, err := exactInteger(tree.Node, expression)
	if err != nil {
		return err
	}
	if exact {
		result = integer
	} else {
		if err := checkFloatOperands(tree.Node, expression); err != nil {
			return err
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
	mathMaxExactInteger   = 1 << 53
	mathMaxExactPowerBits = 32768
)

func exactInteger(node ast.Node, expression string) (*big.Int, bool, error) {
	switch n := node.(type) {
	case *ast.IntegerNode:
		return big.NewInt(int64(n.Value)), true, nil
	case *ast.UnaryNode:
		value, exact, err := exactInteger(n.Node, expression)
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
		left, exact, err := exactInteger(n.Left, expression)
		if err != nil || !exact {
			return nil, false, err
		}
		right, exact, err := exactInteger(n.Right, expression)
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

func checkFloatOperands(node ast.Node, expression string) error {
	if value, exact, err := exactInteger(node, expression); err != nil {
		return err
	} else if exact {
		if !value.IsInt64() || value.Int64() < -mathMaxExactInteger || value.Int64() > mathMaxExactInteger {
			return fmt.Errorf("math: %s: integer operand %s exceeds the 2^53 exact-integer limit", expression, value.String())
		}
		return nil
	}

	switch n := node.(type) {
	case *ast.UnaryNode:
		return checkFloatOperands(n.Node, expression)
	case *ast.BinaryNode:
		if err := checkFloatOperands(n.Left, expression); err != nil {
			return err
		}
		return checkFloatOperands(n.Right, expression)
	case *ast.CallNode:
		for _, argument := range n.Arguments {
			if err := checkFloatOperands(argument, expression); err != nil {
				return err
			}
		}
	case *ast.BuiltinNode:
		for _, argument := range n.Arguments {
			if err := checkFloatOperands(argument, expression); err != nil {
				return err
			}
		}
	}
	return nil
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
