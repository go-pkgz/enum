// Package generator provides a code generator for enum types. It reads Go source files and extracts enum values
// to generate a new type with text marshaling support by default. Optional flags add SQL, BSON (MongoDB), and YAML support.
package generator

import (
	"bytes"
	"cmp"
	_ "embed"
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"go/format"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"text/template"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

var titleCaser = cases.Title(language.English, cases.NoLower)

// Generator holds the data needed for enum code generation
type Generator struct {
	Type           string                 // the private type name (e.g., "status")
	Path           string                 // output directory path
	values         map[string]*constValue // const values found with metadata
	pkgName        string                 // name of the package with the enum
	srcDir         string                 // source directory
	lowerCase      bool                   // use lower case for string representations
	generateGetter bool                   // generate getter methods for enum values
	typeDeclared   bool                   // the type is declared, not only its constants
	underlyingType string                 // underlying type (e.g., "uint8", "int", etc.)
	builtinType    string                 // the same, with a type declared by the source package replaced by its builtin type
	generateSQL    bool                   // generate SQL interfaces and imports
	generateBSON   bool                   // generate BSON interfaces and imports
	generateYAML   bool                   // generate YAML interfaces and imports
}

// constValue holds metadata about a const during parsing
type constValue struct {
	value   constant.Value // the exact numeric value
	guess   bool           // the value depends on a type that is not known, or on a constant or type that differs between files
	ownType bool           // has a type, but isn't declared with the type of the enum, so the two can differ
	pos     token.Pos      // source position for ordering
	aliases []string       // aliases from comment annotation
	comment string         // free-text doc comment (enum: directives excluded)
}

// Value represents a single enum value
type Value struct {
	PrivateName string   // e.g., "statusActive"
	PublicName  string   // e.g., "StatusActive"
	Name        string   // e.g., "Active"
	Index       string   // enum value, rendered as a go integer literal
	Guess       bool     // the value is not known for sure, the generated code compares it with the constant
	OwnType     bool     // the constant can have another type than the enum, like uint8 in "statusActive = uint8(1)"
	Aliases     []string // e.g., ["rw", "read-write"] from // enum:alias=rw,read-write
	Comment     string   // doc comment for the generated public variable
}

// New creates a new Generator instance
func New(typeName, path string) (*Generator, error) {
	if typeName == "" {
		return nil, fmt.Errorf("type name is required")
	}
	if !unicode.IsLower(rune(typeName[0])) {
		return nil, fmt.Errorf("first letter must be lowercase (private)")
	}

	return &Generator{
		Type:   typeName,
		Path:   path,
		values: make(map[string]*constValue),
	}, nil
}

// SetLowerCase sets the lower case flag for string representations
func (g *Generator) SetLowerCase(lower bool) {
	g.lowerCase = lower
}

// SetGenerateGetter sets the flag to generate getter methods for enum values
func (g *Generator) SetGenerateGetter(generate bool) {
	g.generateGetter = generate
}

// SetGenerateSQL enables or disables generation of SQL interfaces
func (g *Generator) SetGenerateSQL(v bool) { g.generateSQL = v }

// SetGenerateBSON enables or disables generation of BSON interfaces
func (g *Generator) SetGenerateBSON(v bool) { g.generateBSON = v }

// SetGenerateYAML enables or disables generation of YAML interfaces
func (g *Generator) SetGenerateYAML(v bool) { g.generateYAML = v }

// Parse reads the source directory and extracts enum information. it looks for const values
// that start with the enum type name, for example if type is "status", it will find all const values
// that start with "status". The values may be integers or constant expressions, iota included. The values map
// will contain the const name and its value, for example: {"statusActive": 1, "statusInactive": 2}
func (g *Generator) Parse(dir string) error {
	g.srcDir = dir
	fset := token.NewFileSet()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("failed to read directory: %w", err)
	}

	// collect the declarations of a whole package first: an enum const can refer to a constant or a type of another file
	packages := make(map[string]*constResolver)
	for _, entry := range entries {
		// the generated file is not a test file, so it can't reference anything declared in tests
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(dir, entry.Name()), nil, parser.ParseComments)
		if err != nil {
			return fmt.Errorf("failed to parse directory: %w", err)
		}
		pkgName := file.Name.Name
		if packages[pkgName] == nil {
			packages[pkgName] = newConstResolver(g.Type)
		}
		packages[pkgName].addFile(file)
	}

	// the directory can have other packages next to the one with the enum, main of a tool for example. take the first by
	// name that has matching constants, or the first that also declares the type
	var resolver *constResolver
	for _, pkgName := range slices.Sorted(maps.Keys(packages)) {
		pkg := packages[pkgName]
		if len(pkg.matches) == 0 {
			continue
		}
		_, declared := pkg.types[g.Type]
		if resolver == nil || declared && !g.typeDeclared {
			resolver, g.pkgName, g.typeDeclared = pkg, pkgName, declared
		}
	}
	if resolver == nil {
		return fmt.Errorf("no const values found for type %s", g.Type)
	}
	g.underlyingType = resolver.types[g.Type]
	g.builtinType = resolver.builtinOf(g.underlyingType)
	return g.collectValues(resolver, fset)
}

