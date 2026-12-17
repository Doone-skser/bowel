package pack

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

// Schema is the JSON Schema of a pack file, for editors and agents, and
// for the gallery's CI. Check holds to it and checks more: see
// TestSchemaAgrees.
//
//go:embed schema.json
var Schema []byte

// CompileSchema compiles Schema, once.
var CompileSchema = sync.OnceValues(func() (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(Schema))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	if err := c.AddResource("schema.json", doc); err != nil {
		return nil, err
	}
	return c.Compile("schema.json")
})

var english = message.NewPrinter(language.English)

// SchemaFindings validates a pack file, YAML or JSON, against Schema: one
// error a failing field.
func SchemaFindings(data []byte) Findings {
	s, err := CompileSchema()
	if err != nil {
		return Findings{{Msg: "the schema: " + err.Error()}}
	}
	raw, err := decode(data)
	if err != nil {
		return Findings{{Msg: err.Error()}}
	}
	// What YAML decodes to, as JSON reads it.
	b, err := json.Marshal(raw)
	if err != nil {
		return Findings{{Msg: err.Error()}}
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		return Findings{{Msg: err.Error()}}
	}
	err = s.Validate(doc)
	if err == nil {
		return nil
	}
	var ve *jsonschema.ValidationError
	if !errors.As(err, &ve) {
		return Findings{{Msg: err.Error()}}
	}
	byPath := map[string][]string{}
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) == 0 {
			p := schemaPath(e.InstanceLocation)
			if msg := e.ErrorKind.LocalizedString(english); !slices.Contains(byPath[p], msg) {
				byPath[p] = append(byPath[p], msg)
			}
			return
		}
		for _, c := range e.Causes {
			walk(c)
		}
	}
	walk(ve)
	paths := make([]string, 0, len(byPath))
	for p := range byPath {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var out Findings
	for _, p := range paths {
		out = append(out, Finding{Path: p, Msg: strings.Join(byPath[p], "; or ")})
	}
	return out
}

// schemaPath writes an instance location as Finding.Path does:
// services[2].apps.
func schemaPath(loc []string) string {
	var b strings.Builder
	for _, s := range loc {
		if s != "" && strings.Trim(s, "0123456789") == "" {
			b.WriteString("[" + s + "]")
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('.')
		}
		b.WriteString(s)
	}
	return b.String()
}
