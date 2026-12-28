package web

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
)

var updateDocs = flag.Bool("update", false, "rewrite api.md and openapi.json")

// TestAPIDocs builds api.md and openapi.json from apiEndpoints and the Go
// types; run with -update after changing the API.
func TestAPIDocs(t *testing.T) {
	g := newDocGen(t)
	md, spec := g.markdown(), g.openAPI()
	if len(g.missing) > 0 {
		slices.Sort(g.missing)
		t.Errorf("fields without a description (add a Go comment or a fieldDocs entry):\n%s", strings.Join(slices.Compact(g.missing), "\n"))
	}
	for name, file := range map[string][]byte{"api.md": md, "openapi.json": spec} {
		if *updateDocs {
			if err := os.WriteFile(name, file, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		old, err := os.ReadFile(name)
		if err != nil || !bytes.Equal(old, file) {
			t.Errorf("%s is out of date; run go test ./internal/web -run TestAPIDocs -update", name)
		}
	}
}

// TestAPIRoutesDocumented checks every route in server.go against apiEndpoints.
func TestAPIRoutesDocumented(t *testing.T) {
	src, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	documented := map[string]bool{}
	for _, e := range apiEndpoints {
		key := e.Method + " " + e.Path
		if documented[key] {
			t.Errorf("%s documented twice", key)
		}
		documented[key] = true
	}
	registered := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?:api|HandleFunc)\("((?:GET|POST|PUT|DELETE) /api/[^"]*)"`).FindAllSubmatch(src, -1) {
		route := string(m[1])
		registered[route] = true
		if !documented[route] && !slices.Contains(internalRoutes, route) {
			t.Errorf("%s is not in apiEndpoints", route)
		}
	}
	for key := range documented {
		if !registered[key] {
			t.Errorf("%s is documented but not registered", key)
		}
	}
}

type docGen struct {
	t        *testing.T
	comments map[string]string // pkg.Type.Field and pkg.Type
	names    map[reflect.Type]string
	order    []reflect.Type
	missing  []string
}

func newDocGen(t *testing.T) *docGen {
	g := &docGen{t: t, comments: map[string]string{}, names: map[reflect.Type]string{}}
	g.readComments(filepath.Join("..", ".."))
	return g
}