// collectValues evaluates the constants of the enum
func (g *Generator) collectValues(resolver *constResolver, fset *token.FileSet) error {
	known := map[string]*constValue{} // values that are not a guess
	for _, d := range resolver.matches {
		name := d.ident.Name
		if d.expr == nil {
			return fmt.Errorf("no value for const %s", name)
		}
		v, err := resolver.evalInt(d.expr, d.typ, d.iotaVal)
		if err != nil {
			return fmt.Errorf("failed to evaluate value of const %s: %w", name, err)
		}
		// the range of a type from another package is unknown, its local name skips the check
		if err := checkIntRange(v.value, cmp.Or(g.builtinType, g.underlyingType)); err != nil {
			return fmt.Errorf("const %s: %w", name, err)
		}

		comment := parseDocComment(d.spec.Comment)
		if comment == "" {
			comment = parseDocComment(d.spec.Doc)
		}
		cv := &constValue{
			value:   v.value,
			guess:   v.guess,
			ownType: d.typ != g.Type && (v.typ != "" || v.guess && len(resolver.differs) > 0), // it can have a type in another file
			pos:     d.ident.Pos(),
			aliases: parseAliasComment(d.spec.Comment),
			comment: comment,
		}
		if other, ok := known[name]; ok { // from a file for another platform
			if !cv.guess && !constant.Compare(cv.value, token.EQL, other.value) {
				in := func(v *constValue) string {
					return v.value.ExactString() + " in " + filepath.Base(fset.PositionFor(v.pos, false).Filename)
				}
				return fmt.Errorf("const %s has different values, %s and %s", name, in(other), in(cv))
			}
			cv.value = other.value
		} else if !cv.guess {
			known[name] = cv
		}
		if other, ok := g.values[name]; ok {
			cv.guess, cv.ownType = cv.guess || other.guess, cv.ownType || other.ownType
		}
		g.values[name] = cv
	}
	return nil
}

