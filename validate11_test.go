package xsdvalidate

import (
	"os"
	"strings"
	"testing"
)

func TestXSD11WildcardPriority(t *testing.T) {
	const source = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" version="1.1"
    targetNamespace="urn:bill" elementFormDefault="qualified">
  <xs:element name="bill"><xs:complexType><xs:sequence>
    <xs:element name="number" type="xs:int"/>
    <xs:element name="display" type="xs:int" minOccurs="0"/>
    <xs:any minOccurs="0" maxOccurs="unbounded" processContents="skip"/>
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`
	s, err := NewSchemaFromReader(strings.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body  string
		valid bool
	}{
		{`<number>1</number>`, true},
		{`<number>1</number><display>2</display><future/>`, true},
		{`<number>1</number><future/>`, true},
		{`<number>1</number><display>no number</display>`, false},
		{`<display>2</display>`, false},
		{`<number>1</number><future>`, false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			got, err := ValidateFromReader(s, strings.NewReader(`<bill xmlns="urn:bill">`+tc.body+`</bill>`), false)
			if err != nil || got.Valid != tc.valid || (!got.Valid && len(got.Problems) == 0) {
				t.Fatalf("valid: %v, diagnostics: %v, error: %v", got.Valid, got.Problems, err)
			}
		})
	}
	if _, err := NewSchemaFromReader(strings.NewReader(strings.Replace(source, `version="1.1"`, `version="1.0"`, 1))); err == nil {
		t.Fatal("XSD 1.0 accepted the ambiguous content model")
	}
}

func TestXSD11FileAssertions(t *testing.T) {
	dir := t.TempDir()
	main := writeTestFile(t, dir, "schema.xsd", `<?xml version="1.1"?>
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"
    xmlns:vc="http://www.w3.org/2007/XMLSchema-versioning" vc:minVersion="1.10">
  <xs:include schemaLocation="parts/range.xsd"/>
</xs:schema>`)
	included := writeTestFile(t, dir, "parts/range.xsd", `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="range"><xs:complexType>
    <xs:attribute name="min" type="xs:int" use="required"/>
    <xs:attribute name="max" type="xs:int" use="required"/>
    <xs:assert test="@min le @max"/>
  </xs:complexType></xs:element>
</xs:schema>`)
	s, err := NewSchemaFromFilename(main)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(included); err != nil {
		t.Fatal(err)
	}
	result, err := ValidateFromReader(s, strings.NewReader(`<range min="1" max="2"/>`), false)
	requireValid(t, result, err)
	result, err = ValidateFromReader(s, strings.NewReader(`<range min="2" max="1"/>`), true)
	requireProblems(t, result, err, 1)
	if _, err := NewSchemaFromFilename(main); err == nil {
		t.Fatal("a new load accepted the missing include")
	}
}

func TestXSD11ReaderRouting(t *testing.T) {
	const source = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"
    xmlns:vc="http://www.w3.org/2007/XMLSchema-versioning" vc:minVersion=" +01.100 ">
  <xs:element name="root"><xs:complexType><xs:assert test="false()"/></xs:complexType></xs:element>
</xs:schema>`
	s, err := NewSchemaFromReader(strings.NewReader("\xef\xbb\xbf" + `<?xml version = '1.1'?><?xml-stylesheet href="style.xsl"?>` + source))
	if err != nil {
		t.Fatal(err)
	}
	got, err := ValidateFromReader(s, strings.NewReader(`<root/>`), false)
	requireProblems(t, got, err, 1)
}

func TestXSD11ReaderRejectsIncludes(t *testing.T) {
	for _, loc := range []string{"missing.xsd", "schema.xsd", "./schema.xsd", "/schema/schema.xsd", "file:///schema/schema.xsd"} {
		t.Run(loc, func(t *testing.T) {
			source := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" version="1.1">
  <xs:include schemaLocation="` + loc + `"/>
</xs:schema>`
			if s, err := NewSchemaFromReader(strings.NewReader(source)); s != nil || err == nil || !strings.Contains(err.Error(), loc) {
				t.Fatalf("schema = %v, error = %v; want unresolved include %q", s, err, loc)
			}
		})
	}
}

func TestXSD11RequiresDeclaredEntities(t *testing.T) {
	for _, typ := range []string{"ENTITY", "ENTITIES"} {
		t.Run(typ, func(t *testing.T) {
			source := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" version="1.1">
  <xs:element name="root" type="xs:` + typ + `"/>
</xs:schema>`
			s, err := NewSchemaFromReader(strings.NewReader(source))
			if err != nil {
				t.Fatal(err)
			}
			for _, prolog := range []string{"", `<!DOCTYPE root [<!NOTATION png SYSTEM "image/png"><!ENTITY photo SYSTEM "sample.png" NDATA png>]>`} {
				got, err := ValidateFromReader(s, strings.NewReader(prolog+`<root>photo</root>`), false)
				requireProblems(t, got, err, 1)
				if !strings.Contains(got.Problems[0].Issue, "not declared as an unparsed entity") {
					t.Fatal(got.Problems[0])
				}
			}
		})
	}
}