// readComments collects struct and field comments from the module's Go files.
func (g *docGen) readComments(root string) {
	fset := token.NewFileSet()
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		pkg := f.Name.Name
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gd.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				st, ok := ts.Type.(*ast.StructType)
				if !ok {
					continue
				}
				doc := ts.Doc
				if doc == nil && len(gd.Specs) == 1 {
					doc = gd.Doc
				}
				if doc != nil {
					g.comments[pkg+"."+ts.Name.Name] = oneLine(doc.Text())
				}
				for _, fl := range st.Fields.List {
					c := fl.Doc
					if c == nil {
						c = fl.Comment
					}
					if c == nil {
						continue
					}
					for _, n := range fl.Names {
						g.comments[pkg+"."+ts.Name.Name+"."+n.Name] = oneLine(c.Text())
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		g.t.Fatal(err)
	}
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

type docField struct {
	Name     string
	Type     reflect.Type
	Desc     string
	Optional bool
}

var timeType = reflect.TypeFor[time.Time]()

// fields lists a struct's JSON fields, flattening embedded structs.
func (g *docGen) fields(t reflect.Type) []docField {
	var out []docField
	pkg := pkgName(t)
	for i := range t.NumField() {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		if tag == "-" || (!f.IsExported() && !f.Anonymous) {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		if f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct {
			out = append(out, g.fields(f.Type)...)
			continue
		}
		if name == "" {
			name = f.Name
		}
		key := pkg + "." + t.Name() + "." + f.Name
		if slices.Contains(hiddenFields, key) {
			continue
		}
		desc := fieldDocs[key]
		if desc == "" {
			desc = g.comments[key]
		}
		if desc == "" {
			g.missing = append(g.missing, key)
		}
		ft := f.Type
		if o, ok := fieldTypes[key]; ok {
			ft = o
		}
		out = append(out, docField{Name: name, Type: ft, Desc: desc,
			Optional: strings.Contains(opts, "omitempty") || strings.Contains(opts, "omitzero") || ft.Kind() == reflect.Pointer})
	}
	return out
}

func pkgName(t reflect.Type) string {
	return filepath.Base(t.PkgPath())
}

// isObject reports whether t gets its own entry in the type list.
func isObject(t reflect.Type) bool {
	return t.Kind() == reflect.Struct && t != timeType
}

// name returns a type's name in the docs, registering it on first use.
func (g *docGen) name(t reflect.Type) string {
	if n, ok := g.names[t]; ok {
		return n
	}
	n := docNames[pkgName(t)+"."+t.Name()]
	if n == "" {
		r := []rune(t.Name())
		r[0] = unicode.ToUpper(r[0])
		n = string(r)
	}
	for other, on := range g.names {
		if on == n {
			g.t.Fatalf("types %v and %v are both named %s in the docs", t, other, n)
		}
	}
	g.names[t] = n
	g.order = append(g.order, t)
	for _, f := range g.fields(t) {
		g.typeText(f.Type)
	}
	return n
}

// typeText describes a type for a markdown table cell.
func (g *docGen) typeText(t reflect.Type) string {
	switch {
	case t == timeType:
		return "string (time)"
	case t.Kind() == reflect.Pointer:
		return g.typeText(t.Elem())
	case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8:
		return "string (base64)"
	case t.Kind() == reflect.Slice:
		return "array of " + g.typeText(t.Elem())
	case t.Kind() == reflect.Map:
		return "object of " + g.typeText(t.Elem())
	case isObject(t):
		n := g.name(t)
		return fmt.Sprintf("[%s](#%s)", n, strings.ToLower(n))
	case t.Kind() == reflect.Interface:
		return "any"
	case t.Kind() == reflect.Bool:
		return "boolean"
	case t.Kind() == reflect.String:
		return "string"
	case t.Kind() == reflect.Float32 || t.Kind() == reflect.Float64:
		return "number"
	default:
		return "integer"
	}
}

// mdPath writes path parameters as :name; the docs site drops {…} from
// heading ids.
func mdPath(p string) string {
	return regexp.MustCompile(`\{(\w+)\}`).ReplaceAllString(p, ":$1")
}

// anchor is the heading id goldmark and the docs site give a heading.
func anchor(heading string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(heading) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteRune('-')
		}
	}
	return b.String()
}

func cell(s string) string {
	return strings.ReplaceAll(s, "|", `\|`)
}

func (g *docGen) table(b *strings.Builder, fs []docField, required []string) {
	b.WriteString("| Field | Type | Description |\n| --- | --- | --- |\n")
	for _, f := range fs {
		desc := f.Desc
		if slices.Contains(required, f.Name) {
			desc = "**Required.** " + desc
		}
		fmt.Fprintf(b, "| `%s` | %s | %s |\n", f.Name, g.typeText(f.Type), cell(desc))
	}
}

func (e apiEndpoint) requestFields(g *docGen) []docField {
	fs := g.fields(e.Request)
	if len(e.Fields) == 0 {
		return fs
	}
	var out []docField
	for _, name := range e.Fields {
		i := slices.IndexFunc(fs, func(f docField) bool { return f.Name == name })
		if i < 0 {
			g.t.Fatalf("%s %s: no field %s", e.Method, e.Path, name)
		}
		f := fs[i]
		if d, ok := e.Docs[name]; ok {
			f.Desc = d
		}
		out = append(out, f)
	}
	return out
}

// body documents a request or response type: its fields when it is an
// object, otherwise its type.
func (g *docGen) body(b *strings.Builder, t reflect.Type) {
	if isObject(t) {
		g.table(b, g.fields(t), nil)
		return
	}
	fmt.Fprintf(b, "%s\n", strings.ToUpper(g.typeText(t)[:1])+g.typeText(t)[1:])
}

func (g *docGen) markdown() []byte {
	intro, err := os.ReadFile("api-intro.md")
	if err != nil {
		g.t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("<!-- Generated by TestAPIDocs from api-intro.md, apispec.go and the Go types. Do not edit. -->\n\n")
	b.Write(intro)
	b.WriteString("\n## Endpoints\n\n| Endpoint | |\n| --- | --- |\n")
	for _, tag := range apiTags {
		for _, e := range apiEndpoints {
			if e.Tag == tag.Name {
				fmt.Fprintf(&b, "| [`%s %s`](#%s) | %s |\n", e.Method, mdPath(e.Path), anchor(e.Method+" "+mdPath(e.Path)), cell(e.Summary))
			}
		}
	}
	for _, tag := range apiTags {
		fmt.Fprintf(&b, "\n## %s\n\n%s\n", tag.Name, tag.Description)
		for _, e := range apiEndpoints {
			if e.Tag != tag.Name {
				continue
			}
			fmt.Fprintf(&b, "\n### %s %s\n\n%s", e.Method, mdPath(e.Path), e.Summary)
			if e.Notes != "" {
				b.WriteString(" " + e.Notes)
			}
			b.WriteString("\n")
			if e.Open {
				b.WriteString("\nNo token needed.\n")
			}
			if len(e.Query) > 0 {
				b.WriteString("\n| Query | Description |\n| --- | --- |\n")
				for _, q := range e.Query {
					fmt.Fprintf(&b, "| `%s` | %s |\n", q[0], cell(q[1]))
				}
			}
			if e.Request != nil {
				b.WriteString("\n**Request**\n\n")
				if isObject(e.Request) {
					g.table(&b, e.requestFields(g), e.Required)
				} else {
					g.body(&b, e.Request)
				}
				if e.Example != "" {
					var ex bytes.Buffer
					if err := json.Indent(&ex, []byte(e.Example), "", "  "); err != nil {
						g.t.Fatalf("%s %s example: %v", e.Method, e.Path, err)
					}
					fmt.Fprintf(&b, "\n```json\n%s\n```\n", ex.String())
				}
			}
			b.WriteString("\n**Response**\n\n")
			switch {
			case e.Response == stateType:
				fmt.Fprintf(&b, "%s See %s.\n", e.ResponseNote, g.typeText(stateType))
			case e.Response == okType:
				b.WriteString("`{\"ok\": true}`\n")
			case e.Response != nil:
				if e.ResponseNote != "" {
					b.WriteString(e.ResponseNote + "\n\n")
				}
				g.body(&b, e.Response)
			default:
				b.WriteString(e.ResponseNote + "\n")
			}
		}
	}
	b.WriteString("\n## Types\n\nObjects used in the requests and responses above.\n")
	for i := 0; i < len(g.order); i++ {
		t := g.order[i]
		fmt.Fprintf(&b, "\n### %s\n\n", g.names[t])
		if d := g.comments[pkgName(t)+"."+t.Name()]; d != "" {
			b.WriteString(d + "\n\n")
		}
		g.table(&b, g.fields(t), nil)
	}
	return []byte(b.String())
}

// schema returns an OpenAPI schema for t.
func (g *docGen) schema(t reflect.Type) map[string]any {
	switch {
	case t == timeType:
		return map[string]any{"type": "string", "format": "date-time"}
	case t.Kind() == reflect.Pointer:
		return g.schema(t.Elem())
	case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8:
		return map[string]any{"type": "string", "format": "byte"}
	case t.Kind() == reflect.Slice:
		return map[string]any{"type": "array", "items": g.schema(t.Elem())}
	case t.Kind() == reflect.Map:
		return map[string]any{"type": "object", "additionalProperties": g.schema(t.Elem())}
	case isObject(t):
		return map[string]any{"$ref": "#/components/schemas/" + g.name(t)}
	case t.Kind() == reflect.Interface:
		return map[string]any{}
	case t.Kind() == reflect.Bool:
		return map[string]any{"type": "boolean"}
	case t.Kind() == reflect.String:
		return map[string]any{"type": "string"}
	case t.Kind() == reflect.Float32 || t.Kind() == reflect.Float64:
		return map[string]any{"type": "number"}
	default:
		return map[string]any{"type": "integer"}
	}
}

func (g *docGen) objectSchema(fs []docField, required []string) map[string]any {
	props := map[string]any{}
	for _, f := range fs {
		s := g.schema(f.Type)
		if f.Desc != "" {
			if _, ref := s["$ref"]; ref {
				s = map[string]any{"allOf": []any{s}, "description": f.Desc}
			} else {
				s["description"] = f.Desc
			}
		}
		props[f.Name] = s
	}
	out := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func (g *docGen) openAPI() []byte {
	paths := map[string]map[string]any{}
	for _, e := range apiEndpoints {
		op := map[string]any{"summary": e.Summary, "tags": []string{e.Tag}}
		if e.Notes != "" {
			op["description"] = e.Notes
		}
		if e.Open {
			op["security"] = []any{}
		}
		var params []any
		for _, m := range regexp.MustCompile(`\{(\w+)\}`).FindAllStringSubmatch(e.Path, -1) {
			params = append(params, map[string]any{"name": m[1], "in": "path", "required": true, "schema": map[string]any{"type": "string"}})
		}
		for _, q := range e.Query {
			params = append(params, map[string]any{"name": q[0], "in": "query", "description": q[1], "schema": map[string]any{"type": "string"}})
		}
		if params != nil {
			op["parameters"] = params
		}
		if e.Request != nil {
			var s map[string]any
			if isObject(e.Request) {
				s = g.objectSchema(e.requestFields(g), e.Required)
			} else {
				s = g.schema(e.Request)
			}
			content := map[string]any{"schema": s}
			if e.Example != "" {
				var ex any
				if err := json.Unmarshal([]byte(e.Example), &ex); err != nil {
					g.t.Fatalf("%s %s example: %v", e.Method, e.Path, err)
				}
				content["example"] = ex
			}
			op["requestBody"] = map[string]any{"required": true, "content": map[string]any{"application/json": content}}
		}
		resp := map[string]any{"description": cmpOr(e.ResponseNote, "OK")}
		switch {
		case e.Response != nil:
			resp["content"] = map[string]any{"application/json": map[string]any{"schema": g.schema(e.Response)}}
		case e.ContentType != "":
			resp["content"] = map[string]any{e.ContentType: map[string]any{}}
		}
		op["responses"] = map[string]any{
			"200":     resp,
			"default": map[string]any{"description": "Error", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/Error"}}}},
		}
		path := e.Path
		if paths[path] == nil {
			paths[path] = map[string]any{}
		}
		paths[path][strings.ToLower(e.Method)] = op
	}
	schemas := map[string]any{"Error": map[string]any{"type": "object", "properties": map[string]any{"error": map[string]any{"type": "string"}}}}
	for i := 0; i < len(g.order); i++ {
		t := g.order[i]
		s := g.objectSchema(g.fields(t), nil)
		if d := g.comments[pkgName(t)+"."+t.Name()]; d != "" {
			s["description"] = d
		}
		schemas[g.names[t]] = s
	}
	var tags []any
	for _, tg := range apiTags {
		tags = append(tags, map[string]any{"name": tg.Name, "description": tg.Description})
	}
	doc := map[string]any{
		"openapi": "3.0.3",
		"info":    map[string]any{"title": "pikiosk REST API", "version": "1"},
		"servers": []any{map[string]any{"url": "/"}},
		"tags":    tags,
		"paths":   paths,
		"components": map[string]any{
			"schemas":         schemas,
			"securitySchemes": map[string]any{"token": map[string]any{"type": "http", "scheme": "bearer"}},
		},
		"security": []any{map[string]any{"token": []any{}}},
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		g.t.Fatal(err)
	}
	return append(out, '\n')
}
