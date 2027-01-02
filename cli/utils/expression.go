package utils

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"KProbeCLI/helpers"
)

// EvaluateVariables resolves all variables against the HTTP response body.
// Returns a map of variable name -> resolved value (bool or float64).
func EvaluateVariables(body string, variables []helpers.Variable) (map[string]interface{}, error) {
	values := make(map[string]interface{})

	for _, v := range variables {
		switch v.Mode {
		case "bool":
			values[v.Name] = strings.Contains(body, v.Value)

		case "json":
			var jsonData interface{}
			if err := json.Unmarshal([]byte(body), &jsonData); err != nil {
				return nil, fmt.Errorf("failed to parse response as JSON: %w", err)
			}

			result, found := resolveJSONPath(jsonData, v.Query)

			switch v.As {
			case "number":
				if !found {
					return nil, fmt.Errorf("JSON path %q not found for variable %q", v.Query, v.Name)
				}
				num, err := toFloat64(result)
				if err != nil {
					return nil, fmt.Errorf("variable %q: value at %q is not a number: %w", v.Name, v.Query, err)
				}
				values[v.Name] = num

			default: // "bool"
				values[v.Name] = found && isTruthy(result)
			}
		}
	}

	return values, nil
}

// resolveJSONPath walks a parsed JSON structure using a dot-notation path.
// Supports: $.key.nested, $.key[0], $.key[0].nested
func resolveJSONPath(data interface{}, path string) (interface{}, bool) {
	if !strings.HasPrefix(path, "$.") {
		return nil, false
	}

	path = path[2:] // strip "$."
	if path == "" {
		return data, true
	}

	parts := splitJSONPath(path)
	current := data

	for _, part := range parts {
		if part == "" {
			continue
		}

		// Check for array index: key[0]
		if idx := strings.Index(part, "["); idx != -1 {
			key := part[:idx]
			indexStr := part[idx+1 : len(part)-1]
			index, err := strconv.Atoi(indexStr)
			if err != nil {
				return nil, false
			}

			if key != "" {
				obj, ok := current.(map[string]interface{})
				if !ok {
					return nil, false
				}
				current, ok = obj[key]
				if !ok {
					return nil, false
				}
			}

			arr, ok := current.([]interface{})
			if !ok || index < 0 || index >= len(arr) {
				return nil, false
			}
			current = arr[index]
		} else {
			obj, ok := current.(map[string]interface{})
			if !ok {
				return nil, false
			}
			current, ok = obj[part]
			if !ok {
				return nil, false
			}
		}
	}

	return current, true
}

// splitJSONPath splits a JSON path like "data.items[0].value" into parts.
func splitJSONPath(path string) []string {
	var parts []string
	var current strings.Builder
	bracketDepth := 0

	for _, ch := range path {
		if ch == '[' {
			bracketDepth++
			current.WriteRune(ch)
		} else if ch == ']' {
			bracketDepth--
			current.WriteRune(ch)
		} else if ch == '.' && bracketDepth == 0 {
			parts = append(parts, current.String())
			current.Reset()
		} else {
			current.WriteRune(ch)
		}
	}

	if current.Len() > 0 {
		parts = append(parts, current.String())
	}

	return parts
}

func toFloat64(v interface{}) (float64, error) {
	switch val := v.(type) {
	case float64:
		return val, nil
	case int:
		return float64(val), nil
	case json.Number:
		return val.Float64()
	case string:
		return strconv.ParseFloat(val, 64)
	case bool:
		if val {
			return 1, nil
		}
		return 0, nil
	default:
		return 0, fmt.Errorf("cannot convert %T to number", v)
	}
}

func isTruthy(v interface{}) bool {
	if v == nil {
		return false
	}
	switch val := v.(type) {
	case bool:
		return val
	case float64:
		return val != 0
	case string:
		return val != ""
	case []interface{}:
		return len(val) > 0
	case map[string]interface{}:
		return len(val) > 0
	default:
		return true
	}
}

// ===== EXPRESSION EVALUATION =====

// Token types for the expression parser
const (
	tokIdent  = iota // variable name
	tokNumber        // numeric literal
	tokAnd           // &&
	tokOr            // ||
	tokNot           // !
	tokLParen        // (
	tokRParen        // )
	tokGt            // >
	tokLt            // <
	tokGe            // >=
	tokLe            // <=
	tokEq            // ==
	tokNe            // !=
)

type token struct {
	typ int
	val string
}

// operand is an evaluated sub-expression together with what is needed to explain its value.
type operand struct {
	val    interface{} // bool or float64
	isBool bool
	text   string   // source form, used to describe comparisons
	facts  []string // atomic conditions that determined the boolean value
	vars   []string // "name = value" of the referenced variables
}

