package xsdvalidate

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"sync"
	"testing/fstest"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

//go:embed internal/xsd11/xsd11.wasm
var xsd11Wasm []byte

//go:generate cargo build --locked --manifest-path internal/xsd11/Cargo.toml --release --target wasm32-wasip1 --target-dir internal/xsd11/target
//go:generate cp internal/xsd11/target/wasm32-wasip1/release/xsd11.wasm internal/xsd11/xsd11.wasm

func schemaUses11(r io.Reader) bool {
	d := xml.NewDecoder(r)
	// Only read the ASCII schema header; the backend handles the document itself.
	d.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil }
	for {
		tok, err := d.Token()
		if err != nil {
			return false
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if start.Name.Space == "http://www.w3.org/2001/XMLSchema" && start.Name.Local == "schema" {
			for _, a := range start.Attr {
				if strings.TrimSpace(a.Value) == "1.1" && (a.Name == (xml.Name{Local: "version"}) ||
					a.Name == (xml.Name{Space: "http://www.w3.org/2007/XMLSchema-versioning", Local: "minVersion"})) {
					return true
				}
			}
		}
		return false
	}
}

type wasmEngine struct {
	runtime wazero.Runtime
	module  wazero.CompiledModule
}

var xsd11Engine = sync.OnceValues(func() (wasmEngine, error) {
	ctx := context.Background()
	r := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
		WithMemoryLimitPages(4096).WithCloseOnContextDone(true))
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, r); err != nil {
		r.Close(ctx)
		return wasmEngine{}, err
	}
	module, err := r.CompileModule(ctx, xsd11Wasm)
	if err != nil {
		r.Close(ctx)
		return wasmEngine{}, err
	}
	return wasmEngine{runtime: r, module: module}, nil
})

type wasmSchema struct {
	name  string
	files fstest.MapFS
}

// Record only files the engine actually opens, so a Schema can be reused after
// the source directory has been removed and no unrelated files are retained.
type schemaSnapshot struct {
	fs.FS
	files fstest.MapFS
}

func (s schemaSnapshot) Open(name string) (fs.File, error) {
	if s.files[name] != nil {
		return s.files.Open(name)
	}
	f, err := s.FS.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && info.IsDir() {
		return f, nil
	}
	defer f.Close()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fs.ErrInvalid
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	s.files[name] = &fstest.MapFile{Data: data}
	return s.files.Open(name)
}

func loadSchema11(fsys fs.FS, name string) (*Schema, error) {
	files := fstest.MapFS{}
	if _, err := runXSD11(schemaSnapshot{FS: fsys, files: files}, name, "compile", nil); err != nil {
		return nil, err
	}
	return &Schema{wasm: &wasmSchema{name: name, files: files}}, nil
}

func runXSD11(fsys fs.FS, name, mode string, doc []byte) ([]byte, error) {
	engine, err := xsd11Engine()
	if err != nil {
		return nil, fmt.Errorf("initialize XSD 1.1 engine: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var out, diagnostics bytes.Buffer
	// ponytail: instantiate per call to isolate guest state; cache compiled schemas inside reusable guests if recompiling becomes a bottleneck.
	guest, err := engine.runtime.InstantiateModule(ctx, engine.module, wazero.NewModuleConfig().
		WithName("").WithArgs("xsd11", mode, "/schema/"+name).
		WithFSConfig(wazero.NewFSConfig().WithFSMount(fsys, "/schema")).
		WithStdin(bytes.NewReader(doc)).WithStdout(&out).WithStderr(&diagnostics).
		WithRandSource(rand.Reader).WithSysWalltime())
	if err != nil {
		return nil, fmt.Errorf("XSD 1.1 %s: %w (%s)", mode, err, strings.TrimSpace(diagnostics.String()))
	}
	defer guest.Close(ctx)
	return out.Bytes(), nil
}

func (s *wasmSchema) validate(doc []byte, filename string, first bool) (ValidateResult, error) {
	out, err := runXSD11(s.files, s.name, "validate", doc)
	if err != nil {
		return ValidateResult{}, err
	}
	var messages []string
	if err := json.Unmarshal(out, &messages); err != nil {
		return ValidateResult{}, fmt.Errorf("decode XSD 1.1 diagnostics: %w", err)
	}
	if len(messages) == 0 {
		return ValidateResult{Valid: true}, nil
	}
	if first {
		messages = messages[:1]
	}
	problems := make([]ResultProblem, len(messages))
	for i, message := range messages {
		problems[i] = ResultProblem{Filename: filename, Issue: message}
	}
	return ValidateResult{Problems: problems}, nil
}
