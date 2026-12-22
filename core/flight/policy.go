// Package flight provides a model-free policy, read-only SQLite queries and
// local decision records. It does not grant access to any other Golem tool.
package flight

import (
	"errors"
	"strings"
	"unicode/utf8"

	ast "github.com/rqlite/sql"
)

const (
	Policy = "sqlite-read-v1"
	MaxSQL = 32 << 10
)

type Decision struct {
	Policy string `json:"policy"`
	Status string `json:"status"`
	Code   string `json:"code,omitempty"`
}

// Check is offline. ALLOW does not assert that the database can run the SQL.
func Check(query string) Decision {
	return evaluate(query, nil)
}

func evaluate(query string, aliases maskedAliases) Decision {
	if code := violation(query, aliases); code != "" {
		return Decision{Policy, "DENIED", code}
	}
	return Decision{Policy: Policy, Status: "ALLOW"}
}

func violation(query string, aliases maskedAliases) string {
	if len(query) > MaxSQL {
		return "SQL_TOO_LARGE"
	}
	if !utf8.ValidString(query) || strings.IndexByte(query, 0) >= 0 {
		return "PARSE_FAILED"
	}
	statements, err := ast.NewParser(strings.NewReader(query)).ParseStatements()
	if err != nil {
		return "PARSE_FAILED"
	}
	if len(statements) == 0 {
		return "EMPTY_SQL"
	}
	if len(statements) != 1 {
		return "MULTI_STATEMENT_FORBIDDEN"
	}
	switch stmt := statements[0].(type) {
	case *ast.InsertStatement, *ast.UpdateStatement, *ast.DeleteStatement:
		return "READ_ONLY_MODE_VIOLATION"
	case *ast.SelectStatement:
		if !stmt.Select.IsValid() {
			return "UNSUPPORTED_OPERATION"
		}
		if _, err := ast.Walk(ast.VisitFunc(aliases.visit), stmt); err != nil {
			if errors.Is(err, errFunction) {
				return "DENIED_FUNCTION"
			}
			return "UNSUPPORTED_OPERATION"
		}
		return ""
	default:
		return "UNSUPPORTED_OPERATION"
	}
}

var (
	errFunction  = errors.New("function not allowed")
	errOperation = errors.New("unsupported expression")
)

// Track direct renames conservatively. This is not general SQL lineage.
type maskedAliases map[string]bool

func (a maskedAliases) visit(n ast.Node) (ast.Node, error) {
	switch node := n.(type) {
	case *ast.ResultColumn:
		if a != nil && node.Alias != nil {
			var origin *ast.Ident
			switch expr := node.Expr.(type) {
			case *ast.Ident:
				origin = expr
			case *ast.QualifiedRef:
				origin = expr.Column
			}
			if origin != nil && privateColumn.MatchString(origin.Name) {
				a[strings.ToLower(node.Alias.Name)] = true
			}
		}
	case *ast.BindExpr, *ast.QualifiedTableFunctionName:
		return nil, errOperation
	case *ast.Call:
		switch strings.ToLower(node.Name.Name) {
		case "abs", "avg", "coalesce", "count", "date", "datetime", "dense_rank", "group_concat",
			"hex", "ifnull", "instr", "julianday", "lag", "lead", "length", "lower", "ltrim", "max", "min",
			"nullif", "rank", "replace", "round", "row_number", "rtrim", "strftime", "substr", "substring",
			"sum", "time", "total", "trim", "typeof", "unixepoch", "upper", "zeroblob":
		default:
			return nil, errFunction
		}
	}
	return n, nil
}

// regressionSQL never copies token text. Only fixed lexer tokens and synthetic
// values may leave the process. Exclude failures that cannot be reconstructed.
func regressionSQL(query, code string) string {
	switch code {
	case "MULTI_STATEMENT_FORBIDDEN", "READ_ONLY_MODE_VIOLATION", "UNSUPPORTED_OPERATION", "DENIED_FUNCTION":
	default:
		return ""
	}
	scan := ast.NewScanner(strings.NewReader(query))
	var b strings.Builder
	for {
		_, tok, _ := scan.Scan()
		if tok == ast.EOF {
			break
		}
		switch tok {
		case ast.ILLEGAL:
			return ""
		case ast.COMMENT, ast.SPACE:
			continue
		case ast.IDENT, ast.QIDENT, ast.BIDENT:
			b.WriteString("x")
		case ast.STRING, ast.BLOB:
			b.WriteString("'x'")
		case ast.FLOAT, ast.INTEGER:
			b.WriteString("0")
		case ast.BIND:
			b.WriteString("?")
		default:
			b.WriteString(tok.String())
		}
		b.WriteByte(' ')
	}
	example := strings.TrimSpace(b.String())
	if len(example) > 4096 || violation(example, nil) != code {
		return ""
	}
	return example
}
