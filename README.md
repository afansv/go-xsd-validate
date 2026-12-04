# go-xsd-validate

[![Go Reference](https://pkg.go.dev/badge/github.com/afansv/go-xsd-validate.svg)](https://pkg.go.dev/github.com/afansv/go-xsd-validate)

Validate XML against **XSD 1.0 and 1.1** from filenames or `io.Reader` values. Requires Go 1.26+.

The root schema selects the engine: `version="1.1"` or `vc:minVersion` equal to the decimal `1.1` (including `1.10`, in namespace `http://www.w3.org/2007/XMLSchema-versioning`) selects [xsd-schema](https://github.com/semyonc/xsd-schema) running in embedded WASI via wazero. Unmarked and `version="1.0"` schemas continue to use the native Go engine. Neither engine needs an external executable.

File-based schemas resolve `xs:include` and `xs:import` locations relative to the referencing XSD, within the directory tree of the main schema. Schemas loaded from a reader have no base directory and cannot load other files. Validation does not fetch remote schemas, load external entities, or select a schema from XML hints.

Schemas are checked when loaded and can be reused for multiple documents. The XSD 1.1 engine retains the schema files in memory and recompiles them inside an isolated guest for each validation. XML is read entirely into memory; the caller owns any readers.

XML syntax errors and XSD violations return an invalid `ValidateResult` with `Problems` and no outer error. Each problem reports the input XML filename (empty for readers), a message, and the line when available. Columns are always `0`; XSD 1.1 currently reports diagnostics without separate line numbers. At most 200 problems are reported; `stopOnFirstErr` returns only the first. Schema-loading failures, read errors, and detected validation limits return an outer error with no validation verdict.

### Limitations

- XSD 1.0 inputs support UTF-8, US-ASCII, and ISO-8859-1. For XSD 1.1, use UTF-8 for both XML and XSD.
- The parser can accept duplicate namespace declarations and Unicode whitespace outside the root element that XML does not allow. Syntax-error line numbers may appear only in the message; `ResultProblem.Line` is then `0`.
- Both engines can incorrectly accept Unicode whitespace such as U+00A0 (non-breaking space) in element-only content. Use only XML whitespace there: space, tab, carriage return, and line feed.
- The XSD 1.1 driver does not read DTD entity declarations. Values of type `xs:ENTITY` or `xs:ENTITIES` are therefore rejected as undeclared, even if an internal DTD subset declares the names.
- Schema locations are treated as paths, not decoded URI references. Use literal relative paths for local files. Identical XSDs in different directories may be treated as one file, so their relative dependencies may not all be loaded.
- Unresolved locations reported by the loader are errors. An unfetched remote import may be ignored without a warning if another schema already supplies its namespace.
- A content-model work limit encountered after the engine has recorded 200 diagnostics may be omitted, leaving an invalid result instead of an outer error.
- XSD 1.1 runs with a 256 MiB guest-memory limit and a 30-second timeout.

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

To rebuild the embedded engine, run `go generate ./...` with Docker capable of running Linux ARM64 containers. The build uses a pinned Rust image and the lockfile in `internal/xsd11` so CI can compare the generated WASM byte for byte. Docker is only needed to regenerate WASM, not to use the Go library.
