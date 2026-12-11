package ridl

import (
	"fmt"
	"path"
	"path/filepath"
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
// Errors name the files involved, relative to the root schema's folder.

// forkState is shared by a root parser and all of its import parsers.
type forkState struct {
	// rootDir is the folder of the root schema file.
	rootDir string
	// implicitInt marks integer enums with at least one implicit value.
	implicitInt map[*schema.Type]bool
	// enumFile is the file that first declared each enum.
	enumFile map[*schema.Type]string
	// fieldFile is the file that declared each enum value.
	fieldFile map[*schema.TypeField]string
}

func newForkState(rootPath string) *forkState {
	return &forkState{
		rootDir:     path.Dir(rootPath),
		implicitInt: map[*schema.Type]bool{},
		enumFile:    map[*schema.Type]string{},
		fieldFile:   map[*schema.TypeField]string{},
	}
}

// displayPath names file relative to the root schema's folder, e.g.
// stock.ridl or ../common/enums.ridl. Files are fs.FS paths.
func (f *forkState) displayPath(file string) string {
	if file == "" {
		return "another file"
	}
	rel, err := filepath.Rel(filepath.FromSlash(f.rootDir), filepath.FromSlash(file))
	if err != nil {
		return file
	}
	return filepath.ToSlash(rel)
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
		return p.fork.typeMismatchError(name, enumDef.Type.String(), p.fork.enumFile[enumDef], enumType.String(), p.path)
	}
	if !redeclared {
		enumDef.Type = &enumType
		p.fork.enumFile[enumDef] = p.path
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

		if err := p.fork.addEnumField(enumDef, field, p.path); err != nil {
			return err
		}
	}

	if !isString && redeclared && (implicit || p.fork.implicitInt[enumDef]) {
		return p.fork.explicitValuesError(name, p.fork.enumFile[enumDef], p.path)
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

	existingFile, importedFile := p.fork.enumFile[existing], p.fork.enumFile[imported]
	if existing.Type.String() != imported.Type.String() {
		return false, p.fork.typeMismatchError(imported.Name, existing.Type.String(), existingFile, imported.Type.String(), importedFile)
	}
	if existing.Type.String() != "string" && (p.fork.implicitInt[existing] || p.fork.implicitInt[imported]) {
		return false, p.fork.explicitValuesError(imported.Name, existingFile, importedFile)
	}

	for _, field := range imported.Fields {
		if err := p.fork.addEnumField(existing, field, p.fork.fieldFile[field]); err != nil {
			return false, err
		}
	}
	return true, nil
}

// addEnumField appends field, declared in file, to enumDef, skipping a value
// that another declaration already gave with the same value.
func (f *forkState) addEnumField(enumDef *schema.Type, field *schema.TypeField, file string) error {
	for _, existing := range enumDef.Fields {
		if existing.Name != field.Name {
			continue
		}
		if existing.Value != field.Value {
			return fmt.Errorf("enum %q: value %s is %q in %s but %q in %s",
				enumDef.Name, field.Name,
				existing.Value, f.displayPath(f.fieldFile[existing]),
				field.Value, f.displayPath(file))
		}
		return nil
	}
	enumDef.Fields = append(enumDef.Fields, field)
	f.fieldFile[field] = file
	return nil
}

func (f *forkState) typeMismatchError(name, firstType, firstFile, otherType, otherFile string) error {
	return fmt.Errorf("enum %q is %s in %s but %s in %s",
		name, firstType, f.displayPath(firstFile), otherType, f.displayPath(otherFile))
}

func (f *forkState) explicitValuesError(name, firstFile, otherFile string) error {
	where := fmt.Sprintf("declared in %s and %s", f.displayPath(firstFile), f.displayPath(otherFile))
	if firstFile == otherFile {
		where = fmt.Sprintf("declared more than once in %s", f.displayPath(firstFile))
	}
	return fmt.Errorf("enum %q is %s, so all of its values must be explicit (- Name = 1)", name, where)
}