// Generate creates the enum code file. it takes the const values found in Parse and creates
// a new type with text marshaling support, and sql, bson and yaml when enabled. the generated code includes:
//   - exported type with private name and value fields (e.g., Status{name: "active", value: 1})
//   - string representation (String method)
//   - text marshaling (MarshalText/UnmarshalText methods)
//   - sql, bson and yaml marshaling, each only when enabled
//   - parsing functions (Parse/Must variants)
//   - exported variables for the values (e.g., StatusActive)
//   - variables with all values and names
func (g *Generator) Generate() error {
	// validate names and aliases: no duplicates and no conflicts between them
	if err := g.validateNames(); err != nil {
		return err
	}

	if err := g.validateGetter(); err != nil {
		return err
	}

	// collect entries for sorting by position
	type entry struct {
		name string
		cv   *constValue
	}
	entries := make([]entry, 0, len(g.values))
	for name, cv := range g.values {
		entries = append(entries, entry{name: name, cv: cv})
	}

	// sort by source position to preserve declaration order
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].cv.pos < entries[j].cv.pos
	})

	// names of the other declarations in the template, a constant can't become one of them
	publicType := titleCaser.String(g.Type)
	reserved := []string{publicType, "Parse" + publicType, "Must" + publicType, publicType + "Values", publicType + "Names",
		publicType + "Iter"}
	if g.generateGetter {
		reserved = append(reserved, "Get"+publicType+"ByID")
	}

	// create values with proper name transformations for each case
	values := make([]Value, 0, len(entries))
	for _, e := range entries {
		privateName := e.name
		// strip type prefix to get just the value name part (e.g., "Active" from "statusActive")
		nameWithoutPrefix := strings.TrimPrefix(privateName, g.Type)
		// create exported name by adding title-cased type (e.g., "StatusActive")
		publicName := publicType + nameWithoutPrefix
		if slices.Contains(reserved, publicName) {
			return fmt.Errorf("const %s would become %s, a name the generated code uses for another declaration",
				privateName, publicName)
		}
		values = append(values, Value{
			PrivateName: privateName,
			PublicName:  publicName,
			Name:        titleCaser.String(nameWithoutPrefix),
			Index:       e.cv.value.ExactString(),
			Guess:       e.cv.guess,
			OwnType:     e.cv.ownType,
			Aliases:     e.cv.aliases,
			Comment:     e.cv.comment,
		})
	}

	// determine output package name: use directory name if it is not the source directory
	pkgName, underlyingType, inSource := g.pkgName, g.underlyingType, g.inSource()
	if inSource {
		if err := g.validateImports(); err != nil {
			return err
		}
	} else {
		if g.typeDeclared && g.builtinType == "" {
			return fmt.Errorf("can't generate %s in another directory, its type doesn't resolve to a builtin type "+
				"within package %s", g.Type, g.pkgName)
		}
		for _, v := range values {
			if v.Guess {
				return fmt.Errorf("can't generate %s in another directory, the value of const %s can't be determined "+
					"from package %s alone", g.Type, v.PrivateName, g.pkgName)
			}
		}
		underlyingType = g.builtinType
		pkgName = "enum"                                                                            // for a directory with a name that is not valid for a package
		if dir, err := filepath.Abs(g.Path); err == nil && token.IsIdentifier(filepath.Base(dir)) { // the path can end with ..
			pkgName = filepath.Base(dir)
		}
	}

	// prepare template data
	data := struct {
		Type           string
		Values         []Value
		Package        string
		LowerCase      bool
		GenerateGetter bool
		UnderlyingType string
		TypeDeclared   bool
		InSource       bool
		GenerateSQL    bool
		GenerateBSON   bool
		GenerateYAML   bool
	}{
		Type:           g.Type,
		Values:         values,
		Package:        pkgName,
		LowerCase:      g.lowerCase,
		GenerateGetter: g.generateGetter,
		UnderlyingType: underlyingType,
		TypeDeclared:   g.typeDeclared,
		InSource:       inSource,
		GenerateSQL:    g.generateSQL,
		GenerateBSON:   g.generateBSON,
		GenerateYAML:   g.generateYAML,
	}

	// execute template
	var buf bytes.Buffer
	if err := enumTemplate.Execute(&buf, data); err != nil {
		return fmt.Errorf("failed to execute template: %w", err)
	}

	// format generated code
	src, err := format.Source(buf.Bytes())
	if err != nil {
		return fmt.Errorf("failed to format source: %w", err)
	}

	// ensure output directory exists
	if g.Path != "" {
		// use permissions of the parent directory or 0o755 as fallback
		dirPerm := os.FileMode(0o755)
		if info, err := os.Stat(filepath.Dir(g.Path)); err == nil && info.IsDir() {
			dirPerm = info.Mode().Perm()
		}

		if err := os.MkdirAll(g.Path, dirPerm); err != nil {
			return fmt.Errorf("failed to create output directory: %w", err)
		}
	}

	// write generated code to file
	outputName := filepath.Join(g.Path, getFileNameForType(g.Type))

	// generated file is created with 0o644
	filePerm := os.FileMode(0o644)

	if err := os.WriteFile(outputName, src, filePerm); err != nil {
		return fmt.Errorf("failed to write output file: %w", err)
	}

	return nil
}

