package query

import (
	"strings"

	"github.com/alecthomas/participle/v2"
	"github.com/alecthomas/participle/v2/lexer"
)

// AST Definitions for a grammar with proper operator precedence.

// Expression is a series of AndTerms separated by OR operators.
// E.g. "a & b | c"
type Expression struct {
	Or []*AndTerm `@@ ("|" @@)*`
}

// AndTerm is a series of Terms separated by AND operators (explicit or implicit).
// E.g. "a -b c"
type AndTerm struct {
	And []*Term `@@+`
}

// Term is a Factor that can be negated.
// E.g. "-tag" or "tag"
type Term struct {
	Not    bool    `@"-"?`
	Factor *Factor `@@`
}

// Factor is the base unit: a tag or a grouped sub-expression.
type Factor struct {
	Tag     *string     `@Tag | @QuotedString`
	SubExpr *Expression `| "(" @@ ")"`
	// Locations is a JSON list of location IDs. It is never parsed from text.
	Locations *string
}

// Parser

var (
	queryLexer = lexer.MustSimple([]lexer.SimpleRule{
		{Name: "QuotedString", Pattern: `"(\\.|[^"\\])*"`},
		// Tags may contain any printable ASCII character. Those that mean something
		// in a query, spaces and commas need QuotedString (for example
		// "@filename_contains:summer trip"). At the start of a tag, '-' and '!' mean
		// NOT. The search bar has the same pattern (frontend/src/lib/search/tokens.ts).
		{Name: "Tag", Pattern: `@[!#-%'*+\--9;-{}~]+(?::[!#-%'*+\--{}~]+)?|[#-%'+./0-9;-?A-{}~][!#-%'*+\--{}~]*`},
		{Name: "Operator", Pattern: `[|()&!-]`},
		{Name: "Whitespace", Pattern: `\s+`},
	})

	parser = participle.MustBuild[Expression](
		participle.Lexer(queryLexer),
		participle.Unquote("QuotedString"),
		participle.Elide("Whitespace"),
	)
)

var virtualTypeTags = map[string][]string{
	"img": {"jpg", "jpeg", "png", "gif", "webp", ".ico", "heic", "heif", "bmp", "tiff", "raw", "cr2", "nef", "arw", "orf"},
	"vid": {"mp4", "mov", "avi", "mkv", "webm", "flv", "wmv", "mpeg", "mpg"},
}

// expandVirtualTypeTag returns an OR-group of extensions for `type:img` and `type:vid`.
func expandVirtualTypeTag(word string) (string, bool) {
	name, isType := strings.CutPrefix(word, "type:")
	extensions, ok := virtualTypeTags[name]
	if !isType || !ok {
		return "", false
	}
	return "(ext:" + strings.Join(extensions, " | ext:") + ")", true
}

func isQuerySpace(expression string, index int) bool {
	return index >= 0 && index < len(expression) && strings.IndexByte(" \t\n\r\f\v", expression[index]) >= 0
}

// normalizeUnquotedSyntax rewrites '&', '!' and the words and, or, not to what the
// grammar knows. Inside a word they are part of a tag, as in "k-on!".
func normalizeUnquotedSyntax(expression string) string {
	var out strings.Builder
	for i := 0; i < len(expression); {
		switch char := expression[i]; {
		case char == '!':
			out.WriteByte('-')
			i++
			continue
		case char == '&':
			out.WriteByte(' ')
			i++
			continue
		case char == '-' || strings.IndexByte("()|", char) >= 0 || isQuerySpace(expression, i):
			out.WriteByte(char)
			i++
			continue
		}
		start := i
		for i < len(expression) && strings.IndexByte("()|&", expression[i]) < 0 && !isQuerySpace(expression, i) {
			i++
		}
		word := expression[start:i]
		before, after := isQuerySpace(expression, start-1), isQuerySpace(expression, i)
		if group, ok := expandVirtualTypeTag(word); ok {
			out.WriteString(group)
		} else if before && after && strings.EqualFold(word, "or") {
			out.WriteByte('|')
		} else if before && after && strings.EqualFold(word, "and") {
			// Two terms next to each other are combined with AND.
		} else if after && strings.EqualFold(word, "not") {
			out.WriteByte('-')
		} else {
			out.WriteString(word)
		}
	}
	return out.String()
}

// normalizeQuerySyntax applies user-friendly shorthand only outside quoted
// strings. Quoted tags are literals, so words such as "or" and characters such
// as '!' must reach the parser unchanged.
func normalizeQuerySyntax(expression string) string {
	var out strings.Builder
	segmentStart := 0
	inQuote := false

	for i := 0; i < len(expression); i++ {
		if expression[i] != '"' {
			continue
		}

		escaped := false
		for j := i - 1; j >= 0 && expression[j] == '\\'; j-- {
			escaped = !escaped
		}
		if escaped {
			continue
		}

		if !inQuote {
			out.WriteString(normalizeUnquotedSyntax(expression[segmentStart:i]))
			segmentStart = i
			inQuote = true
			continue
		}

		out.WriteString(expression[segmentStart : i+1])
		segmentStart = i + 1
		inQuote = false
	}

	if inQuote {
		// Preserve an unterminated quoted segment so the parser can report the
		// original syntax error rather than normalizing its literal contents.
		out.WriteString(expression[segmentStart:])
	} else {
		out.WriteString(normalizeUnquotedSyntax(expression[segmentStart:]))
	}
	return out.String()
}

// Parse takes a query expression string and returns the parsed AST.
func Parse(expression string) (*Expression, error) {
	return parser.ParseString("", normalizeQuerySyntax(expression))
}
