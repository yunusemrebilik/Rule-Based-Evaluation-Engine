package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// --- DATA STRUCTURES ---

type User struct {
	ID             string `json:"id"`
	Country        string `json:"country"`
	FirstSession   *int64 `json:"first_session"`
	LastSession    *int64 `json:"last_session"`
	LastPurchaseAt *int64 `json:"last_purchase_at"`
	Level          *int   `json:"level"`
	PurchaseAmount *int   `json:"purchase_amount"`
}

type EvaluateRequest struct {
	User     User              `json:"user"`
	Segments map[string]string `json:"segments"`
}

type EvaluateResponse struct {
	Results map[string]bool `json:"results"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}

type EvalContext struct {
	Now  int64
	User User
}

var functions = map[string]func(ctx EvalContext) (interface{}, error){
	"_now": func(ctx EvalContext) (interface{}, error) {
		return ctx.Now, nil
	},
}

func _now() int64 {
	return time.Now().Unix()
}

// --- VALIDATION ---

func validateUser(u *User) error {
	if u.ID == "" {
		return fmt.Errorf("field 'id' is required and cannot be empty")
	}
	if u.Country == "" {
		return fmt.Errorf("field 'country' is required and cannot be empty")
	}
	if u.FirstSession == nil || *u.FirstSession < 0 {
		return fmt.Errorf("field 'first_session' is required and must be non-negative")
	}
	if u.LastSession == nil || *u.LastSession < 0 {
		return fmt.Errorf("field 'last_session' is required and must be non-negative")
	}
	if u.LastPurchaseAt == nil || *u.LastPurchaseAt < 0 {
		return fmt.Errorf("field 'last_purchase_at' is required and must be non-negative")
	}
	if u.Level == nil || *u.Level < 0 {
		return fmt.Errorf("field 'level' is required and must be non-negative")
	}
	if u.PurchaseAmount == nil || *u.PurchaseAmount < 0 {
		return fmt.Errorf("field 'purchase_amount' is required and must be non-negative")
	}
	return nil
}

// --- LEXER ---

type TokenType int

const (
	TokenIdentifier TokenType = iota
	TokenStringLiteral
	TokenNumberLiteral
	TokenOperator
	TokenLParen
	TokenRParen
)

type Token struct {
	Type  TokenType
	Value string
}

func Tokenize(input string) ([]Token, error) {
	tokens := make([]Token, 0, len(input)/3)
	runes := []rune(input)
	n := len(runes)
	i := 0

	for i < n {
		ch := runes[i]

		if unicode.IsSpace(ch) {
			i++
			continue
		}

		// Operators: <, >, <=, >=, =, !=
		if strings.ContainsRune("<>=!", ch) {
			start := i
			i++
			if i < n && runes[i] == '=' {
				i++
			}
			tokens = append(tokens, Token{Type: TokenOperator, Value: string(runes[start:i])})
			continue
		}

		// Parentheses
		if ch == '(' {
			i++
			tokens = append(tokens, Token{Type: TokenLParen})
			continue
		}
		if ch == ')' {
			i++
			tokens = append(tokens, Token{Type: TokenRParen})
			continue
		}

		// String Literals (e.g., 'Turkey')
		if ch == '\'' {
			i++ // opening quote
			var sb strings.Builder
			unterminated := true

			for i < n {
				if runes[i] == '\'' {
					if i+1 < n && runes[i+1] == '\'' {
						sb.WriteRune('\'')
						i += 2
						continue
					}
					i++ // closing quote
					unterminated = false
					break
				}
				sb.WriteRune(runes[i])
				i++
			}

			if unterminated {
				return nil, fmt.Errorf("unterminated string literal")
			}

			tokens = append(tokens, Token{Type: TokenStringLiteral, Value: sb.String()})
			continue
		}

		// Numbers
		if unicode.IsDigit(ch) {
			start := i
			for i < n && unicode.IsDigit(runes[i]) {
				i++
			}
			tokens = append(tokens, Token{Type: TokenNumberLiteral, Value: string(runes[start:i])})
			continue
		}

		// Identifiers / Keywords / Functions
		if unicode.IsLetter(ch) || ch == '_' {
			start := i
			for i < n && (unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i]) || runes[i] == '_') {
				i++
			}
			val := string(runes[start:i])
			upperVal := strings.ToUpper(val)

			// Operator Check
			if upperVal == "AND" || upperVal == "OR" {
				tokens = append(tokens, Token{Type: TokenOperator, Value: upperVal})
				continue
			}

			// Identifier
			tokens = append(tokens, Token{Type: TokenIdentifier, Value: val})
			continue
		}

		// Arithmetic Operators
		if strings.ContainsRune("+-*/", ch) {
			i++
			tokens = append(tokens, Token{Type: TokenOperator, Value: string(ch)})
			continue
		}
		return nil, fmt.Errorf("unknown character: %c", ch)
	}
	return tokens, nil
}

// --- PARSER ---

func precedence(op string) int {
	switch op {
	case "OR":
		return 1
	case "AND":
		return 2
	case "<", ">", "<=", ">=", "=", "!=":
		return 3
	case "+", "-":
		return 4
	case "*", "/":
		return 5
	default:
		return 0
	}
}

func ParseToRPN(tokens []Token) ([]Token, error) {
	outputQueue := make([]Token, 0, len(tokens))
	operatorStack := make([]Token, 0, len(tokens))

	i := 0
	n := len(tokens)
	for i < n {
		token := tokens[i]

		switch token.Type {
		case TokenNumberLiteral, TokenStringLiteral:
			outputQueue = append(outputQueue, token)
			i++
		case TokenIdentifier:
			if i+2 < n && tokens[i+1].Type == TokenLParen && tokens[i+2].Type == TokenRParen {
				outputQueue = append(outputQueue, Token{Type: TokenIdentifier, Value: token.Value + "()"})
				i += 3
			} else {
				outputQueue = append(outputQueue, token)
				i++
			}
		case TokenLParen:
			operatorStack = append(operatorStack, token)
			i++
		case TokenRParen:
			for len(operatorStack) > 0 && operatorStack[len(operatorStack)-1].Type != TokenLParen {
				outputQueue = append(outputQueue, operatorStack[len(operatorStack)-1])
				operatorStack = operatorStack[:len(operatorStack)-1]
			}
			if len(operatorStack) == 0 {
				return nil, fmt.Errorf("mismatched parentheses")
			}
			operatorStack = operatorStack[:len(operatorStack)-1]
			i++
		case TokenOperator:
			for len(operatorStack) > 0 {
				top := operatorStack[len(operatorStack)-1]
				if top.Type == TokenOperator && precedence(top.Value) >= precedence(token.Value) {
					outputQueue = append(outputQueue, top)
					operatorStack = operatorStack[:len(operatorStack)-1]
				} else {
					break
				}
			}
			operatorStack = append(operatorStack, token)
			i++
		}
	}

	for len(operatorStack) > 0 {
		top := operatorStack[len(operatorStack)-1]
		if top.Type == TokenLParen {
			return nil, fmt.Errorf("mismatched parentheses")
		}
		outputQueue = append(outputQueue, top)
		operatorStack = operatorStack[:len(operatorStack)-1]
	}

	return outputQueue, nil
}

// --- 5. EVALUATOR ---

func getUserField(u *User, field string) (interface{}, error) {
	switch field {
	case "id":
		return u.ID, nil
	case "country":
		return u.Country, nil
	case "level":
		return int64(*u.Level), nil
	case "purchase_amount":
		return int64(*u.PurchaseAmount), nil
	case "first_session":
		return *u.FirstSession, nil
	case "last_session":
		return *u.LastSession, nil
	case "last_purchase_at":
		return *u.LastPurchaseAt, nil
	default:
		return nil, fmt.Errorf("unknown field: %s", field)
	}
}

func evaluateRPN(tokens []Token, ctx EvalContext) (bool, error) {
	stack := make([]interface{}, 0, len(tokens)/2+1)

	for _, token := range tokens {
		switch token.Type {
		case TokenNumberLiteral:
			val, err := strconv.ParseInt(token.Value, 10, 64)
			if err != nil {
				return false, err
			}
			stack = append(stack, val)
		case TokenStringLiteral:
			stack = append(stack, token.Value)
		case TokenIdentifier:
			if before, ok := strings.CutSuffix(token.Value, "()"); ok {
				fnName := before

				fn, ok := functions[fnName]
				if !ok {
					return false, fmt.Errorf("undefined function: %s()", fnName)
				}

				res, err := fn(ctx)
				if err != nil {
					return false, err
				}
				stack = append(stack, res)
			} else {
				val, err := getUserField(&ctx.User, token.Value)
				if err != nil {
					return false, err
				}
				stack = append(stack, val)
			}
		case TokenOperator:
			n := len(stack)
			if n < 2 {
				return false, fmt.Errorf("insufficient operands")
			}

			b, a := stack[n-1], stack[n-2]
			stack = stack[:n-2]

			res, err := applyOp(token.Value, a, b)
			if err != nil {
				return false, err
			}
			stack = append(stack, res)
		}
	}

	if len(stack) != 1 {
		return false, fmt.Errorf("invalid evaluation result")
	}

	res, ok := stack[0].(bool)
	if !ok {
		return false, fmt.Errorf("result is not boolean")
	}
	return res, nil
}

func applyOp(op string, a interface{}, b interface{}) (interface{}, error) {
	switch valA := a.(type) {
	case int64:
		if valB, ok := b.(int64); ok {
			switch op {
			case "+":
				return valA + valB, nil
			case "-":
				return valA - valB, nil
			case "*":
				return valA * valB, nil
			case "/":
				if valB == 0 {
					return nil, fmt.Errorf("division by zero")
				}
				return valA / valB, nil
			case ">":
				return valA > valB, nil
			case "<":
				return valA < valB, nil
			case ">=":
				return valA >= valB, nil
			case "<=":
				return valA <= valB, nil
			case "=":
				return valA == valB, nil
			case "!=":
				return valA != valB, nil
			}
		}
	case string:
		if valB, ok := b.(string); ok {
			switch op {
			case "=":
				return valA == valB, nil
			case "!=":
				return valA != valB, nil
			}
		}
	case bool:
		if valB, ok := b.(bool); ok {
			switch op {
			case "AND":
				return valA && valB, nil
			case "OR":
				return valA || valB, nil
			case "=":
				return valA == valB, nil
			case "!=":
				return valA != valB, nil
			}
		}
	}
	return nil, fmt.Errorf("type mismatch or invalid operator: %v %s %v", a, op, b)
}

// --- SERVER HANDLERS ---

func evaluateHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		http.ServeFile(w, r, "test.html")
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	var req EvaluateRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		sendError(w, fmt.Sprintf("JSON Decode Error: %v", err), http.StatusBadRequest)
		return
	}

	if err := validateUser(&req.User); err != nil {
		sendError(w, fmt.Sprintf("Validation Error: %v", err), http.StatusBadRequest)
		return
	}

	results := make(map[string]bool)
	ctx := EvalContext{Now: _now(), User: req.User}

	for key, rule := range req.Segments {
		tokens, err := Tokenize(rule)
		if err != nil {
			sendError(w, fmt.Sprintf("Tokenize Error in '%s': %v", key, err), http.StatusBadRequest)
			return
		}

		rpn, err := ParseToRPN(tokens)
		if err != nil {
			sendError(w, fmt.Sprintf("Parse Error in '%s': %v", key, err), http.StatusBadRequest)
			return
		}

		res, err := evaluateRPN(rpn, ctx)
		if err != nil {
			sendError(w, fmt.Sprintf("Eval Error in '%s': %v", key, err), http.StatusBadRequest)
			return
		}
		results[key] = res
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(EvaluateResponse{Results: results})
}

func sendError(w http.ResponseWriter, msg string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(ErrorResponse{Error: msg})
}

func main() {
	http.HandleFunc("/evaluate", evaluateHandler)
	port := os.Getenv("PORT")
	if port == "" {
		port = "3000"
	}
	log.Printf("Server started on port %s", port)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}
