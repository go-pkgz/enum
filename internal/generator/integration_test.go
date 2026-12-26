package generator

import (
	"bytes"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-pkgz/enum/internal/generator/testdata/integration"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/bson"
	"gopkg.in/yaml.v3"
	_ "modernc.org/sqlite"
)

// TestGeneratedFiles compares fresh output with the four committed files.
func TestGeneratedFiles(t *testing.T) {
	const (
		fixtures = "testdata/integration"
		examples = "../../_examples/status"
	)
	tests := []struct {
		dir, source, typeName, output string
		lower, getter, bson, yaml     bool
	}{
		{dir: fixtures, source: "status.go", typeName: "status", output: "status_enum.go", lower: true, bson: true, yaml: true},
		{dir: fixtures, source: "priority.go", typeName: "priority", output: "priority_enum.go", bson: true, yaml: true},
		{dir: examples, source: "status.go", typeName: "status", output: "status_enum.go", lower: true},
		{dir: examples, source: "status.go", typeName: "jobStatus", output: "job_status_enum.go", lower: true, getter: true},
	}
	for _, tt := range tests {
		t.Run(filepath.Base(tt.dir)+"/"+tt.typeName, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join(tt.dir, tt.source))
			require.NoError(t, err)
			gen, err := parseSrc(t, tt.typeName, string(src))
			require.NoError(t, err)
			gen.SetGenerateSQL(true)
			gen.SetLowerCase(tt.lower)
			gen.SetGenerateGetter(tt.getter)
			gen.SetGenerateBSON(tt.bson)
			gen.SetGenerateYAML(tt.yaml)
			require.NoError(t, gen.Generate())

			want, err := os.ReadFile(filepath.Join(tt.dir, tt.output))
			require.NoError(t, err)
			got, err := os.ReadFile(filepath.Join(gen.Path, tt.output))
			require.NoError(t, err)
			require.Equal(t, string(want), string(got))
		})
	}
}

// TestMongoDBIntegration verifies the generated BSON code, without MongoDB
func TestMongoDBIntegration(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	if os.Getenv("SKIP_MONGO_TEST") != "" {
		t.Skip("skipping MongoDB test")
	}

	type doc struct {
		Status integration.Status `bson:"status"`
	}
	want := doc{Status: integration.StatusActive}
	data, err := bson.Marshal(want)
	require.NoError(t, err)
	status, ok := bson.Raw(data).Lookup("status").StringValueOK()
	require.True(t, ok, "status should be stored as a BSON string")
	assert.Equal(t, "active", status)

	var got doc
	require.NoError(t, bson.Unmarshal(data, &got))
	assert.Equal(t, want, got)
}

// TestSQLIntegration tests SQL operations with SQLite
func TestSQLIntegration(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()

	var status integration.Status
	var priority integration.Priority
	row := db.QueryRow("SELECT ?, ?", integration.StatusActive, integration.PriorityHigh)
	require.NoError(t, row.Scan(&status, &priority))
	assert.Equal(t, integration.StatusActive, status)
	assert.Equal(t, integration.PriorityHigh, priority)

	var stored string
	require.NoError(t, db.QueryRow("SELECT ?", integration.PriorityHigh).Scan(&stored))
	assert.Equal(t, "High", stored)

	// priority starts at -1, so NULL must select the second entry
	require.NoError(t, db.QueryRow("SELECT NULL, NULL").Scan(&status, &priority))
	assert.Equal(t, integration.StatusUnknown, status)
	assert.Equal(t, integration.PriorityLow, priority)
}

// TestYAMLIntegration tests YAML marshaling
func TestYAMLIntegration(t *testing.T) {
	data, err := yaml.Marshal(integration.StatusActive)
	require.NoError(t, err)
	assert.Equal(t, "active\n", string(data))

	var status integration.Status
	require.NoError(t, yaml.Unmarshal(data, &status))
	assert.Equal(t, integration.StatusActive, status)
	require.ErrorContains(t, yaml.Unmarshal([]byte("not_a_valid_status"), &status), "invalid status")
}

