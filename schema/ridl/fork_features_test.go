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
	tests := map[string]string{
		"conflicting value": `
webrpc = v1
version = v0.1.0
name = bad

import
  - shared.ridl

enum DocType: string
  - Undefined = "undefined"
`,
		"different type": `
webrpc = v1
version = v0.1.0
name = bad

import
  - shared.ridl

enum DocType: uint32
  - Other = 1
`,
	}

	for name, src := range tests {
		t.Run(name, func(t *testing.T) {
			fsys := multiFileEnumFS(map[string]string{"proto/bad.ridl": src})
			fsys["proto/main.ridl"].Data = append(fsys["proto/main.ridl"].Data, []byte("\nimport\n  - bad.ridl\n")...)
			_, err := NewParser(fsys, "/", "proto/main.ridl").Parse()
			require.Error(t, err)
			assert.Contains(t, err.Error(), "DocType")
		})
	}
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
	assert.Contains(t, err.Error(), "explicit")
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
