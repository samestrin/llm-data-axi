package commands

import (
	"bytes"
	"encoding/json"
	"math/big"
	"strconv"
	"strings"
	"testing"
)

func TestMathCommand(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		expected string
		hasError bool
	}{
		{
			name:     "simple addition",
			args:     []string{"2 + 3"},
			expected: "5",
		},
		{
			name:     "subtraction",
			args:     []string{"10 - 4"},
			expected: "6",
		},
		{
			name:     "multiplication",
			args:     []string{"6 * 7"},
			expected: "42",
		},
		{
			name:     "division",
			args:     []string{"20 / 4"},
			expected: "5",
		},
		{
			name:     "complex expression",
			args:     []string{"(2 + 3) * 4"},
			expected: "20",
		},
		{
			name:     "floating point",
			args:     []string{"10 / 3"},
			expected: "3.333",
		},
		{
			name:     "power",
			args:     []string{"2 ** 8"},
			expected: "256",
		},
		{
			name:     "modulo",
			args:     []string{"17 % 5"},
			expected: "2",
		},
		{
			name:     "negative numbers with parens",
			args:     []string{"(-5) + 10"},
			expected: "5",
		},
		{
			name:     "negative numbers with separator",
			args:     []string{"--", "-5 + 10"},
			expected: "5",
		},
		{
			name:     "abs function",
			args:     []string{"abs(-42)"},
			expected: "42",
		},
		{
			name:     "max function",
			args:     []string{"max(1, 5, 3)"},
			expected: "5",
		},
		{
			name:     "min function",
			args:     []string{"min(1, 5, 3)"},
			expected: "1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := newMathCmd()
			buf := new(bytes.Buffer)
			errBuf := new(bytes.Buffer)
			cmd.SetOut(buf)
			cmd.SetErr(errBuf)
			cmd.SetArgs(tt.args)

			err := cmd.Execute()

			if tt.hasError {
				if err == nil {
					t.Errorf("expected error, got nil")
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			output := buf.String()
			if !strings.Contains(output, tt.expected) {
				t.Errorf("output %q should contain %q", output, tt.expected)
			}
		})
	}
}

func TestMathCommandJSONOutput(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		expression string
		result     float64
	}{
		{
			name:       "simple addition json",
			args:       []string{"--json", "2 + 3"},
			expression: "2 + 3",
			result:     5,
		},
		{
			name:       "complex expression json",
			args:       []string{"--json", "(10 * 5) / 2"},
			expression: "(10 * 5) / 2",
			result:     25,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := newMathCmd()
			buf := new(bytes.Buffer)
			cmd.SetOut(buf)
			cmd.SetErr(new(bytes.Buffer))
			cmd.SetArgs(tt.args)

			err := cmd.Execute()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			var result map[string]interface{}
			if err := json.Unmarshal(buf.Bytes(), &result); err != nil {
				t.Fatalf("failed to parse JSON output: %v, output: %s", err, buf.String())
			}

			if result["expression"] != tt.expression {
				t.Errorf("expected expression %q, got %q", tt.expression, result["expression"])
			}

			if result["result"] != tt.result {
				t.Errorf("expected result %v, got %v", tt.result, result["result"])
			}
		})
	}
}

func TestMathCommandMinOutput(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		expected string
	}{
		{
			name:     "simple addition min",
			args:     []string{"--min", "2 + 3"},
			expected: "5\n",
		},
		{
			name:     "floating point min",
			args:     []string{"--min", "10 / 4"},
			expected: "2.5\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := newMathCmd()
			buf := new(bytes.Buffer)
			cmd.SetOut(buf)
			cmd.SetErr(new(bytes.Buffer))
			cmd.SetArgs(tt.args)

			err := cmd.Execute()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			output := buf.String()
			if output != tt.expected {
				t.Errorf("expected %q, got %q", tt.expected, output)
			}
		})
	}
}

// TestMathNonFiniteResultIsAnErrorInEveryFormat defends against a non-finite
// result reading as success. `math "1/0" --json` exited 0 with an EMPTY stdout
// (the json.Marshal error was dropped), --axi leaked the internal message
// "json: unsupported value: +Inf", and plain printed `RESULT: +Inf` with exit
// 0. Every format now reports a structured error naming the expression and
// the value, exit 1, and never an empty stdout under --json or --axi.
func TestMathNonFiniteResultIsAnErrorInEveryFormat(t *testing.T) {
	for _, tc := range []struct {
		expr, value, reason string
	}{
		{"1/0", "+Inf", "division by zero"},
		{"(-1)/0", "-Inf", "division by zero"},
		{"0/0", "NaN", "not a number"},
		{"sqrt(-1)", "NaN", "not a number"},
	} {
		for _, mode := range [][]string{nil, {"--plain"}, {"--plain", "--min"}, {"--json"}, {"--json", "--min"}, {"--axi"}} {
			args := append([]string{"math", tc.expr}, mode...)
			code, stdout, stderr := runCLI(t, args...)
			if code != 1 {
				t.Errorf("%v: exit %d, want 1\nstdout=%q stderr=%q", args, code, stdout, stderr)
			}
			// Plain errors go to stderr; --json and --axi errors to stdout.
			msg := stdout + stderr
			for _, want := range []string{tc.expr, tc.value, tc.reason} {
				if !strings.Contains(msg, want) {
					t.Errorf("%v: error does not name %q:\nstdout=%q stderr=%q", args, want, stdout, stderr)
				}
			}
			if strings.Contains(msg, "unsupported value") {
				t.Errorf("%v: leaked the encoder's internal message: %q", args, msg)
			}
			if strings.Contains(msg, "RESULT:") {
				t.Errorf("%v: printed a result for a non-finite value: %q", args, msg)
			}
			// TOON is the default, so no flag is structured too.
			structured := len(mode) == 0 || mode[0] == "--json" || mode[0] == "--axi"
			if structured {
				if strings.TrimSpace(stdout) == "" {
					t.Errorf("%v: empty stdout", args)
				}
				if len(mode) > 0 && mode[0] == "--json" {
					var got map[string]interface{}
					if err := json.Unmarshal([]byte(stdout), &got); err != nil {
						t.Errorf("%v: stdout is not JSON: %v\n%s", args, err, stdout)
					}
				} else if !strings.Contains(stdout, "error: true") {
					t.Errorf("%v: not a TOON error: %q", args, stdout)
				}
			}
		}
	}
}