// EvaluateExpression evaluates a logical expression against resolved variable values.
// Besides the result it returns the atomic conditions that determined it (e.g. "cpu < 80 is false (cpu = 92)"),
// so a failure can point at the part of the expression that did not hold.
func EvaluateExpression(expr string, values map[string]interface{}) (bool, []string, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return true, nil, nil
	}

	tokens, err := tokenize(expr)
	if err != nil {
		return false, nil, err
	}

	p := &parser{tokens: tokens, pos: 0, values: values}
	result, err := p.parseOr()
	if err != nil {
		return false, nil, err
	}

	if p.pos < len(p.tokens) {
		return false, nil, fmt.Errorf("unexpected token %q at position %d", p.tokens[p.pos].val, p.pos)
	}

	return result.val.(bool), result.facts, nil
}

func tokenize(expr string) ([]token, error) {
	var tokens []token
	i := 0
	s := []rune(expr)

	for i < len(s) {
		// Skip whitespace
		if unicode.IsSpace(s[i]) {
			i++
			continue
		}

		// Parentheses
		if s[i] == '(' {
			tokens = append(tokens, token{tokLParen, "("})
			i++
			continue
		}
		if s[i] == ')' {
			tokens = append(tokens, token{tokRParen, ")"})
			i++
			continue
		}

		// Two-character operators
		if i+1 < len(s) {
			two := string(s[i : i+2])
			switch two {
			case "&&":
				tokens = append(tokens, token{tokAnd, "&&"})
				i += 2
				continue
			case "||":
				tokens = append(tokens, token{tokOr, "||"})
				i += 2
				continue
			case ">=":
				tokens = append(tokens, token{tokGe, ">="})
				i += 2
				continue
			case "<=":
				tokens = append(tokens, token{tokLe, "<="})
				i += 2
				continue
			case "==":
				tokens = append(tokens, token{tokEq, "=="})
				i += 2
				continue
			case "!=":
				tokens = append(tokens, token{tokNe, "!="})
				i += 2
				continue
			}
		}

		// Single-character operators
		if s[i] == '!' {
			tokens = append(tokens, token{tokNot, "!"})
			i++
			continue
		}
		if s[i] == '>' {
			tokens = append(tokens, token{tokGt, ">"})
			i++
			continue
		}
		if s[i] == '<' {
			tokens = append(tokens, token{tokLt, "<"})
			i++
			continue
		}

		// Numeric literals (including negative numbers and decimals)
		if unicode.IsDigit(s[i]) || (s[i] == '-' && i+1 < len(s) && unicode.IsDigit(s[i+1])) {
			start := i
			if s[i] == '-' {
				i++
			}
			for i < len(s) && (unicode.IsDigit(s[i]) || s[i] == '.') {
				i++
			}
			tokens = append(tokens, token{tokNumber, string(s[start:i])})
			continue
		}

		// Identifiers (variable names)
		if s[i] == '_' || unicode.IsLetter(s[i]) {
			start := i
			for i < len(s) && (unicode.IsLetter(s[i]) || unicode.IsDigit(s[i]) || s[i] == '_') {
				i++
			}
			tokens = append(tokens, token{tokIdent, string(s[start:i])})
			continue
		}

		return nil, fmt.Errorf("unexpected character %q at position %d", string(s[i]), i+1)
	}

	return tokens, nil
}

// Recursive descent parser
// Precedence (lowest to highest): OR, AND, comparison, unary NOT, primary
type parser struct {
	tokens []token
	pos    int
	values map[string]interface{}
}

func (p *parser) peek() *token {
	if p.pos < len(p.tokens) {
		return &p.tokens[p.pos]
	}
	return nil
}

func (p *parser) next() *token {
	t := p.peek()
	if t != nil {
		p.pos++
	}
	return t
}

// parseOr: expr || expr
func (p *parser) parseOr() (operand, error) {
	left, err := p.parseAnd()
	if err != nil {
		return operand{}, err
	}

	for p.peek() != nil && p.peek().typ == tokOr {
		p.next()
		right, err := p.parseAnd()
		if err != nil {
			return operand{}, err
		}
		left = combineLogical(left, right, "||")
	}

	return left, nil
}

// parseAnd: expr && expr
func (p *parser) parseAnd() (operand, error) {
	left, err := p.parseComparison()
	if err != nil {
		return operand{}, err
	}

	for p.peek() != nil && p.peek().typ == tokAnd {
		p.next()
		right, err := p.parseComparison()
		if err != nil {
			return operand{}, err
		}
		left = combineLogical(left, right, "&&")
	}

	return left, nil
}

// combineLogical joins two boolean operands and keeps only the facts that decided the result:
// the false operands of a failed &&, the true operands of a passed ||, otherwise both.
func combineLogical(left, right operand, op string) operand {
	l := left.val.(bool)
	r := right.val.(bool)

	var val bool
	var decisive bool // the operand value that alone decides the result
	if op == "&&" {
		val = l && r
		decisive = false
	} else {
		val = l || r
		decisive = true
	}

	var facts []string
	if val == decisive {
		if l == decisive {
			facts = append(facts, left.facts...)
		}
		if r == decisive {
			facts = append(facts, right.facts...)
		}
	} else {
		facts = concat(left.facts, right.facts)
	}

	return operand{
		val:    val,
		isBool: true,
		text:   left.text + " " + op + " " + right.text,
		facts:  dedupe(facts),
		vars:   dedupe(concat(left.vars, right.vars)),
	}
}

