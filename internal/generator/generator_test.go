package generator

import (
	"bytes"
	"cmp"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"text/template"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerator(t *testing.T) {

	t.Run("validation", func(t *testing.T) {
		_, err := New("", "")
		require.Error(t, err, "empty type name should fail")

		_, err = New("Status", "")
		require.Error(t, err, "uppercase type name should fail")

		gen, err := New("status", "")
		require.NoError(t, err)
		assert.NotNil(t, gen)

		gen, err = New("moreComplexType", "")
		require.NoError(t, err)
		assert.NotNil(t, gen)

		// check if generated code is valid Go code
		tmpDir := t.TempDir()
		gen, err = New("status", tmpDir)
		require.NoError(t, err)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		// enable SQL to verify SQL-specific imports/methods when requested
		gen.SetGenerateSQL(true)

		err = gen.Generate()
		require.NoError(t, err)

		// try to parse generated code
		fset := token.NewFileSet()
		genFile := filepath.Join(tmpDir, "status_enum.go")
		_, err = parser.ParseFile(fset, genFile, nil, parser.AllErrors)
		require.NoError(t, err, "generated code should be valid Go code")

		// validate default values correctness
		content, err := os.ReadFile(genFile)
		require.NoError(t, err)

		// check required imports
		assert.Contains(t, string(content), `"database/sql/driver"`)
		assert.Contains(t, string(content), `"fmt"`)

		// check required type definition
		assert.Contains(t, string(content), "type Status struct {")
		assert.Contains(t, string(content), "name  string")
		assert.Contains(t, string(content), "value uint8")

		// check all required methods are present
		methods := []string{
			"String() string",
			"MarshalText() ([]byte, error)",
			"UnmarshalText(text []byte) error",
			"Value() (driver.Value, error)",
			"Scan(value interface{}) error",
			"ParseStatus(v string) (Status, error)",
			"MustStatus(v string) Status",
			"var StatusValues = []Status",
			"var StatusNames = []string",
		}
		for _, method := range methods {
			assert.Contains(t, string(content), method, "method %s should be present", method)
		}
	})

	t.Run("parse and generate", func(t *testing.T) {
		// create temp dir for output
		tmpDir := t.TempDir()

		gen, err := New("status", tmpDir)
		require.NoError(t, err)

		// parse testdata
		err = gen.Parse("testdata")
		require.NoError(t, err)

		// generate
		err = gen.Generate()
		require.NoError(t, err)

		// verify file was created
		content, err := os.ReadFile(filepath.Join(tmpDir, "status_enum.go"))
		require.NoError(t, err)

		// check content
		assert.Contains(t, string(content), "type Status struct")
		assert.Contains(t, string(content), "StatusActive")
		assert.Contains(t, string(content), "StatusInactive")
		assert.Contains(t, string(content), "StatusBlocked")
	})

	t.Run("parse and generate with complex name", func(t *testing.T) {
		// create temp dir for output
		tmpDir := t.TempDir()

		gen, err := New("jobStatus", tmpDir)
		require.NoError(t, err)

		// parse testdata
		err = gen.Parse("testdata")
		require.NoError(t, err)

		// generate
		err = gen.Generate()
		require.NoError(t, err)

		// verify file was created
		content, err := os.ReadFile(filepath.Join(tmpDir, "job_status_enum.go"))
		require.NoError(t, err)

		// check content
		assert.Contains(t, string(content), "type JobStatus struct")
		assert.Contains(t, string(content), "JobStatusActive")
		assert.Contains(t, string(content), "JobStatusInactive")
		assert.Contains(t, string(content), "JobStatusBlocked")
	})

	t.Run("sql support", func(t *testing.T) {
		tmpDir := t.TempDir()
		gen, err := New("status", tmpDir)
		require.NoError(t, err)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		gen.SetGenerateSQL(true)
		err = gen.Generate()
		require.NoError(t, err)

		content, err := os.ReadFile(filepath.Join(tmpDir, "status_enum.go"))
		require.NoError(t, err)

		// verify sql interface implementations are present
		assert.Contains(t, string(content), "func (e Status) Value() (driver.Value, error)")
		assert.Contains(t, string(content), "func (e *Status) Scan(value interface{}) error")

		// verify sql imports
		assert.Contains(t, string(content), `"database/sql/driver"`)

		// verify nil handling
		assert.Contains(t, string(content), "if value == nil {")
		assert.Contains(t, string(content), "if v.Index() == 0")

		// verify []byte support
		assert.Contains(t, string(content), "if b, ok := value.([]byte)")
	})

	t.Run("bson support", func(t *testing.T) {
		tmpDir := t.TempDir()
		gen, err := New("status", tmpDir)
		require.NoError(t, err)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		gen.SetGenerateBSON(true)
		err = gen.Generate()
		require.NoError(t, err)

		content, err := os.ReadFile(filepath.Join(tmpDir, "status_enum.go"))
		require.NoError(t, err)

		// verify bson interfaces and imports
		assert.Contains(t, string(content), `"go.mongodb.org/mongo-driver/bson"`)
		assert.Contains(t, string(content), `"go.mongodb.org/mongo-driver/bson/bsontype"`)
		assert.Contains(t, string(content), "func (e Status) MarshalBSONValue() (bsontype.Type, []byte, error)")
		assert.Contains(t, string(content), "func (e *Status) UnmarshalBSONValue(t bsontype.Type, data []byte) error")
	})

	t.Run("yaml support", func(t *testing.T) {
		tmpDir := t.TempDir()
		gen, err := New("status", tmpDir)
		require.NoError(t, err)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		gen.SetGenerateYAML(true)
		err = gen.Generate()
		require.NoError(t, err)

		content, err := os.ReadFile(filepath.Join(tmpDir, "status_enum.go"))
		require.NoError(t, err)

		// verify yaml interfaces and imports
		assert.Contains(t, string(content), `"gopkg.in/yaml.v3"`)
		assert.Contains(t, string(content), "func (e Status) MarshalYAML() (any, error)")
		assert.Contains(t, string(content), "func (e *Status) UnmarshalYAML(value *yaml.Node) error")
	})

	t.Run("json support", func(t *testing.T) {
		tmpDir := t.TempDir()
		gen, err := New("status", tmpDir)
		require.NoError(t, err)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		err = gen.Generate()
		require.NoError(t, err)

		content, err := os.ReadFile(filepath.Join(tmpDir, "status_enum.go"))
		require.NoError(t, err)

		// verify text marshaling interface implementations are present (used by json)
		assert.Contains(t, string(content), "func (e Status) MarshalText() ([]byte, error)")
		assert.Contains(t, string(content), "func (e *Status) UnmarshalText(text []byte) error")

		// verify UnmarshalText uses Parse
		assert.Contains(t, string(content), "ParseStatus(string(text))")

		// verify string conversion in marshal
		assert.Contains(t, string(content), "return []byte(e.name), nil")
	})

	t.Run("missing type", func(t *testing.T) {
		gen, err := New("nonexistent", "")
		require.NoError(t, err)

		err = gen.Parse("../testdata")
		assert.Error(t, err)
	})

	t.Run("explicit values", func(t *testing.T) {
		// create temp dir for output
		tmpDir := t.TempDir()

		gen, err := New("explicitValues", tmpDir)
		require.NoError(t, err)

		// parse testdata
		err = gen.Parse("testdata")
		require.NoError(t, err)

		// generate
		err = gen.Generate()
		require.NoError(t, err)

		// verify file was created
		content, err := os.ReadFile(filepath.Join(tmpDir, "explicit_values_enum.go"))
		require.NoError(t, err)

		// check content
		assert.Contains(t, string(content), "type ExplicitValues struct")
		assert.Contains(t, string(content), "value: 10") // should have actual value 10, not 0
		assert.Contains(t, string(content), "value: 20") // should have actual value 20, not 1
		assert.Contains(t, string(content), "value: 30") // should have actual value 30, not 2
	})

	t.Run("generate getter", func(t *testing.T) {
		// create temp dir for output
		tmpDir := t.TempDir()

		gen, err := New("jobStatus", tmpDir)
		require.NoError(t, err)
		gen.SetGenerateGetter(true)

		// parse testdata
		err = gen.Parse("testdata")
		require.NoError(t, err)

		// generate
		err = gen.Generate()
		require.NoError(t, err)

		// verify file was created
		content, err := os.ReadFile(filepath.Join(tmpDir, "job_status_enum.go"))
		require.NoError(t, err)

		// check content
		assert.Contains(t, string(content), "func GetJobStatusByID(v uint8) (JobStatus, error)")
		assert.Contains(t, string(content), "case 0:\n\t\treturn JobStatusUnknown, nil")
		assert.Contains(t, string(content), "case 1:\n\t\treturn JobStatusActive, nil")
		assert.Contains(t, string(content), "case 2:\n\t\treturn JobStatusInactive, nil")
		assert.Contains(t, string(content), "case 3:\n\t\treturn JobStatusBlocked, nil")
	})

	t.Run("generate getter explicit values", func(t *testing.T) {
		// create temp dir for output
		tmpDir := t.TempDir()

		gen, err := New("explicitValues", tmpDir)
		require.NoError(t, err)
		gen.SetGenerateGetter(true)

		// parse testdata
		err = gen.Parse("testdata")
		require.NoError(t, err)

		// generate
		err = gen.Generate()
		require.NoError(t, err)

		// verify file was created
		content, err := os.ReadFile(filepath.Join(tmpDir, "explicit_values_enum.go"))
		require.NoError(t, err)

		// check content
		assert.Contains(t, string(content), "func GetExplicitValuesByID(v uint8) (ExplicitValues, error)")
		assert.Contains(t, string(content), "case 10:\n\t\treturn ExplicitValuesFirst, nil")
		assert.Contains(t, string(content), "case 20:\n\t\treturn ExplicitValuesSecond, nil")
		assert.Contains(t, string(content), "case 30:\n\t\treturn ExplicitValuesThird, nil")
	})

	t.Run("generate getter repeated values", func(t *testing.T) {
		// create temp dir for output
		tmpDir := t.TempDir()

		gen, err := New("repeatValues", tmpDir)
		require.NoError(t, err)
		gen.SetGenerateGetter(true)

		// parse testdata
		err = gen.Parse("testdata")
		require.NoError(t, err)

		// generate
		err = gen.Generate()
		require.Error(t, err, "should fail with repeated values")
		assert.Contains(t, err.Error(), "multiple names for value 10: ")
		assert.Contains(t, err.Error(), "multiple names for value 20: ")
	})

	t.Run("invalid package", func(t *testing.T) {
		tmpDir := t.TempDir()
		err := os.WriteFile(filepath.Join(tmpDir, "invalid.go"), []byte(`invalid go file`), 0o600)
		require.NoError(t, err)

		gen, err := New("status", tmpDir)
		require.NoError(t, err)

		err = gen.Parse(tmpDir)
		assert.Error(t, err)
	})

	t.Run("non-existent directory", func(t *testing.T) {
		gen, err := New("status", "")
		require.NoError(t, err)

		err = gen.Parse("non-existent-dir")
		assert.Error(t, err)
	})

	t.Run("invalid output directory", func(t *testing.T) {
		gen, err := New("status", "/non-existent-dir")
		require.NoError(t, err)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		err = gen.Generate()
		assert.Error(t, err)
	})
}

func TestParseSkipsTestFiles(t *testing.T) {
	// regression: a black-box test package next to the enum made the package clause random
	tmpDir := t.TempDir()
	files := map[string]string{
		"status.go":               "package p1\ntype status int\nconst (\n\tstatusUnknown status = iota\n\tstatusActive\n)\n",
		"status_internal_test.go": "package p1\nconst statusFromInternalTest status = 10\n",
		"status_external_test.go": "package p1_test\nconst statusFromExternalTest = 20\n",
	}
	for name, body := range files {
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, name), []byte(body), 0o600))
	}

	gen, err := New("status", tmpDir)
	require.NoError(t, err)
	require.NoError(t, gen.Parse(tmpDir))

	assert.Equal(t, "p1", gen.pkgName)
	values := map[string]int64{}
	for name := range gen.values {
		values[name] = constVal(t, gen, name)
	}
	assert.Equal(t, map[string]int64{"statusUnknown": 0, "statusActive": 1}, values)
}