// TestMathFiniteResultStillSucceeds is the other side of the non-finite
// check: an ordinary result, including a large finite one and a negative
// zero, must not be mistaken for a non-finite one.
func TestMathFiniteResultStillSucceeds(t *testing.T) {
	for _, expr := range []string{"1/2", "10^300", "(-0.0)", "sqrt(4)"} {
		for _, mode := range [][]string{nil, {"--plain"}, {"--json"}, {"--axi"}} {
			args := append([]string{"math", expr}, mode...)
			code, stdout, stderr := runCLI(t, args...)
			if code != 0 || strings.TrimSpace(stdout) == "" {
				t.Errorf("%v: exit %d stdout=%q stderr=%q", args, code, stdout, stderr)
			}
		}
	}
}

type mathOutputMode struct {
	name string
	flag string
}

var mathOutputModes = []mathOutputMode{
	{name: "TOON"},
	{name: "JSON", flag: "--json"},
	{name: "plain", flag: "--plain"},
}

func mathModeArgs(expression, flag string) []string {
	args := []string{"math", expression}
	if flag != "" {
		args = append(args, flag)
	}
	return args
}

// TestMathExactIntegersInEveryFormat defends the command's core promise: an
// integer expression must not print a rounded float64 or a wrapped int64 as a
// correct answer. Full payload comparisons also pin TOON's quoted digit string
// above 2^53, JSON's bare number, and plain's unrounded digits.
func TestMathExactIntegersInEveryFormat(t *testing.T) {
	for _, tc := range []struct {
		expression        string
		printedExpression string
		result            string
	}{
		{expression: "2**53+1", printedExpression: "2^53+1", result: "9007199254740993"},
		{expression: "10**18+1", printedExpression: "10^18+1", result: "1000000000000000001"},
		{expression: "3**40", printedExpression: "3^40", result: "12157665459056928801"},
		{expression: "9007199254740993/1", printedExpression: "9007199254740993/1", result: "9007199254740993"},
		{expression: "9223372036854775807+1", printedExpression: "9223372036854775807+1", result: "9223372036854775808"},
		{expression: "9223372036854775807*2", printedExpression: "9223372036854775807*2", result: "18446744073709551614"},
	} {
		t.Run(tc.expression, func(t *testing.T) {
			for _, mode := range mathOutputModes {
				t.Run(mode.name, func(t *testing.T) {
					args := mathModeArgs(tc.expression, mode.flag)
					code, stdout, stderr := runCLI(t, args...)
					if code != 0 {
						t.Errorf("exit %d, want 0; stdout=%q stderr=%q", code, stdout, stderr)
					}
					if stderr != "" {
						t.Errorf("stderr=%q, want empty", stderr)
					}

					var want string
					switch mode.name {
					case "TOON":
						want = "expression: " + tc.printedExpression + "\nresult: \"" + tc.result + "\"\n"
					case "JSON":
						want = "{\"expression\":" + strconv.Quote(tc.printedExpression) + ",\"result\":" + tc.result + "}\n"
					case "plain":
						want = "RESULT: " + tc.result + "\n"
					}
					if stdout != want {
						t.Errorf("stdout mismatch\ngot:  %q\nwant: %q", stdout, want)
					}
				})
			}
		})
	}
}

