# go-xsd-validate

[![Go Reference](https://pkg.go.dev/badge/github.com/afansv/go-xsd-validate.svg)](https://pkg.go.dev/github.com/afansv/go-xsd-validate)

XML validator for XSD 1.0 and 1.1. Accepts file paths and `io.Reader` inputs. Requires Go 1.26+.

## Installation

```bash
go get github.com/afansv/go-xsd-validate@latest
```

## Usage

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

## Schema loading

XSD 1.0 uses the native Go engine. XSD 1.1 uses [xsd-schema](https://github.com/semyonc/xsd-schema) compiled to WASM and run via wazero (WASI). No external executable is required.

The root schema selects XSD 1.1 with either `version="1.1"` or `vc:minVersion="1.1"` (`http://www.w3.org/2007/XMLSchema-versioning`). The latter is compared as a decimal, so `1.10` also matches. Schemas without a version marker or with `version="1.0"` use the Go engine.

`xs:include` and `xs:import` paths are relative to the referencing XSD and must stay within the main schema's directory tree. Schemas loaded from a reader cannot load other files. The validator does not fetch remote schemas, resolve external entities or use schema hints in the XML.

Schemas are checked at load time and can be reused. The XSD 1.1 engine keeps schema files in memory and recompiles them in an isolated guest on each validation. XML input is read into memory. Readers remain the caller's responsibility.

## Validation results

XML syntax errors and schema violations return an invalid `ValidateResult` with `Problems` and a nil error. Schema-loading failures, read errors and detected validation limits return an error instead of a validation verdict.

Each problem contains a message, the XML filename (empty for readers) and a line number when available. XSD 1.1 does not provide separate line numbers. Validation reports up to 200 problems, or just the first if `stopOnFirstErr` is true.

## Limitations

- XSD 1.0 supports UTF-8, US-ASCII and ISO-8859-1. Use UTF-8 for XSD 1.1 schemas and XML.
- The parser may accept duplicate namespace declarations and non-XML whitespace outside the root element. Both engines may also accept non-XML whitespace (e.g. U+00A0) in element-only content. XML whitespace is limited to space, tab, CR and LF.
- Syntax errors may include a line number only in the message, leaving `ResultProblem.Line` at `0`.
- The XSD 1.1 driver does not read DTD entity declarations. It rejects `xs:ENTITY` and `xs:ENTITIES` values even if the entities are declared in an internal DTD subset.
- Schema locations are literal paths, not decoded URI references. Identical XSD files in different directories may be deduplicated, causing some relative dependencies to be skipped.
- Unresolved locations reported by the loader are errors. A remote import may be silently ignored if another schema supplies its namespace.
- If the content-model work limit is reached after 200 diagnostics have been recorded, validation may return an invalid result rather than an error.
- XSD 1.1 has a 256 MiB guest-memory limit and a 30-second timeout.

## Rebuilding the WASM engine

Run `go generate ./...` with Docker configured to run Linux ARM64 containers. The build uses a pinned Rust image and the lockfile in `internal/xsd11` for byte-for-byte comparison in CI. Docker is not required to use the library.
