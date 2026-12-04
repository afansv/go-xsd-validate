package xsdvalidate

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"testing/iotest"

	"github.com/cB-Sigma/xsd"
)

const intSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="n" type="xs:int" maxOccurs="unbounded"/>
      </xs:sequence>
    </xs:complexType>
  </xs:element>
</xs:schema>`

const validXML = `<root><n>7</n></root>`

func TestValidateFromReader(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	// Loading a schema tolerates leading whitespace before its declaration.
	schema, err := NewSchemaFromReader(strings.NewReader("\n" + `<?xml version="1.0"?>` + intSchema))
	if err != nil {
		t.Fatal(err)
	}
	got, err := ValidateFromReader(schema, strings.NewReader(validXML), false)
	requireValid(t, got, err)

	const invalidXML = "<root>\n<n>bad</n>\n<n>bad</n>\n</root>"
	got, err = ValidateFromReader(schema, strings.NewReader(invalidXML), false)
	requireProblems(t, got, err, 2)
	for i, p := range got.Problems {
		if p.Line != i+2 || p.Filename != "" || p.Col != 0 || !strings.Contains(p.Issue, "bad") {
			t.Errorf("problem %d: %+v, want diagnostic for bad value on line %d without filename or column", i, p, i+2)
		}
	}
	first, err := ValidateFromReader(schema, strings.NewReader(invalidXML), true)
	requireProblems(t, first, err, 1)
	if first.Problems[0] != got.Problems[0] {
		t.Errorf("first diagnostic = %+v, want %+v", first.Problems[0], got.Problems[0])
	}

	t.Run("diagnostic cap", func(t *testing.T) {
		doc := "<root>" + strings.Repeat("<n>bad</n>", 201) + "</root>"
		got, err := ValidateFromReader(schema, strings.NewReader(doc), false)
		requireProblems(t, got, err, 200)
	})

	for name, doc := range map[string]string{
		"unclosed":      "<root>",
		"empty":         "",
		"strict prolog": "\n" + `<?xml version="1.0"?>` + validXML,
	} {
		t.Run(name, func(t *testing.T) {
			got, err := ValidateFromReader(schema, strings.NewReader(doc), false)
			requireProblems(t, got, err, 1)
			if got.Problems[0].Issue == "" {
				t.Error("missing XML syntax diagnostic")
			}
		})
	}
}

func TestValidateByFilenames(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	main := writeTestFile(t, dir, "main.xsd", `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:include schemaLocation="parts/items.xsd"/>
</xs:schema>`)
	items := writeTestFile(t, dir, "parts/items.xsd", `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:types">
  <xs:import namespace="urn:types" schemaLocation="types.xsd"/>
  <xs:element name="root" type="t:Positive"/>
</xs:schema>`)
	types := writeTestFile(t, dir, "parts/types.xsd", `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:types">
  <xs:simpleType name="Positive">
    <xs:restriction base="xs:int"><xs:minInclusive value="1"/></xs:restriction>
  </xs:simpleType>
</xs:schema>`)
	const doc = `<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:noNamespaceSchemaLocation="missing.xsd">7</root>`
	xmlFile := writeTestFile(t, dir, "doc.xml", doc)
	got, err := ValidateByFilenames(xmlFile, main, false)
	requireValid(t, got, err)

	writeTestFile(t, dir, "doc.xml", `<root>0</root>`)
	xmlPath := dir + string(filepath.Separator) + "." + string(filepath.Separator) + "doc.xml"
	got, err = ValidateByFilenames(xmlPath, main, false)
	requireProblems(t, got, err, 1)
	if p := got.Problems[0]; p.Filename != xmlPath || p.Line != 1 || p.Col != 0 {
		t.Errorf("diagnostic = %+v, want original XML path %q, line 1, column 0", p, xmlPath)
	}

	schema, err := NewSchemaFromFilename(main)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{main, items, types} {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	got, err = ValidateFromReader(schema, strings.NewReader(doc), false)
	requireValid(t, got, err)
}

func TestSchemaFilenameSymlinkParent(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "main.xsd", `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	writeTestFile(t, dir, "real/main.xsd", intSchema)
	if err := os.Mkdir(filepath.Join(dir, "real", "child"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "alias")
	if err := os.Symlink(filepath.Join("real", "child"), link); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}
	sep := string(filepath.Separator)
	name := link + sep + ".." + sep + "main.xsd"
	schema, err := NewSchemaFromFilename(name)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ValidateFromReader(schema, strings.NewReader(validXML), false)
	requireValid(t, got, err)
}

func TestSchemaFileCompilesDetectedRoot(t *testing.T) {
	for _, version := range []string{"1.0", "1.1"} {
		t.Run(version, func(t *testing.T) {
			source := strings.Replace(intSchema, "<xs:schema ", `<xs:schema version="`+version+`" `, 1)
			files := changingRootFS{fstest.MapFS{"schema.xsd": {Data: []byte(source)}}}
			s, err := loadFileSchema(files, "schema.xsd")
			if err != nil {
				t.Fatal(err)
			}
			got, err := ValidateFromReader(s, strings.NewReader(validXML), false)
			requireValid(t, got, err)
		})
	}
}

type changingRootFS struct{ fsys fstest.MapFS }

func (f changingRootFS) Open(name string) (fs.File, error) {
	file, err := f.fsys.Open(name)
	if name == "schema.xsd" {
		f.fsys[name] = &fstest.MapFile{Data: []byte("<not-a-schema/>")}
	}
	return file, err
}