// TestMathInexactIntegerDivisionIsRefused defends the boundary between exact
// integer arithmetic and float64: an operand beyond 2^53 must be refused before
// division silently turns 9007199254740993/2 into 4503599627370496. The error
// payload must name the expression, the operand, and the limit in every mode.
func TestMathInexactIntegerDivisionIsRefused(t *testing.T) {
	const expression = "9007199254740993/2"
	for _, mode := range mathOutputModes {
		t.Run(mode.name, func(t *testing.T) {
			args := mathModeArgs(expression, mode.flag)
			code, stdout, stderr := runCLI(t, args...)
			if code != 1 {
				t.Errorf("exit %d, want 1; stdout=%q stderr=%q", code, stdout, stderr)
			}
			if stderr != "" {
				t.Errorf("stderr=%q, want empty", stderr)
			}

			message := stdout
			switch mode.name {
			case "TOON":
				if !strings.Contains(stdout, "error: true\n") {
					t.Errorf("TOON error marker missing from %q", stdout)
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
				message = payload.Message
			case "plain":
				if !strings.HasPrefix(stdout, "Error: ") {
					t.Errorf("plain error prefix missing from %q", stdout)
				}
			}
			for _, want := range []string{expression, "9007199254740993", "2^53"} {
				if !strings.Contains(message, want) {
					t.Errorf("error does not name %q: %q", want, message)
				}
			}
			if strings.Contains(stdout, "4503599627370496") {
				t.Errorf("rounded result was printed as an answer: %q", stdout)
			}
		})
	}
}

// TestMathZeroDivisorErrorsStayByteIdentical keeps the existing honest errors
// stable when integer arithmetic moves to math/big. In particular, 1%0 must
// remain an error rather than reaching big.Int and panicking.
func TestMathZeroDivisorErrorsStayByteIdentical(t *testing.T) {
	for _, tc := range []struct {
		expression string
		message    string
	}{
		{expression: "1/0", message: "math: 1/0: result is +Inf: division by zero or overflow"},
		{expression: "1%0", message: "invalid expression: integer divide by zero (1:2)\n | 1%0\n | .^"},
	} {
		t.Run(tc.expression, func(t *testing.T) {
			for _, mode := range mathOutputModes {
				t.Run(mode.name, func(t *testing.T) {
					args := mathModeArgs(tc.expression, mode.flag)
					code, stdout, stderr := runCLI(t, args...)
					if code != 1 {
						t.Errorf("exit %d, want 1", code)
					}
					if stderr != "" {
						t.Errorf("stderr=%q, want empty", stderr)
					}

					var want string
					switch mode.name {
					case "TOON":
						want = "error: true\nmessage: " + strconv.Quote(tc.message) + "\n"
					case "JSON":
						want = "{\n  \"error\": true,\n  \"message\": " + strconv.Quote(tc.message) + "\n}\n"
					case "plain":
						want = "Error: " + tc.message + "\n"
					}
					if stdout != want {
						t.Errorf("stdout mismatch\ngot:  %q\nwant: %q", stdout, want)
					}
				})
			}
		})
	}
}

// TestMathOrdinaryResultsStayByteIdentical is the known-good control for the
// exact-integer change: negative powers, float arithmetic and helpers, small
// powers, and non-even division must keep their current representation.
func TestMathOrdinaryResultsStayByteIdentical(t *testing.T) {
	for _, tc := range []struct {
		expression string
		toon       string
		json       string
		plain      string
	}{
		{
			expression: "2**-1",
			toon:       "expression: 2^-1\nresult: 0.5\n",
			json:       "{\"expression\":\"2^-1\",\"result\":0.5}\n",
			plain:      "RESULT: 0.5\n",
		},
		{
			expression: "0.1+0.2",
			toon:       "expression: 0.1+0.2\nresult: 0.30000000000000004\n",
			json:       "{\"expression\":\"0.1+0.2\",\"result\":0.30000000000000004}\n",
			plain:      "RESULT: 0.3\n",
		},
		{
			expression: "sqrt(2)",
			toon:       "expression: sqrt(2)\nresult: 1.4142135623730951\n",
			json:       "{\"expression\":\"sqrt(2)\",\"result\":1.4142135623730951}\n",
			plain:      "RESULT: 1.41421\n",
		},
		{
			expression: "2**10",
			toon:       "expression: 2^10\nresult: 1024\n",
			json:       "{\"expression\":\"2^10\",\"result\":1024}\n",
			plain:      "RESULT: 1024\n",
		},
		{
			expression: "7/2",
			toon:       "expression: 7/2\nresult: 3.5\n",
			json:       "{\"expression\":\"7/2\",\"result\":3.5}\n",
			plain:      "RESULT: 3.5\n",
		},
	} {
		t.Run(tc.expression, func(t *testing.T) {
			for _, mode := range mathOutputModes {
				t.Run(mode.name, func(t *testing.T) {
					args := mathModeArgs(tc.expression, mode.flag)
					code, stdout, stderr := runCLI(t, args...)
					if code != 0 {
						t.Errorf("exit %d, want 0", code)
					}
					if stderr != "" {
						t.Errorf("stderr=%q, want empty", stderr)
					}
					want := tc.toon
					switch mode.name {
					case "JSON":
						want = tc.json
					case "plain":
						want = tc.plain
					}
					if stdout != want {
						t.Errorf("stdout mismatch\ngot:  %q\nwant: %q", stdout, want)
					}
				})
			}
		})
	}
}

// TestMathIntegerOperandsAreRefusedBeforeFloatConversion defends the 2^53
// boundary at every float64 entry point. This includes a computed integer, not
// just a literal: abs(2**53+1) must not silently round its argument.
func TestMathIntegerOperandsAreRefusedBeforeFloatConversion(t *testing.T) {
	for _, tc := range []struct {
		expression string
		integer    string
	}{
		{expression: "9007199254740993+0.5", integer: "9007199254740993"},
		{expression: "(-9007199254740993)/2", integer: "-9007199254740993"},
		{expression: "abs(9007199254740993)", integer: "9007199254740993"},
		{expression: "round(9007199254740993)", integer: "9007199254740993"},
		{expression: "floor(9007199254740993)", integer: "9007199254740993"},
		{expression: "ceil(9007199254740993)", integer: "9007199254740993"},
		{expression: "sqrt(9007199254740993)", integer: "9007199254740993"},
		{expression: "pow(9007199254740993,1)", integer: "9007199254740993"},
		{expression: "min(9007199254740993,1)", integer: "9007199254740993"},
		{expression: "max(1,9007199254740993)", integer: "9007199254740993"},
		{expression: "abs(2**53+1)", integer: "9007199254740993"},
	} {
		t.Run(tc.expression, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, "math", tc.expression, "--plain")
			if code != 1 {
				t.Fatalf("exit %d, want 1; stdout=%q stderr=%q", code, stdout, stderr)
			}
			printedExpression := strings.ReplaceAll(tc.expression, "**", "^")
			for _, want := range []string{printedExpression, tc.integer, "2^53"} {
				if !strings.Contains(stdout, want) {
					t.Errorf("error does not name %q: %q", want, stdout)
				}
			}
			if strings.Contains(stdout, "RESULT:") {
				t.Errorf("printed a rounded answer: %q", stdout)
			}
		})
	}
}

