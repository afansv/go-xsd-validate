package xsdvalidate

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing/fstest"

	"github.com/cB-Sigma/xsd"
)

type ResultProblem struct {
	Filename string
	Line     int
	Col      int
	Issue    string
}

type ValidateResult struct {
	Problems []ResultProblem
	Valid    bool
}

// Err returns combined error with all problems found.
// It returns nil if content is valid
func (r ValidateResult) Err() error {
	if r.Valid {
		return nil
	}
	var errs []error
	for _, p := range r.Problems {
		errs = append(
			errs,
			fmt.Errorf("%s (line: %d, col: %d)", p.Issue, p.Line, p.Col),
		)
	}
	if len(errs) == 0 {
		return fmt.Errorf("content is invalid, but it is not possible to determine why")
	}
	return errors.Join(errs...)
}

// Schema is a loaded XML schema that can be reused across validations.
type Schema struct {
	compiled *xsd.Schema
	wasm     *wasmSchema
}

// NewSchemaFromReader compiles a standalone XSD. It does not close r or resolve
// references to other files.
func NewSchemaFromReader(r io.Reader) (*Schema, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if schemaUses11(data) {
		const name = "schema.xsd"
		return loadSchema11(schemaSnapshot{files: fstest.MapFS{name: {Data: data}}}, name)
	}
	// A URI root makes all its references use the loader's fetch path,
	// which is disabled, rather than look up the root itself in MapFS.
	const name = "reader:schema.xsd"
	return loadSchema(fstest.MapFS{name: {Data: data}}, name)
}

// NewSchemaFromFilename compiles an XSD and its dependencies, rooted at the
// directory containing filename.
func NewSchemaFromFilename(filename string) (*Schema, error) {
	dir, name := filepath.Split(filename)
	if dir == "" {
		dir = "."
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open schema directory for %q: %w", filename, err)
	}
	defer root.Close()

	s, err := loadFileSchema(root.FS(), name)
	if err != nil {
		return nil, fmt.Errorf("load schema %q: %w", filename, err)
	}
	return s, nil
}

func loadFileSchema(fsys fs.FS, name string) (*Schema, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	// Reject pipes and devices: reading the root must not block or run forever.
	if !info.Mode().IsRegular() {
		return nil, fs.ErrInvalid
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	// The loader must compile the same root we used to select the engine.
	snapshot := schemaSnapshot{FS: fsys, files: fstest.MapFS{name: {Data: data}}}
	if schemaUses11(data) {
		return loadSchema11(snapshot, name)
	}
	return loadSchema(snapshot, name)
}

func loadSchema(fsys fs.FS, name string) (*Schema, error) {
	compiled, err := xsd.Load(fsys, name)
	if err != nil {
		return nil, err
	}
	for _, warning := range compiled.LoadWarnings() {
		if warning.Kind != xsd.IssueLeadingSpace {
			return nil, fmt.Errorf("load schema %q: %s", name, warning.String())
		}
	}
	return &Schema{compiled: compiled}, nil
}

// ValidateFromReader reads all XML from r without closing it and validates it
// against s. Invalid XML is reported in the result, not as an error.
// stopOnFirstErr limits the reported problems, not the validation work.
func ValidateFromReader(s *Schema, r io.Reader, stopOnFirstErr bool) (ValidateResult, error) {
	doc, err := io.ReadAll(r)
	if err != nil {
		return ValidateResult{}, err
	}
	return validate(s, doc, "", stopOnFirstErr)
}

// ValidateByFilenames compiles the named XSD and validates the XML file.
// As with ValidateFromReader, stopOnFirstErr only limits the reported problems.
func ValidateByFilenames(filename, schemaFilename string, stopOnFirstErr bool) (ValidateResult, error) {
	s, err := NewSchemaFromFilename(schemaFilename)
	if err != nil {
		return ValidateResult{}, err
	}
	doc, err := os.ReadFile(filename)
	if err != nil {
		return ValidateResult{}, err
	}
	return validate(s, doc, filename, stopOnFirstErr)
}

func validate(s *Schema, doc []byte, filename string, stopOnFirstErr bool) (ValidateResult, error) {
	if s != nil && s.wasm != nil {
		return s.wasm.validate(doc, filename, stopOnFirstErr)
	}
	if s == nil || s.compiled == nil {
		return ValidateResult{}, errors.New("no compiled schema")
	}
	_, err := s.compiled.ValidateDoc(doc, xsd.DocOptions{StrictProlog: true})
	if err == nil {
		return ValidateResult{Valid: true}, nil
	}

	var issues *xsd.Errors
	if !errors.As(err, &issues) {
		return ValidateResult{}, err
	}
	for _, issue := range *issues {
		if issue.Kind == xsd.IssueLimit {
			return ValidateResult{}, err
		}
	}

	reported := *issues
	if stopOnFirstErr {
		reported = reported[:1]
	}
	problems := make([]ResultProblem, len(reported))
	for i, issue := range reported {
		problems[i] = ResultProblem{Filename: filename, Line: issue.Line, Issue: issue.Msg}
	}
	return ValidateResult{Problems: problems}, nil
}