func TestGeneratorValues(t *testing.T) {
	tmpDir := t.TempDir()

	gen, err := New("status", tmpDir)
	require.NoError(t, err)

	err = gen.Parse("testdata")
	require.NoError(t, err)

	assert.Equal(t, int64(0), constVal(t, gen, "statusUnknown"), "unknown should be 0")
	assert.Equal(t, int64(1), constVal(t, gen, "statusActive"), "active should be 1")
	assert.Equal(t, int64(2), constVal(t, gen, "statusInactive"), "inactive should be 2")
	assert.Equal(t, int64(3), constVal(t, gen, "statusBlocked"), "blocked should be 3")
}

func TestRepeatValues(t *testing.T) {
	tmpDir := t.TempDir()

	gen, err := New("repeatValues", tmpDir)
	require.NoError(t, err)

	err = gen.Parse("testdata")
	require.NoError(t, err)

	assert.Equal(t, int64(10), constVal(t, gen, "repeatValuesFirst"), "First should be 10")
	assert.Equal(t, int64(10), constVal(t, gen, "repeatValuesSecond"), "Second should repeat the value 10")
	assert.Equal(t, int64(20), constVal(t, gen, "repeatValuesThird"), "Third should be 20")
	assert.Equal(t, int64(20), constVal(t, gen, "repeatValuesFourth"), "Fourth should repeat the value 20")
}

func TestSQLNullHandling(t *testing.T) {
	t.Run("with zero value", func(t *testing.T) {
		tmpDir := t.TempDir()
		gen, err := New("status", tmpDir)
		require.NoError(t, err)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		gen.SetGenerateSQL(true)
		err = gen.Generate()
		require.NoError(t, err)

		content, err := os.ReadFile(filepath.Join(tmpDir, "status_enum.go"))
		require.NoError(t, err)

		// should scan nil to zero value when it exists
		assert.Contains(t, string(content), "if v.Index() == 0")
		assert.Contains(t, string(content), "*e = v")
		assert.Contains(t, string(content), "return nil")
	})

	t.Run("without zero value", func(t *testing.T) {
		tmpDir := t.TempDir()
		gen, err := New("noZero", tmpDir)
		require.NoError(t, err)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		gen.SetGenerateSQL(true)
		err = gen.Generate()
		require.NoError(t, err)

		content, err := os.ReadFile(filepath.Join(tmpDir, "no_zero_enum.go"))
		require.NoError(t, err)

		// should return error when no zero value exists
		assert.Contains(t, string(content), "cannot scan nil into NoZero: no zero value defined")
	})
}

func TestDeclarationOrderPreservation(t *testing.T) {
	tmpDir := t.TempDir()

	gen, err := New("orderTest", tmpDir)
	require.NoError(t, err)

	err = gen.Parse("testdata")
	require.NoError(t, err)

	// generate the enum
	err = gen.Generate()
	require.NoError(t, err)

	// read the generated file
	content, err := os.ReadFile(filepath.Join(tmpDir, "order_test_enum.go"))
	require.NoError(t, err)

	// check that values appear in declaration order in Values variable
	// the order should be Zero, Alpha, Charlie, Bravo (not alphabetical)
	contentStr := string(content)

	// find the Values var and check order
	valuesIdx := strings.Index(contentStr, "var OrderTestValues = []OrderTest")
	require.GreaterOrEqual(t, valuesIdx, 0, "Should find OrderTestValues var")
	valuesSection := contentStr[valuesIdx : valuesIdx+300]

	// check order - Zero should come before Alpha, Alpha before Charlie, Charlie before Bravo
	zeroIdx := strings.Index(valuesSection, "OrderTestZero")
	alphaIdx := strings.Index(valuesSection, "OrderTestAlpha")
	charlieIdx := strings.Index(valuesSection, "OrderTestCharlie")
	bravoIdx := strings.Index(valuesSection, "OrderTestBravo")

	assert.Less(t, zeroIdx, alphaIdx, "Zero should come before Alpha")
	assert.Less(t, alphaIdx, charlieIdx, "Alpha should come before Charlie")
	assert.Less(t, charlieIdx, bravoIdx, "Charlie should come before Bravo (not alphabetical)")

	// find the Names var and check order
	namesIdx := strings.Index(contentStr, "var OrderTestNames = []string")
	require.GreaterOrEqual(t, namesIdx, 0, "Should find OrderTestNames var")
	namesSection := contentStr[namesIdx : namesIdx+200]

	// check order in names
	zeroNameIdx := strings.Index(namesSection, `"Zero"`)
	alphaNameIdx := strings.Index(namesSection, `"Alpha"`)
	charlieNameIdx := strings.Index(namesSection, `"Charlie"`)
	bravoNameIdx := strings.Index(namesSection, `"Bravo"`)

	assert.Less(t, zeroNameIdx, alphaNameIdx, "Zero name should come before Alpha")
	assert.Less(t, alphaNameIdx, charlieNameIdx, "Alpha name should come before Charlie")
	assert.Less(t, charlieNameIdx, bravoNameIdx, "Charlie name should come before Bravo (not alphabetical)")
}

func TestBinaryExprValues(t *testing.T) {
	tmpDir := t.TempDir()

	gen, err := New("binaryExpr", tmpDir)
	require.NoError(t, err)

	err = gen.Parse("testdata")
	require.NoError(t, err)

	// check that all values are found
	assert.Contains(t, gen.values, "binaryExprFirst", "First value should be found")
	assert.Contains(t, gen.values, "binaryExprSecond", "Second value should be found")
	assert.Contains(t, gen.values, "binaryExprThird", "Third value should be found")

	// check that values are correct (iota + 1)
	assert.Equal(t, int64(1), constVal(t, gen, "binaryExprFirst"), "First should be 1")
	assert.Equal(t, int64(2), constVal(t, gen, "binaryExprSecond"), "Second should be 2")
	assert.Equal(t, int64(3), constVal(t, gen, "binaryExprThird"), "Third should be 3")

	// generate the enum and verify it contains all constants
	err = gen.Generate()
	require.NoError(t, err)

	// verify file was created
	content, err := os.ReadFile(filepath.Join(tmpDir, "binary_expr_enum.go"))
	require.NoError(t, err)

	// check that all constants are present in the generated file
	assert.Contains(t, string(content), "BinaryExprFirst")
	assert.Contains(t, string(content), "BinaryExprSecond")
	assert.Contains(t, string(content), "BinaryExprThird")

	// check the values are correct
	assert.Contains(t, string(content), "value: 1")
	assert.Contains(t, string(content), "value: 2")
	assert.Contains(t, string(content), "value: 3")
}

func TestGeneratorSubdir(t *testing.T) {
	tmpDir := t.TempDir()
	subDir := filepath.Join(tmpDir, "subpkg")
	require.NoError(t, os.MkdirAll(subDir, 0o700))

	gen, err := New("status", subDir)
	require.NoError(t, err)

	err = gen.Parse("testdata")
	require.NoError(t, err)

	err = gen.Generate()
	require.NoError(t, err)

	// verify file was created with correct package
	content, err := os.ReadFile(filepath.Join(subDir, "status_enum.go"))
	require.NoError(t, err)

	// should be package subpkg, not testdata
	assert.Contains(t, string(content), "package subpkg")
}

