# go-xsd-validate

[![Go Reference](https://pkg.go.dev/badge/github.com/afansv/go-xsd-validate.svg)](https://pkg.go.dev/github.com/afansv/go-xsd-validate)

Validate XML against **XSD 1.0** from filenames or `io.Reader` values. Pure Go; requires Go 1.26+.

File-based schemas resolve `xs:include` and `xs:import` locations relative to the referencing XSD, within the directory tree of the main schema. Schemas loaded from a reader have no base directory and cannot load other files. Validation does not fetch remote schemas, load external entities, or select a schema from XML hints.

Schemas compile when loaded and can be reused for multiple documents. XML is read entirely into memory; the caller owns any readers.

XML syntax errors detected by the parser and XSD violations return an invalid `ValidateResult` with `Problems` and no outer error. Each problem reports the input XML filename (empty for readers), the line when available, and a message. Columns are always `0`. At most 200 problems are reported in validator order; `stopOnFirstErr` returns only the first without stopping validation early. Schema-loading failures, read errors, and detected validation limits return an outer error with no validation verdict.

### Limitations

- XML and XSD inputs support UTF-8, US-ASCII, and ISO-8859-1. Transcode UTF-16 to UTF-8 and update the XML declaration before passing it in.
- The parser can accept duplicate namespace declarations and Unicode whitespace outside the root element that XML does not allow. Syntax-error line numbers may appear only in the message; `ResultProblem.Line` is then `0`.
- Schema locations are treated as paths, not decoded URI references. Use literal relative paths for local files. Identical XSDs in different directories may be treated as one file, so their relative dependencies may not all be loaded.
- Unresolved locations reported by the loader are errors. An unfetched remote import may be ignored without a warning if another schema already supplies its namespace.
- A content-model work limit encountered after the engine has recorded 200 diagnostics may be omitted, leaving an invalid result instead of an outer error.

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