// TestMathLargeFloatResultsAreRefused prevents a finite but inexact float64
// from reaching any formatter. In particular 1e22*1 is finite and
// representable, but above the command's exact-integer limit.
func TestMathLargeFloatResultsAreRefused(t *testing.T) {
	for _, expression := range []string{"1e22*1", "(-1e22)*1", "pow(2,100)"} {
		for _, mode := range mathOutputModes {
			t.Run(expression+"/"+mode.name, func(t *testing.T) {
				code, stdout, stderr := runCLI(t, mathModeArgs(expression, mode.flag)...)
				if code != 1 {
					t.Fatalf("exit %d, want 1; stdout=%q stderr=%q", code, stdout, stderr)
				}
				if !strings.Contains(stdout, expression) || !strings.Contains(stdout, "2^53") {
					t.Errorf("error does not name the expression and 2^53 limit: %q", stdout)
				}
				if strings.Contains(stdout, "RESULT:") || strings.Contains(stdout, "\"result\"") {
					t.Errorf("printed an inexact float64 answer: %q", stdout)
				}
			})
		}
	}
}

// TestMathExactPowerLimitAndSpecialBases defends the 32768-bit preflight. The
// base 0, 1 and -1 cases prove that result size, not exponent size, controls
// the refusal; the huge base-2 case also returns promptly instead of allocating.
func TestMathExactPowerLimitAndSpecialBases(t *testing.T) {
	allowed := new(big.Int).Exp(big.NewInt(2), big.NewInt(32767), nil).String()
	code, stdout, stderr := runCLI(t, "math", "2**32767", "--plain", "--min")
	if code != 0 || stdout != allowed+"\n" || stderr != "" {
		t.Errorf("2**32767: exit %d stdout digits=%d stderr=%q", code, len(strings.TrimSpace(stdout)), stderr)
		if stdout != allowed+"\n" {
			t.Errorf("2**32767 produced the wrong exact integer")
		}
	}

	for _, tc := range []struct {
		expression string
		result     string
	}{
		{expression: "0**(10**300)", result: "0"},
		{expression: "1**(10**300)", result: "1"},
		{expression: "(-1)**(10**300)", result: "1"},
		{expression: "(-1)**(10**300+1)", result: "-1"},
	} {
		t.Run(tc.expression, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, "math", tc.expression, "--plain", "--min")
			if code != 0 || stdout != tc.result+"\n" || stderr != "" {
				t.Errorf("exit %d stdout=%q stderr=%q, want %q", code, stdout, stderr, tc.result+"\n")
			}
		})
	}

	for _, expression := range []string{"2**32768", "2**(10**300)"} {
		t.Run(expression, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, "math", expression, "--plain")
			if code != 1 {
				t.Fatalf("exit %d, want 1; stdout=%q stderr=%q", code, stdout, stderr)
			}
			printedExpression := strings.ReplaceAll(expression, "**", "^")
			if !strings.Contains(stdout, printedExpression) || !strings.Contains(stdout, "32768-bit") {
				t.Errorf("error does not name the expression and 32768-bit limit: %q", stdout)
			}
		})
	}
}

// TestMathComputedZeroDivisorsKeepExistingErrors exercises divisors that are
// not parser constants. The big.Int path must decline them before QuoRem or Rem
// can panic, leaving expr's established division and modulo errors unchanged.
func TestMathComputedZeroDivisorsKeepExistingErrors(t *testing.T) {
	for _, tc := range []struct {
		expression string
		message    string
	}{
		{expression: "1/(2-2)", message: "math: 1/(2-2): result is +Inf: division by zero or overflow"},
		{expression: "1%(2-2)", message: "integer divide by zero"},
	} {
		t.Run(tc.expression, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, "math", tc.expression, "--plain")
			if code != 1 || !strings.Contains(stdout, tc.message) || stderr != "" {
				t.Errorf("exit %d stdout=%q stderr=%q, want error containing %q", code, stdout, stderr, tc.message)
			}
		})
	}
}