func TestGeneratorOutputCompiles(t *testing.T) {
	const statuses = "\n\nconst (\n\tstatusUnknown status = iota\n\tstatusActive\n)\n"
	tests := []struct {
		name, src, path, pkg, index string
	}{
		{name: "source directory", src: "package source\n\ntype status uint8" + statuses, path: "../src", pkg: "source"},
		{name: "another directory", src: "package source\n\ntype status uint8" + statuses, path: "../out", pkg: "out"},
		{name: "another directory with a declared type", src: "package source\n\ntype base uint8\n\ntype status base" + statuses,
			path: "../out", pkg: "out"},
		{name: "parent directory", src: "package source\n\ntype status uint8" + statuses, path: "..", pkg: "parent"},
		{name: "directory named with a keyword", src: "package source\n\ntype status uint8" + statuses, path: "../default", pkg: "enum"},
		{name: "constant and type inside a function", src: "package source\n\ntype status uint8" + statuses +
			"\nfunc fn() int {\n\ttype status string\n\tconst statusLocal = 7\n\treturn statusLocal\n}\n", pkg: "source"},
		{name: "constants without a type", src: "package source\n\nconst (\n\tstatusUnknown = iota\n\tstatusActive\n)\n",
			path: "../out", pkg: "out", index: "int"},
		{name: "constants without a type in the source directory", pkg: "source",
			src: "package source\n\nconst (\n\tstatusUnknown = iota\n\tstatusActive\n\tstatusLarge = 'A' + 1<<32\n)\n"},
		{name: "constants of a type that is not the enum", pkg: "source",
			src: "package source\n\ntype status uint8\n\nconst (\n\tstatusUnknown uint8 = 0\n\tstatusActive = uint8(1)\n" +
				"\tstatusOther = status(2)\n\tstatusBoth = statusOther | 1\n)\n"},
		{name: "source directory with a type of another package", src: "package source\n\nimport \"io/fs\"\n\ntype status fs.FileMode" + statuses,
			path: "../src", pkg: "source"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "parent")
			require.NoError(t, os.Mkdir(dir, 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module test\n\ngo 1.23\n"), 0o600))
			src := filepath.Join(dir, "src")
			require.NoError(t, os.Mkdir(src, 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(src, "status.go"), []byte(tt.src), 0o600))
			tool := "//go:build ignore\n\npackage main\n\nfunc main() {}\n" // a second package in the source directory
			require.NoError(t, os.WriteFile(filepath.Join(src, "tool.go"), []byte(tool), 0o600))
			t.Chdir(src)

			for range 10 { // a map of packages has no fixed order
				gen, err := New("status", tt.path)
				require.NoError(t, err)
				gen.SetGenerateGetter(true)
				require.NoError(t, gen.Parse("."))
				require.NoError(t, gen.Generate())

				content, err := os.ReadFile(filepath.Join(tt.path, "status_enum.go"))
				require.NoError(t, err)
				if tt.path == "../out" {
					require.Contains(t, string(content), "Index() "+cmp.Or(tt.index, "uint8")+" ")
				}
				require.Contains(t, string(content), "\npackage "+tt.pkg+"\n")
				require.NotContains(t, string(content), "StatusLocal")
			}
			out, err := exec.Command("go", "vet", "../...").CombinedOutput()
			require.NoError(t, err, string(out))
		})
	}
}

func TestGeneratorOutputChecksValues(t *testing.T) {
	const active = "\n\nconst statusActive = "
	otherOS := "windows"
	if runtime.GOOS == otherOS {
		otherOS = "linux"
	}
	tests := []struct {
		name, err string
		files     map[string]string
	}{
		{name: "type of another package", err: "invalid argument: index", files: map[string]string{
			"status.go": "package source\n\nimport \"io/fs\"\n\nconst statusUnknown fs.FileMode = 0" + active + "^statusUnknown\n"}},
		{name: "enum type of another package", err: "overflows uint32", files: map[string]string{
			"status.go": "package source\n\nimport \"io/fs\"\n\ntype status fs.FileMode\n\nconst statusUnknown status = 0" + active +
				"^statusUnknown\n"}},
		{name: "constant of another type", err: "overflows", files: map[string]string{
			"status.go": "package source\n\nimport \"io/fs\"\n\ntype status fs.FileMode" + active + "int8(-1)\n"}},
		{name: "signed enum type of another package", files: map[string]string{
			"status.go": "package source\n\nimport \"time\"\n\ntype status time.Duration\n\nconst statusUnknown status = 0" + active +
				"^statusUnknown\n"}},
		{name: "builtin enum type, other constant of another package's type", err: "invalid argument: index", files: map[string]string{
			"status.go": "package source\n\nimport \"io/fs\"\n\ntype status int64\n\nconst none fs.FileMode = 0" + active +
				"status(^none)\n"}},
		{name: "value above the largest int", files: map[string]string{
			"status.go": "package source\n\nimport \"time\"\n\ntype status uint64\n\nconst seven time.Duration = 7" + active +
				"1<<63 + status(seven/2)\n"}},
		{name: "typed constant in the file that is built", files: map[string]string{
			"a.go":      "//go:build " + runtime.GOOS + "\n\npackage source" + active + "uint8(1)\n",
			"b.go":      "//go:build " + otherOS + "\n\npackage source\n\nconst statusActive status = 1\n",
			"status.go": "package source\n\ntype status uint8\n"}},
		{name: "typed constant in the other file", files: map[string]string{
			"a.go":      "//go:build " + otherOS + "\n\npackage source" + active + "uint8(1)\n",
			"b.go":      "//go:build " + runtime.GOOS + "\n\npackage source\n\nconst statusActive status = 1\n",
			"status.go": "package source\n\ntype status uint8\n"}},
		{name: "type that differs between files", err: "invalid argument: index", files: map[string]string{
			"a.go":      "//go:build " + runtime.GOOS + "\n\npackage source\n\nimport \"io/fs\"\n\ntype bits fs.FileMode\n",
			"b.go":      "//go:build " + otherOS + "\n\npackage source\n\ntype bits uint16\n",
			"status.go": "package source\n\ntype status int64\n\nconst none bits = 0\n\nconst statusActive status = status(^none)\n"}},
		{name: "used constant with a type in the file that is built", files: map[string]string{
			"a.go":      "//go:build " + otherOS + "\n\npackage source\n\nconst base = 1\n",
			"b.go":      "//go:build " + runtime.GOOS + "\n\npackage source\n\nconst base uint8 = 1\n",
			"status.go": "package source\n\ntype status int" + active + "base\n"}},
		{name: "used constant with a type in the other file", files: map[string]string{
			"a.go":      "//go:build " + runtime.GOOS + "\n\npackage source\n\nconst base = 1\n",
			"b.go":      "//go:build " + otherOS + "\n\npackage source\n\nconst base uint8 = 1\n",
			"status.go": "package source\n\ntype status int" + active + "base\n"}},
		{name: "used constant that differs, first value is built", files: map[string]string{
			"a.go":      "//go:build " + runtime.GOOS + "\n\npackage source\n\nconst base = 1\n",
			"b.go":      "//go:build " + otherOS + "\n\npackage source\n\nconst base = 2\n",
			"status.go": "package source\n\ntype status int\n\nconst statusActive status = base\n"}},
		{name: "used constant that differs, second value is built", err: "invalid argument: index", files: map[string]string{
			"a.go":      "//go:build " + otherOS + "\n\npackage source\n\nconst base = 1\n",
			"b.go":      "//go:build " + runtime.GOOS + "\n\npackage source\n\nconst base = 2\n",
			"status.go": "package source\n\ntype status int\n\nconst statusActive status = base\n"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module test\n\ngo 1.23\n"), 0o600))
			for name, src := range tt.files {
				require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600))
			}
			gen, err := New("status", dir)
			require.NoError(t, err)
			require.NoError(t, gen.Parse(dir))
			require.NoError(t, gen.Generate())

			cmd := exec.Command("go", "build", ".")
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if tt.err == "" {
				require.NoError(t, err, string(out))
				return
			}
			require.Error(t, err)
			assert.Contains(t, string(out), tt.err)
		})
	}
}

func TestGenerateComparesOnlyGuessedValues(t *testing.T) {
	gen, err := parseSrc(t, "mode", `package test
import "io/fs"
type mode fs.FileMode
const (
	modeNone mode = iota
	modeRead
	modeAll = ^modeNone
	modeOther = modeAll &^ modeRead
)
`)
	require.NoError(t, err)
	require.NoError(t, gen.Generate())
	content, err := os.ReadFile(filepath.Join(gen.Path, "mode_enum.go"))
	require.NoError(t, err)
	assert.NotContains(t, string(content), "int(modeNone")
	assert.NotContains(t, string(content), "int(modeRead")
	assert.Contains(t, string(content), "var _ = [1]struct{}{}[int(mode(modeAll)-(-1))]")
	assert.Contains(t, string(content), "var _ = [1]struct{}{}[int(mode(modeOther)-(-2))]")
}

func TestGeneratorSourcePackage(t *testing.T) {
	const constants = "\n\nconst (\n\tstatusUnknown = iota\n\tstatusActive // enum:alias=on\n)\n"
	const sameConstants = "\n\nconst (\n\tstatusUnknown = iota + 5\n\tstatusActive\n)\n"
	tests := []struct {
		name, src, other, typ string
	}{
		{name: "constants", src: constants, other: "\n"},
		{name: "constants, another package with the type", src: constants, other: "\n\ntype status string\n"},
		{name: "type and constants, another package with a constant", src: "\n\ntype status uint8" + constants,
			other: "\n\nconst statusOther = 300\n", typ: "uint8"},
		{name: "type and constants, another package with a string constant", src: "\n\ntype status uint8" + constants,
			other: "\n\nconst statusFile = \"status.go\"\n", typ: "uint8"},
		{name: "type and constants, another package with the same constants", src: "\n\ntype status uint8" + constants,
			other: sameConstants, typ: "uint8"},
		{name: "type and constants, another package with the type", src: "\n\ntype status uint8" + constants,
			other: "\n\ntype status string\n", typ: "uint8"},
	}
	for _, tt := range tests {
		for _, other := range []string{"aaa", "zzz"} { // names before and after the package with the enum
			t.Run(tt.name+" "+other, func(t *testing.T) {
				dir := t.TempDir()
				require.NoError(t, os.WriteFile(filepath.Join(dir, "status.go"), []byte("package source"+tt.src), 0o600))
				require.NoError(t, os.WriteFile(filepath.Join(dir, "other.go"), []byte("package "+other+tt.other), 0o600))
				for range 10 { // a map of packages has no fixed order
					gen, err := New("status", "")
					require.NoError(t, err)
					require.NoError(t, gen.Parse(dir))
					require.Equal(t, "source", gen.pkgName)
					require.Equal(t, tt.typ, gen.underlyingType)
					require.Equal(t, tt.typ, gen.builtinType)
					require.Len(t, gen.values, 2)
					require.Equal(t, "0", gen.values["statusUnknown"].value.ExactString())
					require.Equal(t, "1", gen.values["statusActive"].value.ExactString())
					require.Equal(t, []string{"on"}, gen.values["statusActive"].aliases)
				}
			})
		}
	}
}

func TestGeneratorUnresolvedType(t *testing.T) {
	const constants = "\n\nconst modeNone mode = 0\n\nconst modeAll = ^modeNone\n"
	for name, src := range map[string]string{
		"type of another package":  "package source\n\nimport \"io/fs\"\n\ntype mode fs.FileMode" + constants,
		"through a declared type":  "package source\n\nimport \"io/fs\"\n\ntype base fs.FileMode\n\ntype mode base" + constants,
		"alias of another package": "package source\n\nimport \"io/fs\"\n\ntype mode = fs.FileMode" + constants,
	} {
		t.Run(name, func(t *testing.T) {
			dir, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
			require.NoError(t, os.WriteFile(filepath.Join(dir, "mode.go"), []byte(src), 0o600))
			tool := "//go:build ignore\n\npackage main\n\ntype mode uint8\n\nfunc main() {}\n" // the type of another package
			require.NoError(t, os.WriteFile(filepath.Join(dir, "tool.go"), []byte(tool), 0o600))
			gen, err := New("mode", out)
			require.NoError(t, err)
			require.NoError(t, gen.Parse(dir))
			require.EqualError(t, gen.Generate(), "can't generate mode in another directory, its type doesn't resolve to a builtin type "+
				"within package source")
			assert.NoDirExists(t, out)
		})
	}
}