func TestValidateTransitiveImports(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := filepath.Join("testdata", "imports")
	schema := filepath.Join(dir, "order.xsd")
	validXML := filepath.Join(dir, "valid.xml")

	t.Run("valid order", func(t *testing.T) {
		got, err := ValidateByFilenames(validXML, schema, false)
		requireValid(t, got, err)
	})

	t.Run("violations of transitively imported type", func(t *testing.T) {
		path := filepath.Join(dir, "invalid-codes.xml")
		got, err := ValidateByFilenames(path, schema, false)
		requireProblems(t, got, err, 2)
		for i, value := range []string{"bad-code", "AB-12"} {
			p := got.Problems[i]
			if p.Filename != path || p.Line != i+3 || !strings.Contains(p.Issue, value) {
				t.Errorf("got %+v, want diagnostic for %q at %s:%d", p, value, path, i+3)
			}
		}
		first, err := ValidateByFilenames(path, schema, true)
		requireProblems(t, first, err, 1)
		if first.Problems[0] != got.Problems[0] {
			t.Errorf("first diagnostic = %+v, want %+v", first.Problems[0], got.Problems[0])
		}
	})

	t.Run("wrong namespace for imported element", func(t *testing.T) {
		got, err := ValidateByFilenames(filepath.Join(dir, "wrong-namespace.xml"), schema, false)
		if err != nil || got.Valid || len(got.Problems) == 0 {
			t.Fatalf("result = %+v, error = %v; want an XML diagnostic", got, err)
		}
	})

	t.Run("missing transitive import", func(t *testing.T) {
		copyDir := t.TempDir()
		if err := os.CopyFS(copyDir, os.DirFS(dir)); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(copyDir, "shared", "codes.xsd")); err != nil {
			t.Fatal(err)
		}
		got, err := ValidateByFilenames(validXML, filepath.Join(copyDir, "order.xsd"), false)
		requireIncomplete(t, got, err)
	})
}

func TestIncompleteSchema(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	broken := writeTestFile(t, dir, "broken.xsd", "<xs:schema")
	missing := filepath.Join(dir, "absent.xsd")
	const includesSibling = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:include schemaLocation="missing.xsd"/>
  <xs:element name="root" type="xs:int"/>
</xs:schema>`
	incomplete := writeTestFile(t, dir, "incomplete.xsd", includesSibling)
	for _, path := range []string{broken, missing, incomplete} {
		t.Run(filepath.Base(path), func(t *testing.T) {
			schema, err := NewSchemaFromFilename(path)
			if schema != nil || err == nil || !strings.Contains(err.Error(), strconv.Quote(path)) {
				t.Fatalf("schema = %v, error = %v; want no schema and error naming %q", schema, err, path)
			}
			if path == missing && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("missing schema error = %v, want os.ErrNotExist", err)
			}
		})
	}

	writeTestFile(t, dir, "missing.xsd", `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	t.Chdir(dir)
	for _, name := range []string{"missing.xsd", "schema.xsd", "reader:schema.xsd"} {
		doc := strings.Replace(includesSibling, "missing.xsd", name, 1)
		schema, err := NewSchemaFromReader(strings.NewReader(doc))
		if schema != nil || err == nil || !strings.Contains(err.Error(), name) {
			t.Fatalf("schema = %v, error = %v; want readable error naming unresolved include %q", schema, err, name)
		}
	}

	readErr := errors.New("reader failed")
	schema, err := NewSchemaFromReader(iotest.ErrReader(readErr))
	if schema != nil || !errors.Is(err, readErr) {
		t.Fatalf("reader schema = %v, error = %v; want no schema and %v", schema, err, readErr)
	}
}

func TestIncompleteValidation(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	schemaPath := writeTestFile(t, dir, "schema.xsd", intSchema)
	schema, err := NewSchemaFromFilename(schemaPath)
	if err != nil {
		t.Fatal(err)
	}

	got, err := ValidateByFilenames(filepath.Join(dir, "absent.xml"), schemaPath, false)
	requireIncomplete(t, got, err)
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing XML error = %v, want os.ErrNotExist", err)
	}

	readErr := errors.New("reader failed")
	got, err = ValidateFromReader(schema, iotest.ErrReader(readErr), false)
	requireIncomplete(t, got, err)
	if !errors.Is(err, readErr) {
		t.Errorf("XML reader error = %v, want %v", err, readErr)
	}

	for _, schema := range []*Schema{nil, {}} {
		got, err := ValidateFromReader(schema, strings.NewReader(validXML), false)
		requireIncomplete(t, got, err)
	}

	depth := xsd.DefaultMaxDepth + 1
	deep := strings.Repeat("<root>", depth) + strings.Repeat("</root>", depth)
	for _, stop := range []bool{false, true} {
		got, err := ValidateFromReader(schema, strings.NewReader(deep), stop)
		requireIncomplete(t, got, err)
	}
}

func writeTestFile(t *testing.T, dir, name, contents string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func requireValid(t *testing.T, got ValidateResult, err error) {
	t.Helper()
	if err != nil || !got.Valid || len(got.Problems) != 0 || got.Err() != nil {
		t.Fatalf("result = %+v, error = %v, result.Err() = %v; want valid document", got, err, got.Err())
	}
}

func requireProblems(t *testing.T, got ValidateResult, err error, count int) {
	t.Helper()
	if err != nil || got.Valid || len(got.Problems) != count || got.Err() == nil {
		t.Fatalf("result = %+v, error = %v, result.Err() = %v; want %d document problems", got, err, got.Err(), count)
	}
}

func requireIncomplete(t *testing.T, got ValidateResult, err error) {
	t.Helper()
	if err == nil || got.Valid || got.Problems != nil {
		t.Fatalf("result = %+v, error = %v; want zero result and non-nil error", got, err)
	}
}