// TestMathExactFloatBoundaryStillSucceeds is the known-good control for the
// result guard: |v| == 2^53 is exactly representable and must not be refused.
func TestMathExactFloatBoundaryStillSucceeds(t *testing.T) {
	code, stdout, stderr := runCLI(t, "math", "2**53*1.0", "--plain", "--min")
	if code != 0 || stdout != "9007199254740992\n" || stderr != "" {
		t.Errorf("exit %d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

// TestMathHugeExactIntegersStayExactInTOON defends against projectJSON turning
// integers beyond int64/uint64 into float64. Those values must cross the AXI
// encoder as quoted digits, not as rounded bare numbers with a successful exit.
func TestMathHugeExactIntegersStayExactInTOON(t *testing.T) {
	for _, tc := range []struct {
		expression string
		result     string
	}{
		{expression: "10**30+1", result: "1" + strings.Repeat("0", 29) + "1"},
		{expression: "2**64+1", result: "18446744073709551617"},
		{expression: "10**300+1", result: "1" + strings.Repeat("0", 299) + "1"},
		{expression: "(-2)**65-1", result: "-36893488147419103233"},
	} {
		for _, mode := range []string{"TOON", "--axi"} {
			t.Run(tc.expression+"/"+mode, func(t *testing.T) {
				args := []string{"math", tc.expression}
				if mode == "--axi" {
					args = append(args, mode)
				}
				code, stdout, stderr := runCLI(t, args...)
				if code != 0 || stderr != "" {
					t.Fatalf("exit %d stdout=%q stderr=%q", code, stdout, stderr)
				}
				printedExpression := strings.ReplaceAll(tc.expression, "**", "^")
				want := "expression: " + printedExpression + "\nresult: " + strconv.Quote(tc.result) + "\n"
				if stdout != want {
					t.Errorf("stdout mismatch\ngot:  %q\nwant: %q", stdout, want)
				}
			})
		}
	}
}

// mathExactnessHelp is the help text's statement of which results are exact
// integers and which are float64, compared with whitespace collapsed so a
// re-wrap does not fail the test but a reworded rule does.
const mathExactnessHelp = "An expression built only from integers with + - * % ** " +
	"(exponent >= 0) and / that divides evenly is computed exactly, at any size " +
	"(an ** result is capped at 32768 bits). Anything else (a decimal, a " +
	"function call, a negative exponent, or a / with a remainder anywhere in " +
	"the expression) makes the whole expression float64, and a float64 result " +
	"or integer operand beyond 2^53 is refused with exit 1 rather than rounded."

// TestMathHelpStatesWhichResultsAreExact defends epic 36 T3: after T2 made
// integer arithmetic exact through math/big and refused float64 values beyond
// 2^53, the help still said nothing about which answers are exact, so a caller
// could not tell a 2**64 it can trust from a 2**64.0 it cannot. The help must
// carry the rule, and the limits it names must be the ones the code enforces.
func TestMathHelpStatesWhichResultsAreExact(t *testing.T) {
	long := strings.Join(strings.Fields(newMathCmd().Long), " ")
	if !strings.Contains(long, mathExactnessHelp) {
		t.Errorf("math help does not state the exactness rule %q; help is %q", mathExactnessHelp, long)
	}
	for _, limit := range []string{strconv.Itoa(mathMaxExactPowerBits) + " bits", "2^53"} {
		if !strings.Contains(mathExactnessHelp, limit) {
			t.Errorf("exactness rule does not name the enforced limit %q", limit)
		}
	}
	if mathMaxExactInteger != 1<<53 {
		t.Errorf("mathMaxExactInteger = %d, but the help names 2^53", mathMaxExactInteger)
	}
}

// TestMathIntegerLiteralsBeyondInt64AreExact defends the v2.2.0 gate finding
// math-large-integer-literals-rejected: the help promises exact integers "at
// any size", but expr's parser reads a literal with strconv.ParseInt, so
// 9223372036854775808 + 0 (2^63, one past int64) exited 1 before the big.Int
// evaluator ran. A literal at, just past and far past each int64 boundary is
// computed exactly, in decimal, hex, octal and binary, with _ separators.
func TestMathIntegerLiteralsBeyondInt64AreExact(t *testing.T) {
	for _, tc := range []struct {
		expression string
		result     string
	}{
		{expression: "9223372036854775807 + 0", result: "9223372036854775807"},
		{expression: "9223372036854775808 + 0", result: "9223372036854775808"},
		{expression: "(-9223372036854775808)", result: "-9223372036854775808"},
		{expression: "(-9223372036854775809) + 1", result: "-9223372036854775808"},
		{expression: "9223372036854775808 - 9223372036854775807", result: "1"},
		{expression: "123456789012345678901234567890 * 10", result: "1234567890123456789012345678900"},
		{expression: "18446744073709551616 / 2", result: "9223372036854775808"},
		{expression: "0x10000000000000000 - 1", result: "18446744073709551615"},
		{expression: "0o1000000000000000000000 + 0", result: "9223372036854775808"},
		{expression: "0b1" + strings.Repeat("0", 64) + " + 0", result: "18446744073709551616"},
		{expression: "9_223_372_036_854_775_808 + 0", result: "9223372036854775808"},
		{expression: "(9223372036854775808)**2", result: "85070591730234615865843651857942052864"},
	} {
		t.Run(tc.expression, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, "math", tc.expression, "--plain", "--min")
			if code != 0 || stdout != tc.result+"\n" || stderr != "" {
				t.Errorf("exit %d stdout=%q stderr=%q, want %q", code, stdout, stderr, tc.result+"\n")
			}
		})
	}

	// The expression printed back is the one the caller wrote, not a rewrite.
	code, stdout, _ := runCLI(t, "math", "9223372036854775808 + 1", "--json")
	if want := "{\"expression\":\"9223372036854775808 + 1\",\"result\":9223372036854775809}\n"; code != 0 || stdout != want {
		t.Errorf("--json: exit %d stdout=%q, want %q", code, stdout, want)
	}
}

// TestMathIntegerLiteralsBeyondInt64KeepTheFloatRefusal is the other half of
// the boundary: a big literal in a float64 expression is still refused with
// the 2^53 error, never rounded, and a name that looks like the internal
// placeholder for a big literal is still refused as a name.
func TestMathIntegerLiteralsBeyondInt64KeepTheFloatRefusal(t *testing.T) {
	code, stdout, _ := runCLI(t, "math", "9223372036854775808 + 0.5", "--plain")
	if code != 1 || !strings.Contains(stdout, "9223372036854775808") || !strings.Contains(stdout, "2^53") || strings.Contains(stdout, "RESULT:") {
		t.Errorf("9223372036854775808 + 0.5: exit %d stdout=%q, want the 2^53 refusal", code, stdout)
	}
	for _, expression := range []string{"mathBigLiteral0 + 9223372036854775808", "9223372036854775808 + mathBigLiteral0_"} {
		code, stdout, _ := runCLI(t, "math", expression, "--plain")
		if code != 1 || !strings.Contains(stdout, "the name") || strings.Contains(stdout, "RESULT:") {
			t.Errorf("%s: exit %d stdout=%q, want the name refused", expression, code, stdout)
		}
	}
}

// TestMathFloatPathUsesExactIntegerSubexpressions defends a silent wrong
// answer found reviewing the v2.2.0 gate: checkFloatOperands passed an
// exact sub-expression whose value is within 2^53, but expr then recomputed
// it in float64, where 2**60 is a float and 2**60 - (2**60 - 1) is 0, so
// 2**60 - (2**60 - 1) + 0.5 printed 0.5 with exit 0. The float path must
// use the exact value of each integer sub-expression it allowed.
func TestMathFloatPathUsesExactIntegerSubexpressions(t *testing.T) {
	for _, tc := range []struct {
		expression string
		result     string
	}{
		{expression: "2**60 - (2**60 - 1) + 0.5", result: "1.5"},
		{expression: "abs(2**60 - 2**60 - 3)", result: "3"},
		{expression: "(9223372036854775808 - 9223372036854775807) / 2", result: "0.5"},
		{expression: "1 + 1.5", result: "2.5"},
	} {
		t.Run(tc.expression, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, "math", tc.expression, "--plain", "--min")
			if code != 0 || stdout != tc.result+"\n" || stderr != "" {
				t.Errorf("exit %d stdout=%q stderr=%q, want %q", code, stdout, stderr, tc.result+"\n")
			}
		})
	}
}