func TestGeneratorOutputUntypedGuess(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "status.go"), []byte("package source\n\nimport \"time\"\n\n"+
		"type _ int\n\ntype _ string\n\ntype status int\n\nconst seven time.Duration = 7\n\n"+
		"const statusActive = 1 << (seven / 2)\n"), 0o600))
	gen, err := New("status", dir)
	require.NoError(t, err)
	require.NoError(t, gen.Parse(dir))
	require.NoError(t, gen.Generate())
	content, err := os.ReadFile(filepath.Join(dir, "status_enum.go"))
	require.NoError(t, err)
	assert.Contains(t, string(content), "var _ status = statusActive\n")
	assert.Contains(t, string(content), "var _ = [1]struct{}{}[int(statusActive-(8))]\n")
}

func TestGeneratorValueInAnotherDirectory(t *testing.T) {
	const imported = "package source\n\nimport \"io/fs\"\n\nconst modeNone fs.FileMode = 0\n\nconst modeAll = "
	tests := []struct {
		name, src, linux, windows, err string
	}{
		{name: "depends on a type of another package", src: imported + "^modeNone\n",
			err: "can't generate mode in another directory, the value of const modeAll can't be determined " +
				"from package source alone"},
		{name: "through another constant", src: imported + "int64(all)\n\nconst all = ^modeNone\n",
			err: "can't generate mode in another directory, the value of const modeAll can't be determined " +
				"from package source alone"},
		{name: "same for any type", src: imported + "modeNone | 7\n"},
		{name: "a constant differs between platforms", src: "package source\n\nconst modeAll = base\n",
			linux: "package source\n\nconst base = 7\n", windows: "package source\n\nconst base = 6 + 1\n",
			err: "can't generate mode in another directory, the value of const modeAll can't be determined " +
				"from package source alone"},
		{name: "a constant is the same on two platforms", src: "package source\n\nconst modeAll = base\n",
			linux: "package source\n\nconst base = 7\n", windows: "package source\n\nconst base = 7\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, out := t.TempDir(), filepath.Join(t.TempDir(), "out")
			for name, src := range map[string]string{"mode.go": tt.src, "a_linux.go": tt.linux, "b_windows.go": tt.windows} {
				if src != "" {
					require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600))
				}
			}
			gen, err := New("mode", dir) // the source directory accepts them all
			require.NoError(t, err)
			require.NoError(t, gen.Parse(dir))
			require.NoError(t, gen.Generate())

			gen, err = New("mode", out)
			require.NoError(t, err)
			require.NoError(t, gen.Parse(dir))
			err = gen.Generate()
			if tt.err != "" {
				require.EqualError(t, err, tt.err)
				assert.NoDirExists(t, out)
				return
			}
			require.NoError(t, err)
			content, err := os.ReadFile(filepath.Join(out, "mode_enum.go"))
			require.NoError(t, err)
			assert.Contains(t, string(content), "value: 7}")
		})
	}
}

func TestGeneratorLowerCase(t *testing.T) {
	t.Run("lower case values", func(t *testing.T) {
		tmpDir := t.TempDir()
		subDir := filepath.Join(tmpDir, "testenum")
		require.NoError(t, os.MkdirAll(subDir, 0o700))

		gen, err := New("status", subDir)
		require.NoError(t, err)
		gen.SetLowerCase(true)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		err = gen.Generate()
		require.NoError(t, err)

		content, err := os.ReadFile(filepath.Join(subDir, "status_enum.go"))
		require.NoError(t, err)

		// check string values are lowercase
		assert.Contains(t, string(content), `name: "active"`)
		assert.Contains(t, string(content), `name: "blocked"`)
		assert.Contains(t, string(content), `name: "inactive"`)
		assert.Contains(t, string(content), `name: "unknown"`)

		// check parse map has lowercase keys
		assert.Contains(t, string(content), `"active":   StatusActive`)
		// parsing is always case-insensitive, so strings.ToLower is always used
		parseIdx := bytes.Index(content, []byte("func ParseStatus"))
		parseEnd := bytes.Index(content[parseIdx:], []byte("}"))
		parseFunc := string(content[parseIdx : parseIdx+parseEnd])
		assert.Contains(t, parseFunc, "strings.ToLower")
	})

	t.Run("regular case values", func(t *testing.T) {
		tmpDir := t.TempDir()
		subDir := filepath.Join(tmpDir, "testenum")
		require.NoError(t, os.MkdirAll(subDir, 0o700))

		gen, err := New("status", subDir)
		require.NoError(t, err)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		err = gen.Generate()
		require.NoError(t, err)

		content, err := os.ReadFile(filepath.Join(subDir, "status_enum.go"))
		require.NoError(t, err)

		// check string values are title case
		assert.Contains(t, string(content), `name: "Active"`)
		assert.Contains(t, string(content), `name: "Blocked"`)
		assert.Contains(t, string(content), "strings.ToLower")
	})
}

func TestPermissions(t *testing.T) {
	t.Run("uses appropriate permissions", func(t *testing.T) {
		// create source directory with custom permissions
		tmpDir := t.TempDir()
		sourceDir := filepath.Join(tmpDir, "source")
		outputDir := filepath.Join(tmpDir, "output")

		// create source directory with 0755 permissions
		err := os.MkdirAll(sourceDir, 0o755)
		require.NoError(t, err)

		// create a sample status file
		sampleFile := `package source
const (
	statusUnknown = iota
	statusActive
	statusInactive
)
`
		err = os.WriteFile(filepath.Join(sourceDir, "status.go"), []byte(sampleFile), 0o644)
		require.NoError(t, err)

		// create generator and run it
		gen, err := New("status", outputDir)
		require.NoError(t, err)

		err = gen.Parse(sourceDir)
		require.NoError(t, err)

		err = gen.Generate()
		require.NoError(t, err)

		// check that output directory is not created with 0700
		outputInfo, err := os.Stat(outputDir)
		require.NoError(t, err)
		// on some OS TempDir may return different permissions, so we just check it's not 0700
		assert.NotEqual(t, os.FileMode(0o700), outputInfo.Mode().Perm(),
			"Output directory shouldn't have hardcoded 0o700 permissions")

		// check output file permissions
		outputFile := filepath.Join(outputDir, "status_enum.go")
		fileInfo, err := os.Stat(outputFile)
		require.NoError(t, err)
		// should be 0644 by default
		assert.Equal(t, os.FileMode(0o644), fileInfo.Mode().Perm(),
			"Output file should have 0o644 permissions")
	})
}

func TestNoLinterWarningsForUnusedConstants(t *testing.T) {
	tmpDir := t.TempDir()
	err := os.WriteFile(filepath.Join(tmpDir, "linter.go"), []byte(`
package test
type linterTest uint8
const (
	linterTestUnknown linterTest = iota
	linterTestValue1
	linterTestValue2
)
`), 0o644)
	require.NoError(t, err)

	gen, err := New("linterTest", tmpDir)
	require.NoError(t, err)

	err = gen.Parse(tmpDir)
	require.NoError(t, err)

	err = gen.Generate()
	require.NoError(t, err)

	// read the generated file to check for the linter warning prevention code
	content, err := os.ReadFile(filepath.Join(tmpDir, "linter_test_enum.go"))
	require.NoError(t, err)

	// check that the unused constants prevention code exists
	assert.Contains(t, string(content), "// These variables are used to prevent the compiler from reporting unused errors")
	assert.Contains(t, string(content), "var _ = func() bool {")
	assert.Contains(t, string(content), "var _ linterTest = linterTest(0)")
	assert.Contains(t, string(content), "var _ linterTest = linterTestUnknown")
	assert.Contains(t, string(content), "var _ linterTest = linterTestValue1")
	assert.Contains(t, string(content), "var _ linterTest = linterTestValue2")
	assert.Contains(t, string(content), "return true")
}

func TestGeneratorEdgeCases(t *testing.T) {
	t.Run("invalid template", func(t *testing.T) {
		// create a generator with a broken template that will fail to execute
		gen, err := New("status", "")
		require.NoError(t, err)

		// override template with invalid one
		origTmpl := enumTemplate
		defer func() { enumTemplate = origTmpl }()
		enumTemplate = template.Must(template.New("broken").Parse("{{.Unknown}}")) // will fail on execution

		err = gen.Parse("testdata")
		require.NoError(t, err)

		err = gen.Generate()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to execute template")
	})

	t.Run("format error", func(t *testing.T) {
		gen, err := New("status", "")
		require.NoError(t, err)

		// override template to generate invalid Go code
		origTmpl := enumTemplate
		defer func() { enumTemplate = origTmpl }()
		enumTemplate = template.Must(template.New("invalid").Parse("invalid go code"))

		err = gen.Parse("testdata")
		require.NoError(t, err)

		err = gen.Generate()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to format source")
	})
}

func TestParseSpecialCases(t *testing.T) {
	t.Run("empty const block", func(t *testing.T) {
		tmpDir := t.TempDir()
		err := os.WriteFile(filepath.Join(tmpDir, "empty.go"), []byte(`
package test
const (
)
`), 0o644)
		require.NoError(t, err)

		gen, err := New("status", "")
		require.NoError(t, err)

		err = gen.Parse(tmpDir)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "no const values found for type status")
	})

	t.Run("const without values", func(t *testing.T) {
		tmpDir := t.TempDir()
		err := os.WriteFile(filepath.Join(tmpDir, "no_values.go"), []byte(`
package test
const name string
`), 0o644)
		require.NoError(t, err)

		gen, err := New("status", "")
		require.NoError(t, err)

		err = gen.Parse(tmpDir)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "no const values found for type status")
	})
}

func TestSplitCamelCase(t *testing.T) {
	tests := []struct {
		input    string
		expected []string
	}{
		{"", []string{""}},
		{"status", []string{"status"}},
		{"internalIPAddress", []string{"internal", "IP", "Address"}},
		{"internalIP", []string{"internal", "IP"}},
		{"HTTP", []string{"HTTP"}},
		{"HTTPResponseCode", []string{"HTTP", "Response", "Code"}},
	}

	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			result := splitCamelCase(test.input)
			assert.Equal(t, test.expected, result)
		})
	}
}

