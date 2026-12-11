package ridl

import (
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/webrpc/webrpc/schema"
)

// Tests for features carried by the pieter-lazzaro/webrpc fork on top of
// upstream: empty-string enum values, enums declared across several files and
// struct-level meta.

func enumValues(t *testing.T, typ *schema.Type) map[string]string {
	t.Helper()
	require.NotNil(t, typ)
	values := map[string]string{}
	for _, f := range typ.Fields {
		values[f.Name] = f.Value
	}
	return values
}

func countTypes(s *schema.WebRPCSchema, name string) int {
	n := 0
	for _, typ := range s.Types {
		if typ.Name == name {
			n++
		}
	}
	return n
}

func TestRIDLEnumEmptyStringValue(t *testing.T) {
	s, err := parseString(`
webrpc = v1
version = v0.1.0
name = test

enum DocType: string
  - Undefined = ""
  - Stock = "stock"
  - Implicit
`)
	require.NoError(t, err)

	assert.Equal(t, map[string]string{
		"Undefined": "",
		"Stock":     "stock",
		"Implicit":  "Implicit",
	}, enumValues(t, s.GetTypeByName("DocType")))
}

func TestRIDLEnumEmptyValueRequiresStringEnum(t *testing.T) {
	_, err := parseString(`
webrpc = v1
version = v0.1.0
name = test

enum Kind: uint32
  - Unknown = ""
`)
	require.Error(t, err)
}

func multiFileEnumFS(extra map[string]string) fstest.MapFS {
	fsys := fstest.MapFS{
		"proto/main.ridl": {Data: []byte(`
webrpc = v1
version = v0.1.0
name = main
basepath = /rpc

import
  - shared.ridl
  - stock.ridl
  - units.ridl

service Main
  - Ping(doc: DocType) => (unit: TradeUnit)
`)},
		"proto/shared.ridl": {Data: []byte(`
webrpc = v1
version = v0.1.0
name = shared

enum DocType: string
  - Undefined = ""
`)},
		"proto/stock.ridl": {Data: []byte(`
webrpc = v1
version = v0.1.0
name = stock

import
  - shared.ridl

enum DocType: string
  - Stock = "stock"

struct StockItem
  - doc: DocType
`)},
		"proto/units.ridl": {Data: []byte(`
webrpc = v1
version = v0.1.0
name = units

import
  - shared.ridl

enum DocType: string
  - TradeUnit = "tun"
  - Stock = "stock"

struct TradeUnit
  - doc: DocType
`)},
	}
	for name, src := range extra {
		fsys[name] = &fstest.MapFile{Data: []byte(src)}
	}
	return fsys
}

func TestRIDLEnumDeclaredAcrossFiles(t *testing.T) {
	s, err := NewParser(multiFileEnumFS(nil), "/", "proto/main.ridl").Parse()
	require.NoError(t, err)

	assert.Equal(t, 1, countTypes(s, "DocType"), "DocType must be declared once in the merged schema")

	docType := s.GetTypeByName("DocType")
	assert.Equal(t, map[string]string{
		"Undefined": "",
		"Stock":     "stock",
		"TradeUnit": "tun",
	}, enumValues(t, docType))

	// Declaration order: the first file to declare a value wins its position.
	var names []string
	for _, f := range docType.Fields {
		names = append(names, f.Name)
	}
	assert.Equal(t, []string{"Undefined", "Stock", "TradeUnit"}, names)
}

func TestRIDLEnumDeclaredAcrossFilesWithoutCommonImport(t *testing.T) {
	// a.ridl and b.ridl both declare Kind without importing each other.
	fsys := fstest.MapFS{
		"main.ridl": {Data: []byte(`
webrpc = v1
version = v0.1.0
name = main

import
  - a.ridl
  - b.ridl
`)},
		"a.ridl": {Data: []byte(`
webrpc = v1
version = v0.1.0
name = a

enum Kind: string
  - A = "a"
`)},
		"b.ridl": {Data: []byte(`
webrpc = v1
version = v0.1.0
name = b

enum Kind: string
  - B = "b"
`)},
	}

	s, err := NewParser(fsys, "/", "main.ridl").Parse()
	require.NoError(t, err)
	assert.Equal(t, 1, countTypes(s, "Kind"))
	assert.Equal(t, map[string]string{"A": "a", "B": "b"}, enumValues(t, s.GetTypeByName("Kind")))
}