// Defends the owner's exact-answer rule near float64's integer boundary. At
// these magnitudes adding a fraction can silently round it away, and a decimal
// literal can be rounded by the parser before subtraction starts; both must be
// errors instead of a printed answer that did not come from the caller's input.
func TestMathRefusesInexactLargeDecimalSums(t *testing.T) {
	for _, expression := range []string{
		"2251799813685248 + 0.25",
		"2251799813685248.25 + 0",
		"abs(4503599627370496) + 0.5",
		"pow(2,52) + 0.5",
		"pow(2,-2) + 2**51",
		"(9007199254740992 / 49) * 49 - 9007199254740992",
		"(9007199254740992 / 49) * 49 - 0",
		"(9007199254740992 / 49) * 49 + 0.0",
		"0 + (9007199254740992 / 49) * 49",
		"(pow(2,53) / 49) * 49 - 0",
		"abs((9007199254740992 / 49) * 49) - 0",
		"round((9007199254740992 / 49) * 49) - 0",
		"floor((9007199254740992 / 49) * 49) - 0",
		"ceil((9007199254740992 / 49) * 49) - 0",
		"min((9007199254740992 / 49) * 49) - 0",
		"max((9007199254740992 / 49) * 49) - 0",
		"pow((9007199254740992 / 49) * 49, 1) - 0",
		"pow(99,9) - pow(970299,3)",
		"pow(4,26.5) - pow(8,53/3)",
		"2.0**53 + 0.5",
		"2.0^53 + 0.5",
		"2.5**40 - 0",
		"4.0**26.5 - 0",
		"pow(2,0.5) + 2**51",
		"pow(0,-1) + 2**51",
		"2**53 + 0.5",
		"4503599627370496 + 0.5",
		"0.5 + 4503599627370496",
		"4503599627370496.0 + 0.5",
		"9007199254740992.0 + 3",
		"abs(4503599627370496.0) + 0.5",
		"(4503599627370496.0 + 0.0) + 0.5",
		"(9007199254740992.0 - 0.0) + 0.5",
		"(4503599627370496.0 * 1) + 0.5",
		"(9007199254740992.0 / 1) + 0.5",
		"(1.0 / 0.0) + 2**53",
		"sqrt(4) + 2**53",
		"2**53 + .inf",
		"9007199254740993.0 - 9007199254740992",
	} {
		t.Run(expression, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, "math", expression, "--plain")
			printed := strings.ReplaceAll(expression, "**", "^")
			if code != 1 || !strings.Contains(stdout, printed) || !strings.Contains(stdout, "2^5") || strings.Contains(stdout, "RESULT:") {
				t.Errorf("exit %d stdout=%q stderr=%q, want an exactness refusal naming the expression and limit", code, stdout, stderr)
			}
		})
	}

	// The bounded-exponent branch returns unknown, leaving the existing
	// non-finite result guard to refuse this overflow. It must never print a result.
	code, stdout, stderr := runCLI(t, "math", "pow(2,40000) + 0.5", "--plain")
	if code != 1 || !strings.Contains(stdout, "+Inf") || strings.Contains(stdout, "RESULT:") || stderr != "" {
		t.Errorf("out-of-range pow: exit %d stdout=%q stderr=%q, want the non-finite refusal", code, stdout, stderr)
	}
}