func TestGetFileNameForType(t *testing.T) {
	tests := []struct {
		typeName string
		expected string
	}{
		{"status", "status_enum.go"},
		{"jobStatus", "job_status_enum.go"},
	}

	for _, test := range tests {
		t.Run(test.typeName, func(t *testing.T) {
			result := getFileNameForType(test.typeName)
			assert.Equal(t, test.expected, result)
		})
	}
}

func TestNegativeEnumValues(t *testing.T) {
	t.Run("negative integers", func(t *testing.T) {
		tmpDir := t.TempDir()

		// create enum with negative values
		enumFile := filepath.Join(tmpDir, "test.go")
		err := os.WriteFile(enumFile, []byte(`package test

type errorCode int

const (
	errorCodeNone    errorCode = -1
	errorCodeOK      errorCode = 0
	errorCodeBadRequest errorCode = 400
	errorCodeNotFound   errorCode = 404
)`), 0o644)
		require.NoError(t, err)

		gen, err := New("errorCode", tmpDir)
		require.NoError(t, err)

		err = gen.Parse(tmpDir)
		require.NoError(t, err)

		// verify negative value was parsed correctly
		assert.Equal(t, int64(-1), constVal(t, gen, "errorCodeNone"))
		assert.Equal(t, int64(0), constVal(t, gen, "errorCodeOK"))
		assert.Equal(t, int64(400), constVal(t, gen, "errorCodeBadRequest"))
		assert.Equal(t, int64(404), constVal(t, gen, "errorCodeNotFound"))

		err = gen.Generate()
		require.NoError(t, err)

		// verify generated code has correct values
		content, err := os.ReadFile(filepath.Join(tmpDir, "error_code_enum.go"))
		require.NoError(t, err)

		contentStr := string(content)
		assert.Contains(t, contentStr, "ErrorCodeNone       = ErrorCode{name: \"None\", value: -1}")
		assert.Contains(t, contentStr, "ErrorCodeOK         = ErrorCode{name: \"OK\", value: 0}")
		assert.Contains(t, contentStr, "ErrorCodeBadRequest = ErrorCode{name: \"BadRequest\", value: 400}")
		assert.Contains(t, contentStr, "ErrorCodeNotFound   = ErrorCode{name: \"NotFound\", value: 404}")
	})

	t.Run("invalid negative expression", func(t *testing.T) {
		tmpDir := t.TempDir()

		// create enum with an expression that has no integer value
		enumFile := filepath.Join(tmpDir, "test.go")
		err := os.WriteFile(enumFile, []byte(`package test

type status int

const (
	statusInvalid status = -"not_a_number"
	statusOK      status = 1
)`), 0o644)
		require.NoError(t, err)

		gen, err := New("status", tmpDir)
		require.NoError(t, err)

		err = gen.Parse(tmpDir)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to evaluate value of const statusInvalid")
	})
}

func TestUnderlyingTypePreservation(t *testing.T) {
	t.Run("uint8 type", func(t *testing.T) {
		tmpDir := t.TempDir()
		gen, err := New("status", tmpDir)
		require.NoError(t, err)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		// check that underlying type was captured
		assert.Equal(t, "uint8", gen.underlyingType)

		err = gen.Generate()
		require.NoError(t, err)

		content, err := os.ReadFile(filepath.Join(tmpDir, "status_enum.go"))
		require.NoError(t, err)

		// verify that the generated code uses uint8
		assert.Contains(t, string(content), "value uint8")
		assert.Contains(t, string(content), "func (e Status) Index() uint8")
		assert.NotContains(t, string(content), "value int\n") // should not have plain int
	})

	t.Run("uint16 type", func(t *testing.T) {
		tmpDir := t.TempDir()
		gen, err := New("uint16Type", tmpDir)
		require.NoError(t, err)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		assert.Equal(t, "uint16", gen.underlyingType)

		err = gen.Generate()
		require.NoError(t, err)

		content, err := os.ReadFile(filepath.Join(tmpDir, "uint16_type_enum.go"))
		require.NoError(t, err)

		assert.Contains(t, string(content), "value uint16")
		assert.Contains(t, string(content), "func (e Uint16Type) Index() uint16")
	})

	t.Run("int32 type", func(t *testing.T) {
		tmpDir := t.TempDir()
		gen, err := New("int32Type", tmpDir)
		require.NoError(t, err)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		assert.Equal(t, "int32", gen.underlyingType)

		err = gen.Generate()
		require.NoError(t, err)

		content, err := os.ReadFile(filepath.Join(tmpDir, "int32_type_enum.go"))
		require.NoError(t, err)

		assert.Contains(t, string(content), "value int32")
		assert.Contains(t, string(content), "func (e Int32Type) Index() int32")
		// check that values are correct (100, 101)
		assert.Contains(t, string(content), "value: 100")
		assert.Contains(t, string(content), "value: 101")
	})

	t.Run("byte type alias", func(t *testing.T) {
		tmpDir := t.TempDir()
		gen, err := New("byteType", tmpDir)
		require.NoError(t, err)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		// byte is an alias for uint8, but ast gives us "byte"
		assert.Equal(t, "byte", gen.underlyingType)

		err = gen.Generate()
		require.NoError(t, err)

		content, err := os.ReadFile(filepath.Join(tmpDir, "byte_type_enum.go"))
		require.NoError(t, err)

		assert.Contains(t, string(content), "value byte")
		assert.Contains(t, string(content), "func (e ByteType) Index() byte")
	})

	t.Run("rune type alias", func(t *testing.T) {
		tmpDir := t.TempDir()
		gen, err := New("runeType", tmpDir)
		require.NoError(t, err)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		// rune is an alias for int32, but ast gives us "rune"
		assert.Equal(t, "rune", gen.underlyingType)

		err = gen.Generate()
		require.NoError(t, err)

		content, err := os.ReadFile(filepath.Join(tmpDir, "rune_type_enum.go"))
		require.NoError(t, err)

		assert.Contains(t, string(content), "value rune")
		assert.Contains(t, string(content), "func (e RuneType) Index() rune")
		// check that values are correct ('A' = 65, 'B' = 66)
		assert.Contains(t, string(content), "value: 65")
		assert.Contains(t, string(content), "value: 66")
	})

	t.Run("default int type", func(t *testing.T) {
		tmpDir := t.TempDir()

		// create a test file without explicit type
		testFile := `package test
const (
	someUnknown = iota
	someActive
)
`
		err := os.WriteFile(filepath.Join(tmpDir, "test.go"), []byte(testFile), 0o644)
		require.NoError(t, err)

		gen, err := New("some", tmpDir)
		require.NoError(t, err)

		err = gen.Parse(tmpDir)
		require.NoError(t, err)

		// check that underlying type is empty (will default to int)
		assert.Empty(t, gen.underlyingType)

		err = gen.Generate()
		require.NoError(t, err)

		content, err := os.ReadFile(filepath.Join(tmpDir, "some_enum.go"))
		require.NoError(t, err)

		// verify that the generated code uses int as default
		assert.Contains(t, string(content), "value int")
		assert.Contains(t, string(content), "func (e Some) Index() int")
	})
}

func TestCaseInsensitiveParsing(t *testing.T) {
	tmpDir := t.TempDir()
	gen, err := New("status", tmpDir)
	require.NoError(t, err)

	err = gen.Parse("testdata")
	require.NoError(t, err)

	err = gen.Generate()
	require.NoError(t, err)

	content, err := os.ReadFile(filepath.Join(tmpDir, "status_enum.go"))
	require.NoError(t, err)

	// verify that parsing uses strings.ToLower for case-insensitive matching
	assert.Contains(t, string(content), "strings.ToLower(v)")

	// verify the parse map has lowercase keys
	assert.Contains(t, string(content), `"unknown":  StatusUnknown`)
	assert.Contains(t, string(content), `"active":   StatusActive`)
	assert.Contains(t, string(content), `"inactive": StatusInactive`)
	assert.Contains(t, string(content), `"blocked":  StatusBlocked`)
}

func TestGeneratedCodeUsesVariables(t *testing.T) {
	tmpDir := t.TempDir()
	gen, err := New("status", tmpDir)
	require.NoError(t, err)

	err = gen.Parse("testdata")
	require.NoError(t, err)

	err = gen.Generate()
	require.NoError(t, err)

	content, err := os.ReadFile(filepath.Join(tmpDir, "status_enum.go"))
	require.NoError(t, err)

	// verify that Values and Names are variables, not functions
	assert.Contains(t, string(content), "var StatusValues = []Status")
	assert.Contains(t, string(content), "var StatusNames = []string")

	// should NOT have function signatures
	assert.NotContains(t, string(content), "func StatusValues()")
	assert.NotContains(t, string(content), "func StatusNames()")

	// verify parse map is a variable
	assert.Contains(t, string(content), "var _statusParseMap = map[string]Status")
}

func TestGetterWithDifferentTypes(t *testing.T) {
	t.Run("getter with uint16", func(t *testing.T) {
		tmpDir := t.TempDir()
		gen, err := New("uint16Type", tmpDir)
		require.NoError(t, err)
		gen.SetGenerateGetter(true)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		err = gen.Generate()
		require.NoError(t, err)

		content, err := os.ReadFile(filepath.Join(tmpDir, "uint16_type_enum.go"))
		require.NoError(t, err)

		// verify getter uses uint16
		assert.Contains(t, string(content), "func GetUint16TypeByID(v uint16) (Uint16Type, error)")
	})

	t.Run("getter with int32", func(t *testing.T) {
		tmpDir := t.TempDir()
		gen, err := New("int32Type", tmpDir)
		require.NoError(t, err)
		gen.SetGenerateGetter(true)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		err = gen.Generate()
		require.NoError(t, err)

		content, err := os.ReadFile(filepath.Join(tmpDir, "int32_type_enum.go"))
		require.NoError(t, err)

		// verify getter uses int32
		assert.Contains(t, string(content), "func GetInt32TypeByID(v int32) (Int32Type, error)")
		// verify it has correct values
		assert.Contains(t, string(content), "case 100:")
		assert.Contains(t, string(content), "case 101:")
	})
}