func TestRIDLEnumDeclaredAcrossFilesConflicts(t *testing.T) {
	tests := map[string]struct {
		src     string
		wantErr string
	}{
		"conflicting value": {`
webrpc = v1
version = v0.1.0
name = bad

import
  - shared.ridl

enum DocType: string
  - Undefined = "undefined"
`, `enum "DocType": value Undefined is "" in shared.ridl but "undefined" in bad.ridl`},
		"different type": {`
webrpc = v1
version = v0.1.0
name = bad

import
  - shared.ridl

enum DocType: uint32
  - Other = 1
`, `enum "DocType" is string in shared.ridl but uint32 in bad.ridl`},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			fsys := multiFileEnumFS(map[string]string{"proto/bad.ridl": tc.src})
			fsys["proto/main.ridl"].Data = append(fsys["proto/main.ridl"].Data, []byte("\nimport\n  - bad.ridl\n")...)
			_, err := NewParser(fsys, "/", "proto/main.ridl").Parse()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestRIDLEnumMergedImportConflicts(t *testing.T) {
	// a.ridl and b.ridl declare Kind without importing each other, so the
	// conflict is found when main.ridl imports both.
	tests := map[string]struct {
		a, b    string
		wantErr string
	}{
		"conflicting value": {
			"enum Kind: string\n  - A = \"a\"\n",
			"enum Kind: string\n  - A = \"x\"\n",
			`enum "Kind": value A is "a" in a.ridl but "x" in b.ridl`,
		},
		"different type": {
			"enum Kind: string\n  - A = \"a\"\n",
			"enum Kind: uint32\n  - B = 1\n",
			`enum "Kind" is string in a.ridl but uint32 in b.ridl`,
		},
		"implicit int values": {
			"enum Kind: uint32\n  - A\n",
			"enum Kind: uint32\n  - B = 1\n",
			`enum "Kind" is declared in a.ridl and b.ridl, so all of its values must be explicit`,
		},
	}

	header := "webrpc = v1\nversion = v0.1.0\nname = x\n\n"
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			fsys := fstest.MapFS{
				"schema/main.ridl": {Data: []byte(header + "import\n  - a.ridl\n  - b.ridl\n")},
				"schema/a.ridl":    {Data: []byte(header + tc.a)},
				"schema/b.ridl":    {Data: []byte(header + tc.b)},
			}
			_, err := NewParser(fsys, "/", "schema/main.ridl").Parse()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestRIDLEnumConflictNamesFilesInSubfolders(t *testing.T) {
	// Files outside the root schema's folder are named relative to it.
	header := "webrpc = v1\nversion = v0.1.0\nname = x\n\n"
	fsys := fstest.MapFS{
		"api/main.ridl":         {Data: []byte(header + "import\n  - ../common/enums.ridl\n  - domain/stock.ridl\n")},
		"common/enums.ridl":     {Data: []byte(header + "enum DocType: string\n  - Stock = \"stock\"\n")},
		"api/domain/stock.ridl": {Data: []byte(header + "import\n  - ../../common/enums.ridl\n\nenum DocType: string\n  - Stock = \"stk\"\n")},
	}
	_, err := NewParser(fsys, "/", "api/main.ridl").Parse()
	require.Error(t, err)
	assert.Contains(t, err.Error(), `value Stock is "stock" in ../common/enums.ridl but "stk" in domain/stock.ridl`)
}

func TestRIDLEnumDeclaredAcrossFilesImplicitIntValues(t *testing.T) {
	// Implicit integer values depend on declaration order, so an int enum
	// declared in several files must give every value explicitly.
	fsys := fstest.MapFS{
		"main.ridl": {Data: []byte(`
webrpc = v1
version = v0.1.0
name = main

import
  - a.ridl

enum Kind: uint32
  - Second
`)},
		"a.ridl": {Data: []byte(`
webrpc = v1
version = v0.1.0
name = a

enum Kind: uint32
  - First
`)},
	}

	_, err := NewParser(fsys, "/", "main.ridl").Parse()
	require.Error(t, err)
	assert.Contains(t, err.Error(), `enum "Kind" is declared in a.ridl and main.ridl, so all of its values must be explicit`)
}

func TestRIDLEnumDeclaredAcrossFilesExplicitIntValues(t *testing.T) {
	fsys := fstest.MapFS{
		"main.ridl": {Data: []byte(`
webrpc = v1
version = v0.1.0
name = main

import
  - a.ridl

enum Kind: uint32
  - Second = 2
`)},
		"a.ridl": {Data: []byte(`
webrpc = v1
version = v0.1.0
name = a

enum Kind: uint32
  - First = 1
`)},
	}

	s, err := NewParser(fsys, "/", "main.ridl").Parse()
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"First": "1", "Second": "2"}, enumValues(t, s.GetTypeByName("Kind")))
}

func TestRIDLStructMeta(t *testing.T) {
	s, err := parseString(`
webrpc = v1
version = v0.1.0
name = test

struct User
  + ts.form = true
+ go.type.import=example.com/pkg
  # comment between meta and fields
  - id: uint64
    + go.field.name = ID
  - name: string

struct Empty
  + ts.form = false
`)
	require.NoError(t, err)

	user := s.GetTypeByName("User")
	require.NotNil(t, user)
	assert.Equal(t, []schema.TypeFieldMeta{
		{"ts.form": "true"},
		{"go.type.import": "example.com/pkg"},
	}, user.Meta)
	require.Len(t, user.Fields, 2)
	assert.Equal(t, []schema.TypeFieldMeta{{"go.field.name": "ID"}}, user.Fields[0].Meta)

	empty := s.GetTypeByName("Empty")
	require.NotNil(t, empty)
	assert.Equal(t, []schema.TypeFieldMeta{{"ts.form": "false"}}, empty.Meta)
	assert.Empty(t, empty.Fields)
}

func TestRIDLImportsDiamondServices(t *testing.T) {
	// main imports a and b, which both import shared: shared's service must
	// appear once. Upstream de-duplicates types and errors, not services.
	fsys := fstest.MapFS{
		"main.ridl": {Data: []byte(`
webrpc = v1
version = v0.1.0
name = main
basepath = /rpc

import
  - a.ridl
  - b.ridl
`)},
		"a.ridl": {Data: []byte(`
webrpc = v1
version = v0.1.0
name = a

import
  - shared.ridl
`)},
		"b.ridl": {Data: []byte(`
webrpc = v1
version = v0.1.0
name = b

import
  - shared.ridl
`)},
		"shared.ridl": {Data: []byte(`
webrpc = v1
version = v0.1.0
name = shared

service Shared
  - Ping()
`)},
	}

	s, err := NewParser(fsys, "/", "main.ridl").Parse()
	require.NoError(t, err)
	require.Len(t, s.Services, 1)
	assert.Equal(t, "Shared", s.Services[0].Name)
}
