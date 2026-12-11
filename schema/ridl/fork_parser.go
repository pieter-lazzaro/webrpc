package ridl

import "github.com/webrpc/webrpc/schema"

// Parser features carried by the pieter-lazzaro/webrpc fork.

// Fork feature: struct-level meta.
//
//	struct User
//	  + ts.form = true
//	  - id: uint64
//
// Meta lines between the struct declaration and its first field belong to the
// struct itself and end up in schema.Type.Meta.

func (mn *StructNode) Meta() []*DefinitionNode {
	return mn.meta
}

func parserStateStructMetaDefinition(mn *StructNode) parserState {
	return func(p *parser) parserState {
		// + <tag.name> = value
		_, err := p.match(tokenPlusSign, tokenWhitespace)
		if err != nil {
			return p.stateError(err)
		}

		left, err := p.expectMetadataKey()
		if err != nil {
			return p.stateError(err)
		}

		_, err = p.match(tokenWhitespace, tokenEqual, tokenWhitespace)
		if err != nil {
			return p.stateError(err)
		}

		right, err := p.expectMetadataValue()
		if err != nil {
			return p.stateError(err)
		}

		mn.meta = append(mn.meta, &DefinitionNode{
			leftNode:  newTokenNode(left),
			rightNode: newTokenNode(right),
		})

		return parserStateStructMeta(mn)
	}
}

// parserStateStructMeta reads the optional struct-level meta lines, then
// hands over to the upstream field parser.
func parserStateStructMeta(mn *StructNode) parserState {
	return func(p *parser) parserState {
		switch p.cursor().tt {
		case tokenNewLine, tokenWhitespace:
			p.next()
		case tokenHash:
			p.continueUntilEOL()
		case tokenPlusSign:
			return parserStateStructMetaDefinition(mn)
		default:
			return parserStateStructField(mn)
		}
		return parserStateStructMeta(mn)
	}
}

// emptyStringValue is the value of an empty quoted string, "", which upstream
// rejects. Empty-string enum values (- Undefined = "") rely on it.
func emptyStringValue(start *token) *token {
	return &token{
		tt:   tokenComposed,
		val:  "",
		line: start.line,
		col:  start.col,
	}
}

// structMeta converts the struct-level meta of line for schema.Type.Meta.
func structMeta(line *StructNode) []schema.TypeFieldMeta {
	var meta []schema.TypeFieldMeta
	for _, m := range line.Meta() {
		meta = append(meta, schema.TypeFieldMeta{
			m.Left().String(): m.Right().String(),
		})
	}
	return meta
}