// parseComparison: value (> | < | >= | <= | == | !=) value
func (p *parser) parseComparison() (operand, error) {
	left, err := p.parseUnary()
	if err != nil {
		return operand{}, err
	}

	t := p.peek()
	if t == nil {
		if left.isBool {
			return left, nil
		}
		return operand{}, fmt.Errorf("numeric value used without comparison operator")
	}

	switch t.typ {
	case tokGt, tokLt, tokGe, tokLe, tokEq, tokNe:
		op := p.next()
		right, err := p.parseUnary()
		if err != nil {
			return operand{}, err
		}

		leftNum, errL := toFloat64(left.val)
		rightNum, errR := toFloat64(right.val)
		if errL != nil || errR != nil {
			return operand{}, fmt.Errorf("comparison requires numeric values")
		}

		var res bool
		switch op.typ {
		case tokGt:
			res = leftNum > rightNum
		case tokLt:
			res = leftNum < rightNum
		case tokGe:
			res = leftNum >= rightNum
		case tokLe:
			res = leftNum <= rightNum
		case tokEq:
			res = leftNum == rightNum
		case tokNe:
			res = leftNum != rightNum
		}

		return atom(left.text+" "+op.val+" "+right.text, res, concat(left.vars, right.vars)), nil
	}

	if left.isBool {
		return left, nil
	}

	// A bare number that isn't compared – treat as truthy (non-zero)
	num, _ := toFloat64(left.val)
	return atom(left.text, num != 0, left.vars), nil
}

// parseUnary: !expr or primary
func (p *parser) parseUnary() (operand, error) {
	if p.peek() != nil && p.peek().typ == tokNot {
		p.next()
		inner, err := p.parseUnary()
		if err != nil {
			return operand{}, err
		}

		text := "!" + inner.text
		if inner.isBool {
			// The facts that made the inner value true are exactly why its negation is false (and vice versa)
			return operand{val: !inner.val.(bool), isBool: true, text: text, facts: inner.facts, vars: inner.vars}, nil
		}
		num, _ := toFloat64(inner.val)
		return atom(text, num == 0, inner.vars), nil
	}
	return p.parsePrimary()
}

// parsePrimary: (expr) | identifier | number
func (p *parser) parsePrimary() (operand, error) {
	t := p.peek()
	if t == nil {
		return operand{}, fmt.Errorf("unexpected end of expression")
	}

	switch t.typ {
	case tokLParen:
		p.next()
		result, err := p.parseOr()
		if err != nil {
			return operand{}, err
		}
		if p.peek() == nil || p.peek().typ != tokRParen {
			return operand{}, fmt.Errorf("expected closing parenthesis")
		}
		p.next()
		result.text = "(" + result.text + ")"
		return result, nil

	case tokIdent:
		p.next()
		val, ok := p.values[t.val]
		if !ok {
			return operand{}, fmt.Errorf("undefined variable %q", t.val)
		}

		vars := []string{t.val + " = " + formatValue(val)}
		if b, isBool := val.(bool); isBool {
			return operand{val: b, isBool: true, text: t.val, facts: []string{t.val + " is " + strconv.FormatBool(b)}, vars: vars}, nil
		}
		return operand{val: val, isBool: false, text: t.val, vars: vars}, nil

	case tokNumber:
		p.next()
		num, err := strconv.ParseFloat(t.val, 64)
		if err != nil {
			return operand{}, fmt.Errorf("invalid number %q", t.val)
		}
		return operand{val: num, isBool: false, text: t.val}, nil

	default:
		return operand{}, fmt.Errorf("unexpected token %q", t.val)
	}
}

// atom builds a boolean operand that explains itself, e.g. "cpu < 80 is false (cpu = 92)".
func atom(text string, val bool, vars []string) operand {
	vars = dedupe(vars)
	fact := text + " is " + strconv.FormatBool(val)
	if len(vars) > 0 {
		fact += " (" + strings.Join(vars, ", ") + ")"
	}
	return operand{val: val, isBool: true, text: text, facts: []string{fact}, vars: vars}
}

// formatValue renders a resolved variable value for output.
func formatValue(v interface{}) string {
	switch val := v.(type) {
	case bool:
		return strconv.FormatBool(val)
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	default:
		return fmt.Sprint(v)
	}
}

// concat returns a new slice, so appending never writes into the backing array of an operand.
func concat(a, b []string) []string {
	out := make([]string, 0, len(a)+len(b))
	out = append(out, a...)
	return append(out, b...)
}

func dedupe(items []string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		if !seen[item] {
			seen[item] = true
			out = append(out, item)
		}
	}
	return out
}
