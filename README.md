# go-xsd-validate

[![Go Reference](https://pkg.go.dev/badge/github.com/afansv/go-xsd-validate.svg)](https://pkg.go.dev/github.com/afansv/go-xsd-validate)

Validate XML against **XSD 1.0** from filenames or `io.Reader` values. Pure Go; requires Go 1.26+.

File-based schemas resolve `xs:include` and `xs:import` locations relative to the referencing XSD, within the directory tree of the main schema. Schemas loaded from a reader have no base directory and cannot load other files. Unresolved locations are rejected. Validation does not fetch remote schemas, load external entities, or select a schema from XML hints.

Schemas compile when loaded and can be reused for multiple documents. XML is read entirely into memory; the caller owns any readers.

Malformed XML or an XSD violation returns an invalid `ValidateResult` with `Problems` and no outer error. Each problem reports the input XML filename (empty for readers), the line when available, and a message. Columns are always `0`. At most 200 problems are reported in validator order; `stopOnFirstErr` returns only the first without stopping validation early. Schema-loading failures, read errors, and validation limits return an outer error with no validation verdict.

### Installation

```bash
go get github.com/afansv/go-xsd-validate@latest
```

### Usage

```go
package main

import (
	"fmt"
	"log"
	"strings"

	"github.com/afansv/go-xsd-validate"
)

func main() {
	schema, err := xsdvalidate.NewSchemaFromFilename("schema.xsd")
	if err != nil {
		log.Fatal(err)
	}

	// Validate XML string
	xml := `<root><invalid/></root>`
	result, err := xsdvalidate.ValidateFromReader(schema, strings.NewReader(xml), false)
	if err != nil {
		log.Fatal(err)
	}

	if err := result.Err(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("Document is valid")
}
```