package ridl

import (
	"fmt"
	"strconv"

	"github.com/webrpc/webrpc/schema"
)

// Fork feature: one enum declared in several files.
//
//	# shared.ridl
//	enum DocType: string
//	  - Undefined = ""
//
//	# stock.ridl
//	import
//	  - shared.ridl
//	enum DocType: string
//	  - Stock = "stock"
//
// Every declaration of an enum adds its values to one schema.Type, so the
// final schema has a single DocType with the values of all files. A value
// declared twice must have the same value both times. Declarations must agree
// on the enum's type, and an integer enum declared more than once must give
// every value explicitly, as implicit values depend on declaration order.

// forkState is shared by a root parser and all of its import parsers.
type forkState struct {
	// implicitInt marks integer enums with at least one implicit value.
	implicitInt map[*schema.Type]bool
}

func newForkState() *forkState {
	return &forkState{implicitInt: map[*schema.Type]bool{}}
}

// declaredEnum returns the enum called name that an earlier declaration (in
// this file or an imported one) already added to s, if any.
func declaredEnum(s *schema.WebRPCSchema, name string) *schema.Type {
	t := s.GetTypeByName(name)
	if t == nil || t.Kind != schemaTypeKindEnum {
		return nil
	}
	return t
}

// addEnumDeclaration adds the values of one enum declaration to the enum's
// schema.Type, creating nothing: the type was pushed in the first pass or
// comes from an earlier declaration.
func (p *Parser) addEnumDeclaration(s *schema.WebRPCSchema, line *EnumNode) error {
	name := line.Name().String()
	enumDef := s.GetTypeByName(name)
	if enumDef == nil {
		return fmt.Errorf("unexpected error, could not find definition for: %v", name)
	}

	var enumType schema.VarType
	if err := schema.ParseVarTypeExpr(s, line.TypeName().String(), &enumType); err != nil {
		return fmt.Errorf("enum %q: %w", name, err)
	}

	redeclared := enumDef.Type != nil
	if redeclared && enumDef.Type.String() != enumType.String() {
		return fmt.Errorf("enum %q: declared as %s in %s, but as %s elsewhere", name, enumType.String(), p.path, enumDef.Type.String())
	}
	if !redeclared {
		enumDef.Type = &enumType
	}
	isString := enumType.String() == "string"

	implicit := false
	for i, def := range line.Values() {
		key := def.Left().String()

		var val string
		switch {
		case def.rightNode != nil:
			val = def.Right().String()
		case isString:
			// For string enums without an explicit value, use the
			// field name as the value.
			val = key
		default:
			val = strconv.Itoa(i)
			implicit = true
		}

		field := &schema.TypeField{
			Name: key,
			TypeExtra: schema.TypeExtra{
				Value: val,
			},
			Comments: parseComment(def.Comment()),
		}
		for _, meta := range def.Meta() {
			key, val := meta.Left().String(), meta.Right().String()
			field.Meta = append(field.Meta, schema.TypeFieldMeta{
				key: val,
			})
		}

		if err := addEnumField(enumDef, field); err != nil {
			return err
		}
	}

	if !isString && redeclared && (implicit || p.fork.implicitInt[enumDef]) {
		return explicitValuesError(name)
	}
	if implicit {
		p.fork.implicitInt[enumDef] = true
	}
	return nil
}

// mergeImportedEnum merges imported into the enum of the same name already in
// s, when two files declare that enum without one importing the other. It
// reports whether it merged, in which case imported must not be added to s.
func (p *Parser) mergeImportedEnum(s *schema.WebRPCSchema, imported *schema.Type) (bool, error) {
	if imported.Kind != schemaTypeKindEnum {
		return false, nil
	}
	existing := declaredEnum(s, imported.Name)
	if existing == nil || existing == imported {
		return false, nil
	}

	if existing.Type.String() != imported.Type.String() {
		return false, fmt.Errorf("enum %q: declared as %s and as %s", imported.Name, existing.Type.String(), imported.Type.String())
	}
	if existing.Type.String() != "string" && (p.fork.implicitInt[existing] || p.fork.implicitInt[imported]) {
		return false, explicitValuesError(imported.Name)
	}

	for _, field := range imported.Fields {
		if err := addEnumField(existing, field); err != nil {
			return false, err
		}
	}
	return true, nil
}

// addEnumField appends field to enumDef, skipping a value that another
// declaration already gave with the same value.
func addEnumField(enumDef *schema.Type, field *schema.TypeField) error {
	for _, f := range enumDef.Fields {
		if f.Name != field.Name {
			continue
		}
		if f.Value != field.Value {
			return fmt.Errorf("enum %q: value %s is declared as %q and as %q", enumDef.Name, field.Name, f.Value, field.Value)
		}
		return nil
	}
	enumDef.Fields = append(enumDef.Fields, field)
	return nil
}

func explicitValuesError(name string) error {
	return fmt.Errorf("enum %q is declared more than once, so all of its values must be explicit (- Name = 1)", name)
}