func TestBinaryExpressionEdgeCases(t *testing.T) {
	t.Run("multiplication with iota", func(t *testing.T) {
		tmpDir := t.TempDir()
		gen, err := New("mulDivType", tmpDir)
		require.NoError(t, err)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		// check values
		assert.Equal(t, int64(0), constVal(t, gen, "mulDivTypeA"))
		assert.Equal(t, int64(2), constVal(t, gen, "mulDivTypeB"))
		assert.Equal(t, int64(4), constVal(t, gen, "mulDivTypeC"))
	})

	t.Run("right-side iota addition", func(t *testing.T) {
		tmpDir := t.TempDir()
		gen, err := New("rightIotaType", tmpDir)
		require.NoError(t, err)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		// check values
		assert.Equal(t, int64(10), constVal(t, gen, "rightIotaTypeX"))
		assert.Equal(t, int64(11), constVal(t, gen, "rightIotaTypeY"))
	})

	t.Run("subtraction with iota", func(t *testing.T) {
		tmpDir := t.TempDir()
		gen, err := New("subType", tmpDir)
		require.NoError(t, err)

		err = gen.Parse("testdata")
		require.NoError(t, err)

		// check values
		assert.Equal(t, int64(100), constVal(t, gen, "subTypeA"))
		assert.Equal(t, int64(99), constVal(t, gen, "subTypeB"))
		assert.Equal(t, int64(98), constVal(t, gen, "subTypeC"))
	})
}

func TestUnderscorePlaceholderConstants(t *testing.T) {
	// test that underscore placeholders are skipped
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	src := `package test
	type status int
	const (
		statusFirst = iota
		_  // skip this value
		statusSecond
		_  // skip this too
		statusThird
	)`
	require.NoError(t, os.WriteFile(testFile, []byte(src), 0o644))

	gen, err := New("status", "")
	require.NoError(t, err)
	err = gen.Parse(tmpDir)
	require.NoError(t, err)

	// check that underscore placeholders were skipped but iota still incremented
	assert.Equal(t, int64(0), constVal(t, gen, "statusFirst"))
	assert.Equal(t, int64(2), constVal(t, gen, "statusSecond")) // iota=2 (after _ at iota=1)
	assert.Equal(t, int64(4), constVal(t, gen, "statusThird"))  // iota=4 (after _ at iota=3)
	_, exists := gen.values["_"]
	assert.False(t, exists, "underscore should not be in values")
}

func TestDivisionOperationsWithIota(t *testing.T) {
	// test division operations
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	src := `package test
	type divType int
	const (
		divTypeA = iota / 2
		divTypeB
		divTypeC
		divTypeD
	)`
	require.NoError(t, os.WriteFile(testFile, []byte(src), 0o644))

	gen, err := New("divType", "")
	require.NoError(t, err)
	err = gen.Parse(tmpDir)
	require.NoError(t, err)

	// iota/2: 0/2=0, 1/2=0, 2/2=1, 3/2=1
	assert.Equal(t, int64(0), constVal(t, gen, "divTypeA"))
	assert.Equal(t, int64(0), constVal(t, gen, "divTypeB"))
	assert.Equal(t, int64(1), constVal(t, gen, "divTypeC"))
	assert.Equal(t, int64(1), constVal(t, gen, "divTypeD"))
}

func TestSubtractionWithIota(t *testing.T) {
	// test subtraction operations - both iota - N and N - iota
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	src := `package test
	type subType int
	const (
		subTypeA = 10 - iota  // 10 - 0 = 10
		subTypeB              // 10 - 1 = 9
		subTypeC              // 10 - 2 = 8
		subTypeD = iota - 1   // 3 - 1 = 2
		subTypeE              // 4 - 1 = 3
	)`
	require.NoError(t, os.WriteFile(testFile, []byte(src), 0o644))

	gen, err := New("subType", "")
	require.NoError(t, err)
	err = gen.Parse(tmpDir)
	require.NoError(t, err)

	assert.Equal(t, int64(10), constVal(t, gen, "subTypeA"))
	assert.Equal(t, int64(9), constVal(t, gen, "subTypeB"))
	assert.Equal(t, int64(8), constVal(t, gen, "subTypeC"))
	assert.Equal(t, int64(2), constVal(t, gen, "subTypeD"))
	assert.Equal(t, int64(3), constVal(t, gen, "subTypeE"))
}

func TestEmptyConstBlock(t *testing.T) {
	// test handling of empty const blocks
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	src := `package test
	type emptyType int
	const (
		// this const block has no values
	)
	const (
		emptyTypeFirst = iota
	)`
	require.NoError(t, os.WriteFile(testFile, []byte(src), 0o644))

	gen, err := New("emptyType", "")
	require.NoError(t, err)
	err = gen.Parse(tmpDir)
	require.NoError(t, err)

	assert.Equal(t, int64(0), constVal(t, gen, "emptyTypeFirst"))
}

func TestZeroBinaryExpression(t *testing.T) {
	// test a binary expression that evaluates to 0 without iota
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	src := `package test
	type zeroType int
	const (
		zeroTypeA = 5 - 5  // plain binary expr that equals 0
		zeroTypeB = iota   // should be 1
	)`
	require.NoError(t, os.WriteFile(testFile, []byte(src), 0o644))

	gen, err := New("zeroType", "")
	require.NoError(t, err)
	err = gen.Parse(tmpDir)
	require.NoError(t, err)

	assert.Equal(t, int64(0), constVal(t, gen, "zeroTypeA"))
	assert.Equal(t, int64(1), constVal(t, gen, "zeroTypeB"))
}

func TestDivisionByZeroInQUO(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	src := `package test
type divZero int
const (
	divZeroA = 10 / iota  // division by zero when iota=0
)
`
	require.NoError(t, os.WriteFile(testFile, []byte(src), 0o644))

	gen, err := New("divZero", "")
	require.NoError(t, err)
	err = gen.Parse(tmpDir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "division by zero")
}

func TestGenerateWriteFileError(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	src := `package test
type writeErr int
const (
	writeErrA = iota
	writeErrB
)
`
	require.NoError(t, os.WriteFile(testFile, []byte(src), 0o644))

	gen, err := New("writeErr", "/nonexistent/path/that/cannot/be/created/because/parent/does/not/exist")
	require.NoError(t, err)
	err = gen.Parse(tmpDir)
	require.NoError(t, err)

	err = gen.Generate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to create output directory")
}

func TestEmptyValueSpec(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	// create a const block with a name but without the type
	src := `package test
type emptySpec int
const (
	emptySpecA = iota
)
`
	require.NoError(t, os.WriteFile(testFile, []byte(src), 0o644))

	gen, err := New("emptySpec", "")
	require.NoError(t, err)
	err = gen.Parse(tmpDir)
	require.NoError(t, err)

	assert.Equal(t, int64(0), constVal(t, gen, "emptySpecA"))
}

func TestRightSideDivisionByIota(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	src := `package test
type divByIota int
const (
	divByIotaA = iota     // 0
	divByIotaB = 10 / iota  // 10/1 = 10
	divByIotaC              // 10/2 = 5
	divByIotaD              // 10/3 = 3
)
`
	require.NoError(t, os.WriteFile(testFile, []byte(src), 0o644))

	gen, err := New("divByIota", "")
	require.NoError(t, err)
	err = gen.Parse(tmpDir)
	require.NoError(t, err)

	assert.Equal(t, int64(0), constVal(t, gen, "divByIotaA"))
	assert.Equal(t, int64(10), constVal(t, gen, "divByIotaB"))
	assert.Equal(t, int64(5), constVal(t, gen, "divByIotaC"))
	assert.Equal(t, int64(3), constVal(t, gen, "divByIotaD"))
}

func TestWriteFilePermissionError(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	src := `package test
type perm int
const (
	permA = iota
	permB
)
`
	require.NoError(t, os.WriteFile(testFile, []byte(src), 0o644))

	// create a read-only directory
	readOnlyDir := filepath.Join(tmpDir, "readonly")
	require.NoError(t, os.MkdirAll(readOnlyDir, 0o755))

	gen, err := New("perm", readOnlyDir)
	require.NoError(t, err)
	err = gen.Parse(tmpDir)
	require.NoError(t, err)

	// make the directory read-only to cause write failure
	require.NoError(t, os.Chmod(readOnlyDir, 0o555))
	defer os.Chmod(readOnlyDir, 0o755) // restore permissions for cleanup

	err = gen.Generate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to write output file")
}

func TestParseConstBlockWithImportSpec(t *testing.T) {
	r := newConstResolver("test")
	r.addConstBlock(&ast.GenDecl{Tok: token.CONST, Specs: []ast.Spec{&ast.ImportSpec{}}})
	assert.Empty(t, r.matches)
}