// inSource reports whether the enum goes to the source directory. Another directory is another package,
// where the private type and its constants are not available.
func (g *Generator) inSource() bool {
	if g.Path == "" {
		return true
	}
	src, srcErr := os.Stat(g.srcDir)
	out, outErr := os.Stat(g.Path)
	return srcErr == nil && outErr == nil && os.SameFile(src, out)
}

// splitCamelCase splits a camel case string into words, it handles the sequential abbreviations
// and acronyms by treating them as single words.
// For example:
// "jobStatus" becomes ["job", "Status"].
// "internalIPAddress" becomes ["internal", "IP", "Address"].
// "internalIP" becomes ["internal", "IP"].
// "HTTPResponse" becomes ["HTTP", "Response"].
// "HTTP" is not split further.
func splitCamelCase(s string) []string {
	var words []string
	start := 0
	var prev rune
	for i, curr := range s {
		if i == 0 {
			prev = curr
			continue
		}
		_, width := utf8.DecodeRuneInString(s[i:])
		var next *rune
		if i+width < len(s) {
			nextr, _ := utf8.DecodeRuneInString(s[i+width:])
			next = &nextr
		}
		if (unicode.IsLower(prev) && unicode.IsUpper(curr)) ||
			(unicode.IsUpper(curr) && (next != nil && unicode.IsLower(*next))) {
			words = append(words, s[start:i])
			start = i
		}
		prev = curr
	}
	words = append(words, s[start:])
	return words
}

// getFileNameForType returns the file name for the generated enum code based on the type name.
// It converts the type name to snake case and appends "_enum.go" to it.
// For example, if the type name is "jobStatus", the file name will be "job_status_enum.go".
func getFileNameForType(typeName string) string {
	words := splitCamelCase(typeName)
	for i := range words {
		words[i] = strings.ToLower(words[i])
	}

	return strings.Join(words, "_") + "_enum.go"
}

// validateNames checks that canonical names and aliases are unique without regard to case, as parsing ignores it
func (g *Generator) validateNames() error {
	var errs []error

	// collect all canonical names first (case-insensitive)
	canonicalNames := make(map[string]string) // lowercase -> constant name
	for _, name := range slices.Sorted(maps.Keys(g.values)) {
		// the same key as in the generated map, for some letters it differs from the plain lower case
		lowerName := strings.ToLower(titleCaser.String(strings.TrimPrefix(name, g.Type)))
		if existingName, ok := canonicalNames[lowerName]; ok {
			errs = append(errs, fmt.Errorf("names of %s and %s differ only in case", existingName, name))
		}
		canonicalNames[lowerName] = name
	}

	// validate aliases
	aliasToConst := make(map[string]string) // lowercase alias -> constant name
	for name, cv := range g.values {
		for _, alias := range cv.aliases {
			lowerAlias := strings.ToLower(alias)

			// check if alias conflicts with a DIFFERENT constant's canonical name
			if existingName, ok := canonicalNames[lowerAlias]; ok && existingName != name {
				errs = append(errs, fmt.Errorf("alias %q for %s conflicts with canonical name of %s", alias, name, existingName))
				continue
			}

			// check for duplicate aliases
			if existingName, ok := aliasToConst[lowerAlias]; ok {
				errs = append(errs, fmt.Errorf("duplicate alias %q: used by both %s and %s", alias, existingName, name))
				continue
			}

			aliasToConst[lowerAlias] = name
		}
	}

	return errors.Join(errs...)
}