// Known-good controls for the large-decimal guard: 2^51 still has room for a
// half, multiplication above that boundary can be exact, and ordinary decimal
// arithmetic keeps its established behavior. JSON retains all result digits;
// plain's established %.6g presentation is intentionally not the oracle here.
func TestMathExactLargeDecimalControlsStillSucceed(t *testing.T) {
	for _, tc := range []struct{ expression, want string }{
		{"2**51 + 0.5", "2251799813685248.5"},
		{"((2**51 / 2) * 2) + 0.5", "2251799813685248.5"},
		{"(4503599627370496 / 2) * 2 - 4503599627370496", "0"},
		{"pow(2,51) + 0.5", "2251799813685248.5"},
		{"sqrt(4) + 2**51", "2251799813685250"},
		{"2**51 + sqrt(9)", "2251799813685251"},
		{"max(3,7) + 2**51", "2251799813685255"},
		{"min(3,7) + 2**51", "2251799813685251"},
		{"round(1.5) + 2**51", "2251799813685250"},
		{"round(-1.5) + 2**51", "2251799813685246"},
		{"floor(1.5) + 2**51", "2251799813685249"},
		{"floor(-1.5) + 2**51", "2251799813685246"},
		{"ceil(1.5) + 2**51", "2251799813685250"},
		{"ceil(-1.5) + 2**51", "2251799813685247"},
		{"sqrt(2.25) + 2**51", "2251799813685249.5"},
		{"pow(2,51) + sqrt(4)", "2251799813685250"},
		{"sqrt(4) + 2**52", "4503599627370498"},
		{"pow(2,0) + 2**52", "4503599627370497"},
		{"pow(2,-1) + 2**51", "2251799813685248.5"},
		{"2.0**51 + 0.5", "2251799813685248.5"},
		{"2.0^51 + 0.5", "2251799813685248.5"},
		{"0.5**1 + 2**51", "2251799813685248.5"},
		{"2.0**-1 + 2**51", "2251799813685248.5"},
		{"4503599627370496 * 0.5", "2251799813685248"},
		{"4503599627370496 - 0.5", "4503599627370495.5"},
		{"(-4503599627370496) + 0.5", "-4503599627370495.5"},
		{"(-4503599627370496.0) + 0.5", "-4503599627370495.5"},
		{"4503599627370496.0 + 1", "4503599627370497"},
		{"9007199254740992.0 - 1", "9007199254740991"},
		{"9007199254740992.0 - 9007199254740992.0", "0"},
		{"0.1 + 0.2", "0.30000000000000004"},
	} {
		code, stdout, stderr := runCLI(t, "math", tc.expression, "--json")
		var payload struct {
			Result json.Number `json:"result"`
		}
		decoder := json.NewDecoder(strings.NewReader(stdout))
		decoder.UseNumber()
		if err := decoder.Decode(&payload); err != nil {
			t.Fatalf("%s: invalid JSON: %v: %q", tc.expression, err, stdout)
		}
		if code != 0 || payload.Result.String() != tc.want || stderr != "" {
			t.Errorf("%s: exit %d result=%q stderr=%q, want %q", tc.expression, code, payload.Result, stderr, tc.want)
		}
	}
}