func TestParseAliasComment(t *testing.T) {
	tests := []struct {
		name     string
		comment  string
		expected []string
	}{
		{"basic alias", "// enum:alias=rw", []string{"rw"}},
		{"multiple aliases", "// enum:alias=rw,read-write", []string{"rw", "read-write"}},
		{"with whitespace", "// enum:alias= rw , read-write ", []string{"rw", "read-write"}},
		{"empty value", "// enum:alias=", nil},
		{"only separators", "// enum:alias=,,", nil},
		{"empty between commas", "// enum:alias=a,,b", []string{"a", "b"}},
		{"no alias directive", "// some comment", nil},
		{"nil comment", "", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var comment *ast.CommentGroup
			if tt.comment != "" {
				comment = &ast.CommentGroup{
					List: []*ast.Comment{{Text: tt.comment}},
				}
			}
			result := parseAliasComment(comment)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestParseDocComment(t *testing.T) {
	tests := []struct {
		name     string
		comments []string
		expected string
	}{
		{
			name:     "nil comment group",
			comments: nil,
			expected: "",
		},
		{
			name:     "basic inline description",
			comments: []string{"// Should be first"},
			expected: "Should be first",
		},
		{
			name:     "strips leading space after //",
			comments: []string{"//  Should be first"},
			expected: "Should be first",
		},
		{
			name:     "description with parentheses",
			comments: []string{"// Should be first (alphabetically would be fourth)"},
			expected: "Should be first (alphabetically would be fourth)",
		},
		{
			name:     "enum directive only — returns empty",
			comments: []string{"// enum:alias=rw"},
			expected: "",
		},
		{
			name:     "empty comment text — returns empty",
			comments: []string{"//"},
			expected: "",
		},
		{
			name:     "multi-line description joined with space",
			comments: []string{"// First line", "// second line"},
			expected: "First line second line",
		},
		{
			name:     "directive line filtered, text line kept",
			comments: []string{"// My description", "// enum:alias=a,b"},
			expected: "My description",
		},
		{
			name:     "directive line first, text line kept",
			comments: []string{"// enum:alias=rw", "// Read-Write access level"},
			expected: "Read-Write access level",
		},
		{
			name: "directives of tools filtered, text kept",
			comments: []string{"// My description", "//", "//go:generate enum -type status", "//nolint:gosec", "//export status", "//nolint",
				"// nolint", "//nolint // not used"},
			expected: "My description",
		},
		{
			name:     "text without a space after // kept",
			comments: []string{"//My description", "//https://example.com", "//note: old", "//nolinter"},
			expected: "My description https://example.com note: old nolinter",
		},
		{
			name:     "single-line block comment",
			comments: []string{"/* Should be first */"},
			expected: "Should be first",
		},
		{
			name:     "multi-line block comment joined with space",
			comments: []string{"/*\n\tFirst line\n\n\tsecond line\n*/"},
			expected: "First line second line",
		},
		{
			name:     "directive line of a block comment filtered",
			comments: []string{"/* My description\n\tenum:alias=a,b */"},
			expected: "My description",
		},
		{
			name:     "stars before the lines of a block comment removed",
			comments: []string{"/**\n\t * First line\n\t *\n\t * enum:alias=a\n\t * *second* line\n\t */"},
			expected: "First line *second* line",
		},
		{
			name:     "star in a single-line block comment kept",
			comments: []string{"/* * matches all */"},
			expected: "* matches all",
		},
		{
			name:     "star of a line comment kept",
			comments: []string{"// * First line"},
			expected: "* First line",
		},
		{
			name:     "empty block comment",
			comments: []string{"/**/"},
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var comment *ast.CommentGroup
			if tt.comments != nil {
				list := make([]*ast.Comment, len(tt.comments))
				for i, c := range tt.comments {
					list[i] = &ast.Comment{Text: c}
				}
				comment = &ast.CommentGroup{List: list}
			}
			result := parseDocComment(comment)
			assert.Equal(t, tt.expected, result)
		})
	}
}

// a line break of a block comment made generation fail
func TestGenerateMultiLineBlockComment(t *testing.T) {
	gen, err := parseSrc(t, "status", `package test
type status int
const (
	/* the first
	   status */
	statusA status = iota
	statusB /* the second
	           status */
)
`)
	require.NoError(t, err)
	require.NoError(t, gen.Generate())

	content, err := os.ReadFile(filepath.Join(gen.Path, "status_enum.go"))
	require.NoError(t, err)
	assert.Contains(t, string(content), "\t// the first status\n\tStatusA = ")
	assert.Contains(t, string(content), "\t// the second status\n\tStatusB = ")
}

func TestParseWithAliases(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	src := `package test
type status int
const (
	statusActive status = iota // enum:alias=a,on
	statusInactive             // enum:alias=i,off
)
`
	require.NoError(t, os.WriteFile(testFile, []byte(src), 0o644))

	gen, err := New("status", "")
	require.NoError(t, err)
	err = gen.Parse(tmpDir)
	require.NoError(t, err)

	// verify aliases are extracted
	assert.Equal(t, []string{"a", "on"}, gen.values["statusActive"].aliases)
	assert.Equal(t, []string{"i", "off"}, gen.values["statusInactive"].aliases)
}

func TestParseWithoutAliases(t *testing.T) {
	// ensure backward compatibility - constants without aliases should have nil aliases
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	src := `package test
type status int
const (
	statusActive status = iota
	statusInactive
)
`
	require.NoError(t, os.WriteFile(testFile, []byte(src), 0o644))

	gen, err := New("status", "")
	require.NoError(t, err)
	err = gen.Parse(tmpDir)
	require.NoError(t, err)

	// verify no aliases
	assert.Nil(t, gen.values["statusActive"].aliases)
	assert.Nil(t, gen.values["statusInactive"].aliases)
}

func TestGenerateWithNamesInDifferentCase(t *testing.T) {
	generate := func(t *testing.T, first, second string) (dir string, err error) {
		t.Helper()
		dir = t.TempDir()
		src := "package test\n\ntype status int\n\nconst (\n\t" + first + " status = iota\n\tstatusOther\n\t" + second + "\n)\n"
		require.NoError(t, os.WriteFile(filepath.Join(dir, "test.go"), []byte(src), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module test\n\ngo 1.23\n"), 0o600))
		gen, err := New("status", dir)
		require.NoError(t, err)
		require.NoError(t, gen.Parse(dir))
		return dir, gen.Generate()
	}

	for _, names := range [][2]string{{"statusHttp", "statusHTTP"}, {"statusς", "statusΣ"}} {
		t.Run(names[0]+" and "+names[1], func(t *testing.T) {
			dir, err := generate(t, names[0], names[1])
			first, second := min(names[0], names[1]), max(names[0], names[1])
			require.EqualError(t, err, "names of "+first+" and "+second+" differ only in case")
			assert.NoFileExists(t, filepath.Join(dir, "status_enum.go"))
		})
	}

	t.Run("different keys for parsing", func(t *testing.T) {
		dir, err := generate(t, "statusß", "statusẞ")
		require.NoError(t, err)
		cmd := exec.Command("go", "vet", ".")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	})
}

func TestGenerateWithDuplicateAliases(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	src := `package test
type status int
const (
	statusA status = iota // enum:alias=x
	statusB               // enum:alias=x
)
`
	require.NoError(t, os.WriteFile(testFile, []byte(src), 0o644))

	gen, err := New("status", tmpDir)
	require.NoError(t, err)
	err = gen.Parse(tmpDir)
	require.NoError(t, err)

	err = gen.Generate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "duplicate alias")
	assert.Contains(t, err.Error(), "x")
}

func TestGenerateWithCanonicalConflict(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	src := `package test
type status int
const (
	statusActive status = iota // enum:alias=inactive
	statusInactive
)
`
	require.NoError(t, os.WriteFile(testFile, []byte(src), 0o644))

	gen, err := New("status", tmpDir)
	require.NoError(t, err)
	err = gen.Parse(tmpDir)
	require.NoError(t, err)

	err = gen.Generate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "conflicts with canonical")
}

func TestGenerateAliasesInParseMap(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	src := `package test
type status int
const (
	statusActive status = iota // enum:alias=a,on
	statusInactive             // enum:alias=i,off
)
`
	require.NoError(t, os.WriteFile(testFile, []byte(src), 0o644))

	gen, err := New("status", tmpDir)
	require.NoError(t, err)
	err = gen.Parse(tmpDir)
	require.NoError(t, err)

	err = gen.Generate()
	require.NoError(t, err)

	content, err := os.ReadFile(filepath.Join(tmpDir, "status_enum.go"))
	require.NoError(t, err)

	// verify parse map contains canonical names
	assert.Contains(t, string(content), `"active":`)
	assert.Contains(t, string(content), `"inactive":`)

	// verify parse map contains aliases
	assert.Contains(t, string(content), `"a":`)
	assert.Contains(t, string(content), `"on":`)
	assert.Contains(t, string(content), `"i":`)
	assert.Contains(t, string(content), `"off":`)

	// verify aliases point to correct enum values
	assert.Contains(t, string(content), `"a":        StatusActive`)
	assert.Contains(t, string(content), `"on":       StatusActive`)
	assert.Contains(t, string(content), `"i":        StatusInactive`)
	assert.Contains(t, string(content), `"off":      StatusInactive`)
}

func TestGenerateAliasAsWritten(t *testing.T) {
	gen, err := parseSrc(t, "status", `package test
type status int
const (
	statusA status = iota
	statusB // enum:alias=\x61,C:\temp,say "hi",вкл,👨‍💻,en cours
)
`)
	require.NoError(t, err)
	require.NoError(t, gen.Generate())
	content, err := os.ReadFile(filepath.Join(gen.Path, "status_enum.go"))
	require.NoError(t, err)
	for _, key := range []string{`"\\x61"`, `"c:\\temp"`, `"say \"hi\""`, `"вкл"`, "\"👨\u200d💻\"", "\"en\u00a0cours\""} {
		assert.Regexp(t, "\t"+regexp.QuoteMeta(key)+": +StatusB,\n", string(content))
	}
}

func TestGenerateNameOfImport(t *testing.T) {
	declared := func(name string) string {
		return "package test\ntype " + name + " int\nconst " + name + "A " + name + " = 1\n"
	}
	sql := func(g *Generator) { g.SetGenerateSQL(true) }
	bson := func(g *Generator) { g.SetGenerateBSON(true) }
	yaml := func(g *Generator) { g.SetGenerateYAML(true) }
	tests := []struct {
		name, typeName, src, taken string
		option                     func(*Generator)
	}{
		{name: "fmt", typeName: "fmt", src: declared("fmt"), taken: "fmt"},
		{name: "strings", typeName: "strings", src: declared("strings"), taken: "strings"},
		{name: "driver with sql", typeName: "driver", src: declared("driver"), option: sql, taken: "driver"},
		{name: "bson with bson", typeName: "bson", src: declared("bson"), option: bson, taken: "bson"},
		{name: "bsontype with bson", typeName: "bsontype", src: declared("bsontype"), option: bson, taken: "bsontype"},
		{name: "yaml with yaml", typeName: "yaml", src: declared("yaml"), option: yaml, taken: "yaml"},
		{name: "constant", typeName: "str", src: "package test\ntype str int\nconst strings str = 1\n", taken: "strings"},
		{name: "driver without sql", typeName: "driver", src: declared("driver")},
		{name: "yaml without yaml", typeName: "yaml", src: declared("yaml")},
		{name: "bson with sql and yaml", typeName: "bson", src: declared("bson"), option: func(g *Generator) { sql(g); yaml(g) }},
		{name: "type not declared", typeName: "fmt", src: "package test\nconst fmtA = 1\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gen, err := parseSrc(t, tt.typeName, tt.src)
			require.NoError(t, err)
			if tt.option != nil {
				tt.option(gen)
			}
			if tt.taken == "" {
				require.NoError(t, gen.Generate())
				return
			}
			require.EqualError(t, gen.Generate(), tt.taken+" is the name of a package the generated code imports, "+
				"rename it or generate into another directory")
			assert.NoFileExists(t, filepath.Join(gen.Path, tt.typeName+"_enum.go"))

			gen.Path = t.TempDir()
			require.NoError(t, gen.Generate(), "another directory")
		})
	}
}

func TestGenerateUseOfConstants(t *testing.T) {
	gen, err := parseSrc(t, "status", "package test\ntype status uint8\nconst (\n\tstatusA = 1\n\tstatusB status = 2\n"+
		"\tstatusC = uint8(3)\n\tstatusD = status(4)\n)\n")
	require.NoError(t, err)
	require.NoError(t, gen.Generate())
	content, err := os.ReadFile(filepath.Join(gen.Path, "status_enum.go"))
	require.NoError(t, err)
	for _, line := range []string{"var _ status = statusA", "var _ status = statusB",
		"var _ = [1]struct{}{}[int(status(statusC)-(3))]", "var _ = [1]struct{}{}[int(status(statusD)-(4))]"} {
		assert.Contains(t, string(content), line+"\n")
	}
}

func TestGenerateConstComments(t *testing.T) {
	tmpDir := t.TempDir()

	src := `package testpkg

type orderTest uint8

const (
	orderTestZero    orderTest = iota // Should be first (alphabetically would be fourth)
	orderTestAlpha                    // Should be second (alphabetically would be first)
	orderTestCharlie                  // Should be third (alphabetically would be third)
	orderTestBravo                    // Should be fourth (alphabetically would be second)
)
`
	err := os.WriteFile(filepath.Join(tmpDir, "order.go"), []byte(src), 0o600)
	require.NoError(t, err)

	gen, err := New("orderTest", tmpDir)
	require.NoError(t, err)
	require.NoError(t, gen.Parse(tmpDir))
	require.NoError(t, gen.Generate())

	content, err := os.ReadFile(filepath.Join(tmpDir, "order_test_enum.go"))
	require.NoError(t, err)
	out := string(content)

	// block comment still present
	assert.Contains(t, out, "// Public constants for orderTest values")

	// individual comments present
	assert.Contains(t, out, "// Should be first (alphabetically would be fourth)")
	assert.Contains(t, out, "// Should be second (alphabetically would be first)")
	assert.Contains(t, out, "// Should be third (alphabetically would be third)")
	assert.Contains(t, out, "// Should be fourth (alphabetically would be second)")

	// each comment appears before its constant (check relative positions)
	zeroCommentPos := strings.Index(out, "// Should be first (alphabetically would be fourth)")
	zeroConstPos := strings.Index(out, "OrderTestZero =")
	assert.Less(t, zeroCommentPos, zeroConstPos, "comment should appear before constant")

	alphaCommentPos := strings.Index(out, "// Should be second (alphabetically would be first)")
	alphaConstPos := strings.Index(out, "OrderTestAlpha =")
	assert.Less(t, alphaCommentPos, alphaConstPos, "comment should appear before constant")
}

func TestGenerateConstCommentsDocAboveFallback(t *testing.T) {
	tmpDir := t.TempDir()

	src := `package testpkg

type orderTest uint8

const (
	// The zero value — default when unset
	orderTestZero orderTest = iota
	// Alphabetically first but declared second
	orderTestAlpha
)
`
	err := os.WriteFile(filepath.Join(tmpDir, "order.go"), []byte(src), 0o600)
	require.NoError(t, err)

	gen, err := New("orderTest", tmpDir)
	require.NoError(t, err)
	require.NoError(t, gen.Parse(tmpDir))
	require.NoError(t, gen.Generate())

	content, err := os.ReadFile(filepath.Join(tmpDir, "order_test_enum.go"))
	require.NoError(t, err)
	out := string(content)

	assert.Contains(t, out, "// The zero value — default when unset")
	assert.Contains(t, out, "// Alphabetically first but declared second")
}

func TestGenerateConstCommentsInlineOverridesDoc(t *testing.T) {
	tmpDir := t.TempDir()

	src := `package testpkg

type orderTest uint8

const (
	// doc comment — should NOT appear
	orderTestZero orderTest = iota // inline comment wins
)
`
	err := os.WriteFile(filepath.Join(tmpDir, "order.go"), []byte(src), 0o600)
	require.NoError(t, err)

	gen, err := New("orderTest", tmpDir)
	require.NoError(t, err)
	require.NoError(t, gen.Parse(tmpDir))
	require.NoError(t, gen.Generate())

	content, err := os.ReadFile(filepath.Join(tmpDir, "order_test_enum.go"))
	require.NoError(t, err)
	out := string(content)

	assert.Contains(t, out, "// inline comment wins")
	assert.NotContains(t, out, "// doc comment")
}

func TestGenerateCommentOfSingleConst(t *testing.T) {
	gen, err := parseSrc(t, "status", `package test

type status int

// the first status
//
//lint:ignore U1000 used by the generated code
const statusA status = 1

// the second status
const statusB status = 2 // enum:alias=second

// not used
const statusC status = 3 // the third status

//nolint
const statusD status = 4

// the fifth status
const statusG status = 7 //nolint:gosec

// the list of the rest
const (
	statusE status = 5
	// the sixth status
	statusF status = 6
)
`)
	require.NoError(t, err)
	require.NoError(t, gen.Generate())
	content, err := os.ReadFile(filepath.Join(gen.Path, "status_enum.go"))
	require.NoError(t, err)
	_, vars, _ := strings.Cut(string(content), "// Public constants for status values\nvar (\n")
	vars, _, _ = strings.Cut(vars, "\n)\n")
	vars = regexp.MustCompile(` +=.*`).ReplaceAllString(vars, "")
	assert.Equal(t, "\t// the first status\n\tStatusA\n\t// the second status\n\tStatusB\n\t// the third status\n\tStatusC\n"+
		"\tStatusD\n\t// the fifth status\n\tStatusG\n\tStatusE\n\t// the sixth status\n\tStatusF", vars)
	assert.Regexp(t, `"second": +StatusB,`, string(content))
}

func TestGenerateNoCommentNoDiff(t *testing.T) {
	tmpDir := t.TempDir()

	src := `package testpkg

type status uint8

const (
	statusActive   status = iota
	statusInactive
)
`
	err := os.WriteFile(filepath.Join(tmpDir, "status.go"), []byte(src), 0o600)
	require.NoError(t, err)

	gen, err := New("status", tmpDir)
	require.NoError(t, err)
	require.NoError(t, gen.Parse(tmpDir))
	require.NoError(t, gen.Generate())

	content, err := os.ReadFile(filepath.Join(tmpDir, "status_enum.go"))
	require.NoError(t, err)
	out := string(content)

	// no individual doc comment lines in the var block
	varBlockStart := strings.Index(out, "// Public constants for status values")
	varBlockEnd := strings.Index(out, "// StatusValues contains")
	varBlock := out[varBlockStart:varBlockEnd]
	assert.NotContains(t, varBlock, "//\n", "var block should have no stray empty comment lines")
	assert.NotContains(t, varBlock, "\t//\n", "var block should have no stray empty comment lines")
	assert.Contains(t, out, "StatusActive")
	assert.Contains(t, out, "StatusInactive")
}

func TestGenerateAliasAndCommentCoexist(t *testing.T) {
	tmpDir := t.TempDir()

	src := `package testpkg

type status uint8

const (
	statusReadWrite status = iota // enum:alias=rw,read-write
	// Administrator access
	statusAdmin // enum:alias=adm
)
`
	err := os.WriteFile(filepath.Join(tmpDir, "status.go"), []byte(src), 0o600)
	require.NoError(t, err)

	gen, err := New("status", tmpDir)
	require.NoError(t, err)
	require.NoError(t, gen.Parse(tmpDir))
	require.NoError(t, gen.Generate())

	content, err := os.ReadFile(filepath.Join(tmpDir, "status_enum.go"))
	require.NoError(t, err)
	out := string(content)

	// aliases still work
	assert.Contains(t, out, `"rw":`)
	assert.Contains(t, out, `"read-write":`)
	assert.Contains(t, out, `"adm":`)

	// statusAdmin has doc comment
	assert.Contains(t, out, "// Administrator access")

	// no doc comment line before StatusReadWrite (directive-only inline → no comment emitted)
	assert.NotContains(t, out, "//\n\tStatusReadWrite =")
}

func TestGenerateLowerCaseWithMixedCaseAlias(t *testing.T) {
	// test that mixed-case aliases work with -lower flag
	// this was a bug: parse map keys are always lowercase but Parse() didn't normalize input
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	src := `package test
type permission int
const (
	permissionNone      permission = iota // enum:alias=n
	permissionReadWrite                   // enum:alias=RW,read-write
)
`
	require.NoError(t, os.WriteFile(testFile, []byte(src), 0o644))

	gen, err := New("permission", tmpDir)
	require.NoError(t, err)
	gen.SetLowerCase(true) // enable -lower flag
	err = gen.Parse(tmpDir)
	require.NoError(t, err)

	err = gen.Generate()
	require.NoError(t, err)

	content, err := os.ReadFile(filepath.Join(tmpDir, "permission_enum.go"))
	require.NoError(t, err)

	// verify generated parse function uses strings.ToLower
	assert.Contains(t, string(content), "strings.ToLower(v)")

	// verify aliases are stored lowercase in map
	assert.Contains(t, string(content), `"rw":`)
	assert.Contains(t, string(content), `"read-write":`)

	// verify parse function will handle mixed case input correctly by checking the template output
	// the parse function should always use strings.ToLower(v) for lookup
	assert.Contains(t, string(content), `_permissionParseMap[strings.ToLower(v)]`)
}

func TestGenerateReservedNames(t *testing.T) {
	tests := []struct {
		typeName, constant, publicName string
		getter                         bool
	}{
		{typeName: "status", constant: "status", publicName: "Status"},
		{typeName: "status", constant: "statusValues", publicName: "StatusValues"},
		{typeName: "status", constant: "statusNames", publicName: "StatusNames"},
		{typeName: "status", constant: "statusIter", publicName: "StatusIter"},
		{typeName: "p", constant: "parseP", publicName: "ParseP"},
		{typeName: "m", constant: "mustM", publicName: "MustM"},
		{typeName: "g", constant: "getGByID", publicName: "GetGByID", getter: true},
	}
	for _, tt := range tests {
		t.Run(tt.constant, func(t *testing.T) {
			gen, err := parseSrc(t, tt.typeName, "package test\nconst "+tt.constant+" = 1\n")
			require.NoError(t, err)
			gen.SetGenerateGetter(tt.getter)
			require.EqualError(t, gen.Generate(), "const "+tt.constant+" would become "+tt.publicName+
				", a name the generated code uses for another declaration")
			assert.NoFileExists(t, filepath.Join(gen.Path, tt.typeName+"_enum.go"))
		})
	}

	t.Run("other names", func(t *testing.T) {
		gen, err := parseSrc(t, "g", `package test
type g int
const (
	getGByID g = iota // free without the getter
	gParse
	gMust
	gvalues
)
`)
		require.NoError(t, err)
		require.NoError(t, gen.Generate())
		content, err := os.ReadFile(filepath.Join(gen.Path, "g_enum.go"))
		require.NoError(t, err)
		for _, name := range []string{"GetGByID", "GParse", "GMust", "Gvalues"} {
			assert.Regexp(t, `\t`+name+` += G\{`, string(content))
		}
	})
}