// validateImports checks that the type and the constants of the enum don't have the name of a package the generated
// file imports. Go allows no such import in their package.
func (g *Generator) validateImports() error {
	imports := []string{"fmt", "strings"}
	if g.generateSQL {
		imports = append(imports, "driver")
	}
	if g.generateBSON {
		imports = append(imports, "bson", "bsontype")
	}
	if g.generateYAML {
		imports = append(imports, "yaml")
	}
	for _, name := range imports {
		if _, isConst := g.values[name]; isConst || g.typeDeclared && g.Type == name {
			return fmt.Errorf("%s is the name of a package the generated code imports, rename it or generate into "+
				"another directory", name)
		}
	}
	return nil
}

// validateGetter checks that the values are unique, otherwise a getter by value has no single result
func (g *Generator) validateGetter() error {
	if !g.generateGetter {
		return nil
	}
	namesByValue := make(map[string][]string)
	for name, cv := range g.values {
		val := cv.value.ExactString()
		namesByValue[val] = append(namesByValue[val], name)
	}

	var errs []error
	for val, names := range namesByValue {
		if len(names) > 1 {
			errs = append(errs, fmt.Errorf("multiple names for value %s: %s", val, strings.Join(names, ", ")))
		}
	}
	return errors.Join(errs...)
}

// parseAliasComment extracts aliases from an inline comment like "// enum:alias=rw,read-write"
func parseAliasComment(comment *ast.CommentGroup) []string {
	if comment == nil {
		return nil
	}
	for _, c := range comment.List {
		text := strings.TrimSpace(strings.TrimPrefix(c.Text, "//"))
		if aliasStr, ok := strings.CutPrefix(text, "enum:alias="); ok {
			if aliasStr == "" {
				return nil
			}
			aliases := strings.Split(aliasStr, ",")
			result := make([]string, 0, len(aliases))
			for _, a := range aliases {
				if trimmed := strings.TrimSpace(a); trimmed != "" {
					result = append(result, trimmed)
				}
			}
			if len(result) == 0 {
				return nil
			}
			return result
		}
	}
	return nil
}

// blockStar matches the decoration of a block comment, the second star of /** and the star that starts a further line
var blockStar = regexp.MustCompile(`(?m)\A\*|\n\s*\*(?:[ \t]|$)`)

// directive matches a comment that is an instruction to a tool, such as //go:generate or //nolint. These are the
// comments Go leaves out of the documentation, and a nolint without a linter, to which gofmt can add a space.
var directive = regexp.MustCompile(`^//(?:line |extern |export |[a-z0-9]+:[a-z0-9]| ?nolint\b)`)

// parseDocComment extracts free-text documentation from a comment group,
// skipping any lines that are enum: directives (e.g., enum:alias=...) and directives of other tools.
// Multiple non-directive lines are joined with a single space.
func parseDocComment(comment *ast.CommentGroup) string {
	if comment == nil {
		return ""
	}
	parts := make([]string, 0, len(comment.List))
	for _, c := range comment.List {
		if directive.MatchString(c.Text) {
			continue
		}
		text := strings.TrimPrefix(c.Text, "//")
		if block, ok := strings.CutPrefix(c.Text, "/*"); ok {
			text = blockStar.ReplaceAllString(strings.TrimSuffix(block, "*/"), "\n")
		}
		for line := range strings.Lines(text) {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "enum:") {
				continue
			}
			parts = append(parts, line)
		}
	}
	return strings.Join(parts, " ")
}

var funcMap = template.FuncMap{
	"title":   titleCaser.String,
	"ToLower": strings.ToLower,
	"escape":  strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace, // for the text between the quotes of a string literal
}

//go:embed enum.go.tmpl
var tmplt string

// template for the generated enum code, creates:
// - exported type with name and value fields
// - String method for fmt.Stringer
// - Marshal/Unmarshal for JSON support
// - Parse function with error handling
// - Must variant that panics on error
// - exported variables for the values
// - Values and Names variables
var enumTemplate = template.Must(template.New("enum").Funcs(funcMap).Parse(tmplt))
