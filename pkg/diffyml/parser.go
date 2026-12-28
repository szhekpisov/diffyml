// parser.go - YAML parsing wrapper.
//
// Wraps go.yaml.in/yaml/v3 to parse YAML content into per-document *yaml.Node trees.
// Handles multi-document YAML files (--- separators).
// Key types: ParseError (with line/column info).
package diffyml

import (
	"fmt"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// ParseError represents a YAML parsing error with location information.
type ParseError struct {
	Line    int    // Line number where error occurred (1-based)
	Column  int    // Column number where error occurred (1-based, or 0 when unavailable)
	Message string // Error message
	Err     error  // Underlying error
}

// Error implements the error interface.
func (e *ParseError) Error() string {
	if e.Line > 0 && e.Column > 0 {
		return fmt.Sprintf("yaml: line %d: column %d: %s", e.Line, e.Column, e.Message)
	}
	if e.Line > 0 {
		return fmt.Sprintf("yaml: line %d: %s", e.Line, e.Message)
	}
	return fmt.Sprintf("yaml: %s", e.Message)
}

// Unwrap returns the underlying error.
func (e *ParseError) Unwrap() error {
	return e.Err
}

// parseErrorLocation extracts the leading location emitted by yaml.v3. The
// decoder currently reports a line for syntax errors and may omit the column.
func parseErrorLocation(message string) (line, column int, detail string) {
	detail = strings.TrimPrefix(message, "yaml: ")
	if !strings.HasPrefix(detail, "line ") {
		return 0, 0, detail
	}

	location, remainder, found := strings.Cut(detail, ":")
	if !found {
		return 0, 0, detail
	}

	parsedLine, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(location, "line ")))
	if err != nil || parsedLine < 1 {
		return 0, 0, detail
	}

	remainder = strings.TrimSpace(remainder)
	if strings.HasPrefix(remainder, "column ") {
		columnLocation, columnDetail, columnFound := strings.Cut(remainder, ":")
		if columnFound {
			parsedColumn, columnErr := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(columnLocation, "column ")))
			if columnErr == nil && parsedColumn > 0 {
				return parsedLine, parsedColumn, strings.TrimSpace(columnDetail)
			}
		}
	}

	return parsedLine, 0, remainder
}

// wrapParseError wraps every yaml parsing error in a consistent public type
// and extracts location information when yaml.v3 provides it.
func wrapParseError(err error) error {
	if err == nil {
		return nil
	}

	line, column, message := parseErrorLocation(err.Error())
	return &ParseError{
		Line:    line,
		Column:  column,
		Message: message,
		Err:     err,
	}
}

// parse parses YAML content into per-document *yaml.Node trees, padding the
// slice with a single nil node when no documents were present so callers can
// always assume at least one slot. Source line/column info is retained on
// every node for downstream pipeline stages.
func parse(content []byte) ([]*yaml.Node, error) {
	nodes, err := parseNodes(content)
	if err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		nodes = append(nodes, nil)
	}
	return nodes, nil
}