// TestJSONIntegration tests JSON marshaling via TextMarshaler
func TestJSONIntegration(t *testing.T) {
	data, err := json.Marshal(integration.PriorityHigh)
	require.NoError(t, err)
	assert.Equal(t, `"High"`, string(data))

	var priority integration.Priority
	require.NoError(t, json.Unmarshal(data, &priority))
	assert.Equal(t, integration.PriorityHigh, priority)
	require.ErrorContains(t, json.Unmarshal([]byte(`"not_a_priority"`), &priority), "invalid priority")
}

// TestEnumGeneration tests various enum generation scenarios
func TestEnumGeneration(t *testing.T) {
	tests := []struct {
		name          string
		enumDef       string
		typeName      string
		wantBSON      bool
		wantSQL       bool
		wantYAML      bool
		wantLowerCase bool
	}{
		{
			name: "basic enum no features",
			enumDef: `package test
type color int
const (
	colorRed color = iota
	colorGreen
	colorBlue
)`,
			typeName: "color",
		},
		{
			name: "enum with BSON only",
			enumDef: `package test
type priority uint8
const (
	priorityLow priority = iota
	priorityMedium
	priorityHigh
)`,
			typeName: "priority",
			wantBSON: true,
		},
		{
			name: "enum with SQL only",
			enumDef: `package test
type state int32
const (
	stateInit state = iota
	stateRunning
	stateStopped
)`,
			typeName: "state",
			wantSQL:  true,
		},
		{
			name: "enum with lowercase names",
			enumDef: `package test
type mode uint
const (
	modeRead mode = iota
	modeWrite
	modeExecute
)`,
			typeName:      "mode",
			wantLowerCase: true,
		},
		{
			name: "enum with all features",
			enumDef: `package test
type level int
const (
	levelDebug level = iota
	levelInfo
	levelWarn
	levelError
)`,
			typeName:      "level",
			wantBSON:      true,
			wantSQL:       true,
			wantYAML:      true,
			wantLowerCase: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testDir := t.TempDir()

			// write enum definition
			enumFile := filepath.Join(testDir, "enum.go")
			err := os.WriteFile(enumFile, []byte(tt.enumDef), 0o644)
			require.NoError(t, err)

			// generate enum
			gen, err := New(tt.typeName, testDir)
			require.NoError(t, err)

			if tt.wantBSON {
				gen.SetGenerateBSON(true)
			}
			if tt.wantSQL {
				gen.SetGenerateSQL(true)
			}
			if tt.wantYAML {
				gen.SetGenerateYAML(true)
			}
			if tt.wantLowerCase {
				gen.SetLowerCase(true)
			}

			err = gen.Parse(testDir)
			require.NoError(t, err)

			err = gen.Generate()
			require.NoError(t, err)

			// verify generated file
			generatedFile := filepath.Join(testDir, tt.typeName+"_enum.go")
			require.FileExists(t, generatedFile)

			content, err := os.ReadFile(generatedFile)
			require.NoError(t, err)

			// check expected features
			if tt.wantBSON {
				assert.Contains(t, string(content), "MarshalBSONValue")
				assert.Contains(t, string(content), "UnmarshalBSONValue")
			} else {
				assert.NotContains(t, string(content), "MarshalBSONValue")
			}

			if tt.wantSQL {
				assert.Contains(t, string(content), "Value() (driver.Value")
				assert.Contains(t, string(content), "Scan(value interface{})")
			} else {
				assert.NotContains(t, string(content), "driver.Value")
			}

			if tt.wantYAML {
				assert.Contains(t, string(content), "MarshalYAML")
				assert.Contains(t, string(content), "UnmarshalYAML")
			} else {
				assert.NotContains(t, string(content), "MarshalYAML")
			}
		})
	}
}

