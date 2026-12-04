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
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing/fstest"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

//go:embed internal/xsd11/xsd11.wasm
var xsd11Wasm []byte

//go:generate sh internal/xsd11/build.sh

// vc:minVersion is an xs:decimal. Match all spellings of the supported
// minimum 1.1, without rounding or accepting non-decimal syntax.
var xsd11Minimum = regexp.MustCompile(`^\+?0*1\.10*$`)

func schemaUses11(data []byte) bool {
	data = bytes.TrimLeft(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), " \t\r\n")
	if tail, ok := bytes.CutPrefix(data, []byte("<?xml")); ok && len(tail) > 0 && strings.ContainsRune(" \t\r\n", rune(tail[0])) {
		// encoding/xml cannot read XML 1.1 declarations. Skip the declaration
		// only for routing; the selected loader still receives the original bytes.
		if _, rest, ok := bytes.Cut(tail, []byte("?>")); ok {
			data = rest
		}
	}
	d := xml.NewDecoder(bytes.NewReader(data))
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
				value := strings.TrimSpace(a.Value)
				if (a.Name == (xml.Name{Local: "version"}) && value == "1.1") ||
					(a.Name == (xml.Name{Space: "http://www.w3.org/2007/XMLSchema-versioning", Local: "minVersion"}) && xsd11Minimum.MatchString(value)) {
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
	name       string
	files      fstest.MapFS
	standalone bool
}

// Hold the root bytes used for engine selection. For WASI, also record the
// dependency files it opens so validation does not need the source directory.
type schemaSnapshot struct {
	fs.FS
	files   fstest.MapFS
	capture bool
}

func (s schemaSnapshot) Open(name string) (fs.File, error) {
	if s.files[name] != nil || s.FS == nil {
		return s.files.Open(name)
	}
	f, err := s.FS.Open(name)
	if err != nil || !s.capture {
		return f, err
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

func loadSchema11(snapshot schemaSnapshot, name string) (*Schema, error) {
	snapshot.capture = true
	s := &wasmSchema{name: name, files: snapshot.files, standalone: snapshot.FS == nil}
	if _, err := s.run(snapshot, "compile", nil); err != nil {
		return nil, err
	}
	return &Schema{wasm: s}, nil
}

func (s *wasmSchema) run(fsys fs.FS, mode string, doc []byte) ([]byte, error) {
	engine, err := xsd11Engine()
	if err != nil {
		return nil, fmt.Errorf("initialize XSD 1.1 engine: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var out, diagnostics bytes.Buffer
	// ponytail: instantiate per call to isolate guest state; cache compiled schemas inside reusable guests if recompiling becomes a bottleneck.
	guest, err := engine.runtime.InstantiateModule(ctx, engine.module, wazero.NewModuleConfig().
		WithName("").WithArgs("xsd11", mode, "/schema/"+s.name, strconv.FormatBool(s.standalone)).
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
	out, err := s.run(s.files, "validate", doc)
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