// Defends exactMathSqrt's two guards. Without the perfect-square check,
// sqrt(2) is treated as the exact integer 1, the sum passes the 2^51 guard, and
// float64 prints a rounded answer. Without the negative-root check, big.Int.Sqrt
// panics on -1 and the command crashes instead of refusing.
func TestMathSqrtGuardsRefuseInexactAndNegativeRoots(t *testing.T) {
	for _, expression := range []string{"sqrt(2) + 2**51", "sqrt(-1) + 2**51"} {
		t.Run(expression, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("panicked instead of refusing: %v", r)
				}
			}()
			code, stdout, stderr := runCLI(t, "math", expression, "--json")
			var payload struct {
				Error   bool   `json:"error"`
				Message string `json:"message"`
			}
			if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
				t.Fatalf("invalid JSON: %v: %q", err, stdout)
			}
			want := "math: " + strings.ReplaceAll(expression, "**", "^") + ": addition or subtraction above 2^51 cannot be proven exact in float64"
			if code != 1 || !payload.Error || payload.Message != want || strings.Contains(stdout, "result") || stderr != "" {
				t.Errorf("exit %d stdout=%q stderr=%q, want the refusal %q", code, stdout, stderr, want)
			}
		})
	}
}

// Known-good control for the perfect-square guard: a rational perfect square
// is exact, so its sum above 2^51 must still print every digit.
func TestMathSqrtOfRationalPerfectSquareStaysExact(t *testing.T) {
	code, stdout, stderr := runCLI(t, "math", "sqrt(6.25) + 2**51", "--json")
	var payload struct {
		Result json.Number `json:"result"`
	}
	decoder := json.NewDecoder(strings.NewReader(stdout))
	decoder.UseNumber()
	if err := decoder.Decode(&payload); err != nil {
		t.Fatalf("invalid JSON: %v: %q", err, stdout)
	}
	if code != 0 || payload.Result.String() != "2251799813685250.5" || stderr != "" {
		t.Errorf("exit %d result=%q stderr=%q, want 2251799813685250.5", code, payload.Result, stderr)
	}
}

// Defends exactMathCall's empty min()/max() branch: with no arguments it
// reports 0, matching what expr itself evaluates, so the sum above 2^51 is
// exact and must print 2^51 unchanged rather than a refusal or another number.
func TestMathEmptyMinMaxAreZeroInLargeSums(t *testing.T) {
	for _, expression := range []string{"min() + 2**51", "max() + 2**51", "2**51 - min()", "2**51 - max()"} {
		code, stdout, stderr := runCLI(t, "math", expression, "--json")
		var payload struct {
			Result json.Number `json:"result"`
		}
		decoder := json.NewDecoder(strings.NewReader(stdout))
		decoder.UseNumber()
		if err := decoder.Decode(&payload); err != nil {
			t.Fatalf("%s: invalid JSON: %v: %q", expression, err, stdout)
		}
		if code != 0 || payload.Result.String() != "2251799813685248" || stderr != "" {
			t.Errorf("%s: exit %d result=%q stderr=%q, want 2251799813685248", expression, code, payload.Result, stderr)
		}
	}
}

// Defends exactMathCall's guard for an argument with no derivable value. A
// helper nested around sqrt(-1) or 1/0 has nothing to compute from, and without
// the guard big.Rat dereferences nil and the command panics with exit 2 instead
// of reporting expr's own non-finite result. A nested irrational root is still
// an ordinary small answer.
func TestMathNestedHelperWithoutExactArgumentDoesNotPanic(t *testing.T) {
	for _, expression := range []string{"abs(sqrt(-1)) + 0", "round(1/0) - 0", "pow(sqrt(-1), 2) + 0"} {
		t.Run(expression, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("panicked instead of refusing: %v", r)
				}
			}()
			code, stdout, stderr := runCLI(t, "math", expression, "--plain")
			if code != 1 || !strings.Contains(stdout, "result is ") || strings.Contains(stdout, "RESULT:") || stderr != "" {
				t.Errorf("exit %d stdout=%q stderr=%q, want the non-finite refusal", code, stdout, stderr)
			}
		})
	}
	for _, tc := range []struct{ expression, want string }{
		{"abs(sqrt(2)) + 0", "1.41421\n"},
		{"round(sqrt(2)) + 0", "1\n"},
	} {
		code, stdout, stderr := runCLI(t, "math", tc.expression, "--plain", "--min")
		if code != 0 || stdout != tc.want || stderr != "" {
			t.Errorf("%s: exit %d stdout=%q stderr=%q, want %q", tc.expression, code, stdout, stderr, tc.want)
		}
	}
}

// TestMathBigLiteralSyntaxErrorShowsTheCallersText defends the error a
// caller reads when an expression holding a literal outside int64 does not
// parse: the snippet and its caret must be the caller's own text, not the
// internal name the literal was parsed under.
func TestMathBigLiteralSyntaxErrorShowsTheCallersText(t *testing.T) {
	code, stdout, _ := runCLI(t, "math", "9223372036854775808 +", "--plain")
	want := "\n | 9223372036854775808 +\n | ....................^"
	if code != 1 || !strings.Contains(stdout, want) || strings.Contains(stdout, "mathBigLiteral") {
		t.Errorf("exit %d stdout=%q, want the snippet %q", code, stdout, want)
	}
}