// TestRuntimeIntegration tests the full pipeline: build binary → generate enums → test with real databases
func TestRuntimeIntegration(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	// skip in CI due to timeout issues with downloading dependencies
	if os.Getenv("CI") != "" {
		t.Skip("skipping runtime integration test in CI")
	}

	// 1. Build the enum binary
	binPath := filepath.Join(t.TempDir(), "enum")
	cmd := exec.Command("go", "build", "-o", binPath, "github.com/go-pkgz/enum")
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "failed to build enum binary: %s", output)

	// 2. Create a temp package for testing
	pkgDir := t.TempDir()

	// copy enum definitions from testdata
	statusSrc, err := os.ReadFile("testdata/integration/status.go")
	require.NoError(t, err)
	err = os.WriteFile(filepath.Join(pkgDir, "status.go"), statusSrc, 0o644)
	require.NoError(t, err)

	prioritySrc, err := os.ReadFile("testdata/integration/priority.go")
	require.NoError(t, err)
	err = os.WriteFile(filepath.Join(pkgDir, "priority.go"), prioritySrc, 0o644)
	require.NoError(t, err)

	// 3. Generate enums using the built binary
	// generate status enum
	cmd = exec.Command(binPath, "-type=status", "-lower", "-sql", "-bson", "-yaml")
	cmd.Dir = pkgDir
	output, err = cmd.CombinedOutput()
	require.NoError(t, err, "failed to generate status enum: %s", output)

	// generate priority enum
	cmd = exec.Command(binPath, "-type=priority", "-sql", "-bson", "-yaml")
	cmd.Dir = pkgDir
	output, err = cmd.CombinedOutput()
	require.NoError(t, err, "failed to generate priority enum: %s", output)

	// verify generated files exist
	require.FileExists(t, filepath.Join(pkgDir, "status_enum.go"))
	require.FileExists(t, filepath.Join(pkgDir, "priority_enum.go"))

	// 4. Create go.mod for the test package
	goModContent := []byte(`module testpkg

go 1.25

require (
	github.com/stretchr/testify v1.12.0
	go.mongodb.org/mongo-driver v1.17.9
	gopkg.in/yaml.v3 v3.0.1
	modernc.org/sqlite v1.56.0
	github.com/go-pkgz/testutils v0.6.0
)
`)
	err = os.WriteFile(filepath.Join(pkgDir, "go.mod"), goModContent, 0o644)
	require.NoError(t, err)

	// 5. Copy test file from testdata
	testContent, err := os.ReadFile("testdata/integration/enum_test.go")
	require.NoError(t, err)
	// only the temporary module depends on testutils/containers
	testContent = bytes.TrimPrefix(testContent, []byte("//go:build ignore"))
	err = os.WriteFile(filepath.Join(pkgDir, "enum_test.go"), testContent, 0o644)
	require.NoError(t, err)

	// 6. Run go mod tidy
	cmd = exec.Command("go", "mod", "tidy")
	cmd.Dir = pkgDir
	output, err = cmd.CombinedOutput()
	if err != nil {
		// it's ok if mod tidy fails due to network, as long as test runs
		t.Logf("go mod tidy output: %s", output)
	}

	// 7. Run the tests in the generated package
	cmd = exec.Command("go", "test", "-v", ".")
	cmd.Dir = pkgDir
	output, err = cmd.CombinedOutput()

	t.Logf("Test output:\n%s", output)

	if err != nil {
		t.Fatalf("Generated enum tests failed: %v", err)
	}

	// verify expected tests ran
	outputStr := string(output)
	require.Contains(t, outputStr, "PASS")
	require.Contains(t, outputStr, "TestGeneratedEnumWithMongoDB")
	require.Contains(t, outputStr, "TestGeneratedEnumWithSQL")
	require.Contains(t, outputStr, "TestGeneratedEnumWithYAML")
	require.Contains(t, outputStr, "TestGeneratedEnumWithJSON")
}

// TestRuntimeIntegrationErrors tests error cases in the generation pipeline
func TestRuntimeIntegrationErrors(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	// build the enum binary
	binPath := filepath.Join(t.TempDir(), "enum")
	cmd := exec.Command("go", "build", "-o", binPath, "github.com/go-pkgz/enum")
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "failed to build enum binary: %s", output)

	t.Run("missing type", func(t *testing.T) {
		pkgDir := t.TempDir()

		// create enum file
		writeErr := os.WriteFile(filepath.Join(pkgDir, "test.go"), []byte(`package test
type myenum int
const (
	myenumOne myenum = iota
)`), 0o644)
		require.NoError(t, writeErr)

		// try to generate non-existent type
		missingCmd := exec.Command(binPath, "-type=missing")
		missingCmd.Dir = pkgDir
		missingOutput, missingErr := missingCmd.CombinedOutput()
		require.Error(t, missingErr)
		require.Contains(t, string(missingOutput), "type missing")
	})

	t.Run("no constants", func(t *testing.T) {
		pkgDir := t.TempDir()

		// create enum without constants
		writeErr := os.WriteFile(filepath.Join(pkgDir, "test.go"), []byte(`package test
type empty int
`), 0o644)
		require.NoError(t, writeErr)

		// try to generate
		emptyCmd := exec.Command(binPath, "-type=empty")
		emptyCmd.Dir = pkgDir
		emptyOutput, emptyErr := emptyCmd.CombinedOutput()
		require.Error(t, emptyErr)
		require.Contains(t, string(emptyOutput), "no const values found")
	})

	t.Run("invalid type name", func(t *testing.T) {
		pkgDir := t.TempDir()

		// uppercase type name should fail
		invalidCmd := exec.Command(binPath, "-type=Status")
		invalidCmd.Dir = pkgDir
		invalidOutput, invalidErr := invalidCmd.CombinedOutput()
		require.Error(t, invalidErr)
		require.Contains(t, string(invalidOutput), "first letter must be lowercase")
	})
}

