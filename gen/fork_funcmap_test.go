package gen

import (
	"strings"
	"testing"
	"text/template"

	"github.com/stretchr/testify/require"

	"github.com/webrpc/webrpc/schema"
)

// typeName is a template function carried by the pieter-lazzaro/webrpc fork.
func TestTypeNameFunc(t *testing.T) {
	s := &schema.WebRPCSchema{}
	var listOfBytes schema.VarType
	require.NoError(t, schema.ParseVarTypeExpr(s, "[]byte", &listOfBytes))
	var listOfLists schema.VarType
	require.NoError(t, schema.ParseVarTypeExpr(s, "[][]string", &listOfLists))

	tmpl := template.Must(template.New("t").Funcs(templateFuncMap(nil)).Parse(
		`{{ typeName (listElemType .Bytes) }} {{ typeName (listElemType .Lists) }} {{ typeName .Bytes }}`,
	))

	var out strings.Builder
	require.NoError(t, tmpl.Execute(&out, map[string]any{
		"Bytes": &listOfBytes,
		"Lists": &listOfLists,
	}))
	require.Equal(t, "byte []string []byte", out.String())
}