// TestAliasIntegration tests that generated enums with aliases work correctly
func TestAliasIntegration(t *testing.T) {
	testDir := t.TempDir()
	testFile := filepath.Join(testDir, "permission.go")
	src := `package test
type permission int
const (
	permissionNone      permission = iota // enum:alias=n
	permissionRead                        // enum:alias=r
	permissionWrite                       // enum:alias=w
	permissionReadWrite                   // enum:alias=rw,read-write
)
`
	err := os.WriteFile(testFile, []byte(src), 0o644)
	require.NoError(t, err)

	gen, err := New("permission", testDir)
	require.NoError(t, err)
	gen.SetLowerCase(true)

	err = gen.Parse(testDir)
	require.NoError(t, err)

	err = gen.Generate()
	require.NoError(t, err)

	// verify generated file exists
	content, err := os.ReadFile(filepath.Join(testDir, "permission_enum.go"))
	require.NoError(t, err)
	contentStr := string(content)

	// verify parse map contains canonical names
	assert.Contains(t, contentStr, `"none":`)
	assert.Contains(t, contentStr, `"read":`)
	assert.Contains(t, contentStr, `"write":`)
	assert.Contains(t, contentStr, `"readwrite":`)

	// verify parse map contains aliases
	assert.Contains(t, contentStr, `"n":`)
	assert.Contains(t, contentStr, `"r":`)
	assert.Contains(t, contentStr, `"w":`)
	assert.Contains(t, contentStr, `"rw":`)
	assert.Contains(t, contentStr, `"read-write":`)

	// verify generated code compiles (no duplicate map keys)
	// the generated map should have unique entries for each key
	assert.Equal(t, 1, strings.Count(contentStr, `"none":`), "canonical name 'none' should appear exactly once")
	assert.Equal(t, 1, strings.Count(contentStr, `"n":`), "alias 'n' should appear exactly once")
}

// TestErrorHandling tests various error conditions
func TestErrorHandling(t *testing.T) {
	t.Run("invalid enum type", func(t *testing.T) {
		testDir := t.TempDir()

		// write file without the requested type
		err := os.WriteFile(filepath.Join(testDir, "test.go"), []byte(`package test
type other int
const (
	otherOne other = iota
)`), 0o644)
		require.NoError(t, err)

		gen, err := New("missing", testDir)
		require.NoError(t, err)

		err = gen.Parse(testDir)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "type missing")
	})

	t.Run("no constants found", func(t *testing.T) {
		testDir := t.TempDir()

		// write type without constants
		err := os.WriteFile(filepath.Join(testDir, "test.go"), []byte(`package test
type empty int
`), 0o644)
		require.NoError(t, err)

		gen, err := New("empty", testDir)
		require.NoError(t, err)

		err = gen.Parse(testDir)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "no const values found")
	})
}

// NullableEnum wraps an enum for SQL NULL support
type NullableEnum struct {
	Enum  interface{ driver.Valuer }
	Valid bool
}

// Value implements driver.Valuer
func (n NullableEnum) Value() (driver.Value, error) {
	if !n.Valid {
		return nil, nil
	}
	return n.Enum.(driver.Valuer).Value()
}

// Scan implements sql.Scanner
func (n *NullableEnum) Scan(value any) error {
	if value == nil {
		n.Valid = false
		return nil
	}
	n.Valid = true
	// actual scanning would be delegated to the enum's Scan method
	return nil
}
