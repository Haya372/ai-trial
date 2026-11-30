package handler_test

import (
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
)

// ルートのIntegration Testは1エンドポイント1ファイルに置く（docs/guidelines/test-guidelines.md）。
// このテストはその配置ルールを機械的に守らせるためのもの。

const (
	routeITSuffix    = "_route_integration_test.go"
	routeITHelper    = "testhelper_integration_test.go"
	routeITTestBegin = "TestRoute_"

	integrationBuildTag = "integration"
)

const (
	opCreateEvent = "CreateEvent"
	opUpdateEvent = "UpdateEvent"
	opGetMe       = "GetMe"

	legacySignupThenGetMeTest = "TestRoute_Signup_then_GetMe_returns_user"
)

// legacyRouteTests は operationId と異なる接頭辞を持つ既存テストと、置くべきファイルの operationId の対応表。
// テスト名を変えずにファイルを再編したために残っている。接頭辞ではなく完全一致で照合し、新しいテストを旧名で追加できないようにする。
var legacyRouteTests = map[string]string{
	legacySignupThenGetMeTest:                                       opGetMe,
	"TestRoute_PostEvent_offsetDatetime_returns400":                 opCreateEvent,
	"TestRoute_PostEvent_utcDatetime_returns201":                    opCreateEvent,
	"TestRoute_PostEvent_withRecurrence_Daily_Count3_returns201":    opCreateEvent,
	"TestRoute_PostEvent_withRecurrence_InvalidTimezone_returns400": opCreateEvent,
	"TestRoute_PutEvent_withoutSession_returns401":                  opUpdateEvent,
	"TestRoute_PutEvent_updatesOwnEvent_returns200":                 opUpdateEvent,
	"TestRoute_PutEvent_invalidDateRange_returns400":                opUpdateEvent,
	"TestRoute_PutEvent_nonExistentEvent_returns404":                opUpdateEvent,
	"TestRoute_PutEvent_otherUsersEvent_returns404":                 opUpdateEvent,
	"TestRoute_PutEvent_pastEvent_canBeUpdated":                     opUpdateEvent,
	"TestRoute_PutEvent_offsetDatetime_returns400":                  opUpdateEvent,
	"TestRoute_PutEvent_utcDatetimeWithMilliseconds_returns200":     opUpdateEvent,
}

var upperBoundary = regexp.MustCompile(`([a-z0-9])([A-Z])`)

func toSnakeCase(s string) string {
	return strings.ToLower(upperBoundary.ReplaceAllString(s, "${1}_${2}"))
}

// operationIDsByFileName は「期待するITファイル名 → operationId」を返す。
func operationIDsByFileName() map[string]string {
	iface := reflect.TypeFor[api.ServerInterface]()
	m := make(map[string]string, iface.NumMethod())
	for method := range iface.Methods() {
		m[toSnakeCase(method.Name)+routeITSuffix] = method.Name
	}
	return m
}

func belongsToOperation(testName, op string) bool {
	if legacyOp, ok := legacyRouteTests[testName]; ok {
		return legacyOp == op
	}
	return strings.HasPrefix(testName, routeITTestBegin+op+"_")
}

func testFuncNames(f *ast.File) []string {
	var names []string
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && strings.HasPrefix(fn.Name.Name, "Test") {
			names = append(names, fn.Name.Name)
		}
	}
	return names
}

// hasIntegrationBuildTag は、ファイルの //go:build 制約が integration タグを参照しているかを返す。
// ファイル名を問わずタグで判定し、名前を変えたファイルで配置ルールを回避できないようにする。
func hasIntegrationBuildTag(f *ast.File) bool {
	for _, cg := range f.Comments {
		if cg.Pos() >= f.Package {
			break
		}
		for _, c := range cg.List {
			expr, err := constraint.Parse(c.Text)
			if err != nil {
				continue
			}
			found := false
			expr.Eval(func(tag string) bool {
				found = found || tag == integrationBuildTag
				return true
			})
			if found {
				return true
			}
		}
	}
	return false
}

// routeITLayoutViolations は、パッケージ内のテストファイル（ファイル名 → ソース）のうち
// 統合テストのファイルを検査し、配置ルールの違反を返す。ops は operationIDsByFileName の戻り値。
func routeITLayoutViolations(sources map[string]string, ops map[string]string) ([]string, error) {
	fset := token.NewFileSet()
	files := make(map[string]*ast.File, len(sources))
	for name, src := range sources {
		f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution|parser.ParseComments)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", name, err)
		}
		if strings.HasSuffix(name, "_integration_test.go") || hasIntegrationBuildTag(f) {
			files[name] = f
		}
	}

	var violations []string
	for _, name := range slices.Sorted(maps.Keys(files)) {
		tests := testFuncNames(files[name])

		if name == routeITHelper {
			for _, test := range tests {
				if test != "TestMain" {
					violations = append(violations,
						fmt.Sprintf("%s: move %s to the integration test file of its endpoint", name, test))
				}
			}
			continue
		}

		op, ok := ops[name]
		if !ok {
			violations = append(violations, fmt.Sprintf(
				"%s: name the file <snake_case operationId>%s (put shared helpers in %s)",
				name, routeITSuffix, routeITHelper))
			continue
		}
		for _, test := range tests {
			if !belongsToOperation(test, op) {
				violations = append(violations, fmt.Sprintf(
					"%s: %s must start with %s%s_ and live in the file of the endpoint it tests",
					name, test, routeITTestBegin, op))
			}
		}
	}
	return append(violations, misplacedHelperViolations(files)...), nil
}

// misplacedHelperViolations は、エンドポイントのファイルに定義したヘルパー（関数・型・変数・定数）を
// 別のファイルから参照している箇所を返す。2ファイル以上で使うヘルパーは routeITHelper に置く。
func misplacedHelperViolations(files map[string]*ast.File) []string {
	definedIn := map[string]string{}
	for name, f := range files {
		if name == routeITHelper {
			continue
		}
		for _, helper := range topLevelHelperNames(f) {
			definedIn[helper] = name
		}
	}

	var violations []string
	for _, name := range slices.Sorted(maps.Keys(files)) {
		for _, ref := range referencedIdents(files[name]) {
			if def, ok := definedIn[ref]; ok && def != name {
				violations = append(violations, fmt.Sprintf(
					"%s: %s is defined in %s; move it to %s to share it", name, ref, def, routeITHelper))
			}
		}
	}
	return violations
}

func topLevelHelperNames(f *ast.File) []string {
	var names []string
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil && !strings.HasPrefix(d.Name.Name, "Test") {
				names = append(names, d.Name.Name)
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch spec := spec.(type) {
				case *ast.TypeSpec:
					names = append(names, spec.Name.Name)
				case *ast.ValueSpec:
					for _, n := range spec.Names {
						names = append(names, n.Name)
					}
				}
			}
		}
	}
	return names
}

// referencedIdents は、ファイル内で参照している識別子を重複なしで返す。
// セレクタの右側（x.name）と構造体のフィールド名は、パッケージレベルの宣言を指さないので除く。
func referencedIdents(f *ast.File) []string {
	seen := map[string]bool{}
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			ast.Inspect(n.X, visit)
			return false
		case *ast.Field:
			if n.Type != nil {
				ast.Inspect(n.Type, visit)
			}
			return false
		case *ast.Ident:
			seen[n.Name] = true
		}
		return true
	}
	for _, d := range f.Decls {
		ast.Inspect(d, visit)
	}
	return slices.Sorted(maps.Keys(seen))
}

func TestRouteIntegrationTests_areSplitOneFilePerEndpoint(t *testing.T) {
	pkgDir := os.DirFS(".")
	paths, err := fs.Glob(pkgDir, "*_test.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	sources := make(map[string]string, len(paths))
	for _, p := range paths {
		b, err := fs.ReadFile(pkgDir, p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		sources[p] = string(b)
	}
	if _, ok := sources[routeITHelper]; !ok {
		t.Fatalf("%s not found", routeITHelper)
	}

	violations, err := routeITLayoutViolations(sources, operationIDsByFileName())
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range violations {
		t.Error(v)
	}
}

func layoutViolationsOf(t *testing.T, sources map[string]string) []string {
	t.Helper()
	violations, err := routeITLayoutViolations(sources, operationIDsByFileName())
	if err != nil {
		t.Fatal(err)
	}
	return violations
}

func TestRouteITLayoutViolations_selectsFilesByIntegrationBuildTag(t *testing.T) {
	const tagged = "//go:build integration\n\npackage handler_test\n\nfunc TestRoute_CreateEvent_x(t *testing.T) {}\n"
	const untagged = "package handler_test\n\nfunc TestRoute_CreateEvent_x(t *testing.T) {}\n"

	cases := []struct {
		name          string
		file          string
		src           string
		wantViolation bool
	}{
		{"taggedFileWithOtherName", "create_event_route_it_test.go", tagged, true},
		{"taggedFileWithIntegrationName", "create_event_route_integration_test.go", tagged, false},
		{"untaggedUnitTest", "event_test.go", untagged, false},
		{"untaggedFileWithIntegrationName", "foo_integration_test.go", untagged, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			violations := layoutViolationsOf(t, map[string]string{c.file: c.src})
			if got := len(violations) > 0; got != c.wantViolation {
				t.Errorf("violations = %v, wantViolation %v", violations, c.wantViolation)
			}
		})
	}
}

func TestRouteITLayoutViolations_helperUsedFromAnotherFile(t *testing.T) {
	const header = "//go:build integration\n\npackage handler_test\n\n"
	const createEvent = header + `
type eventFixture struct{ id string }

func postEventHelper() eventFixture { return eventFixture{} }

func TestRoute_CreateEvent_x(t *testing.T) { _ = postEventHelper() }
`
	updateEventTest := func(body string) string {
		return header + "func TestRoute_UpdateEvent_x(t *testing.T) { " + body + " }\n"
	}
	cases := []struct {
		name          string
		updateEvent   string
		wantViolation bool
	}{
		{"callsHelperOfAnotherFile", updateEventTest("_ = postEventHelper()"), true},
		{"usesTypeOfAnotherFile", updateEventTest("var f eventFixture; _ = f"), true},
		{"selectorWithSameName", updateEventTest("var s struct{ postEventHelper int }; _ = s.postEventHelper"), false},
		{"usesOnlySharedHelper", updateEventTest("setupRouteTest(t)"), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			violations := layoutViolationsOf(t, map[string]string{
				routeITHelper:                            header + "func setupRouteTest(t *testing.T) {}\n",
				"create_event_route_integration_test.go": createEvent,
				"update_event_route_integration_test.go": c.updateEvent,
			})
			if got := len(violations) > 0; got != c.wantViolation {
				t.Errorf("violations = %v, wantViolation %v", violations, c.wantViolation)
			}
		})
	}
}

func TestBelongsToOperation(t *testing.T) {
	cases := []struct {
		test string
		op   string
		want bool
	}{
		{"TestRoute_UpdateEvent_singleScope_detachesOccurrence", opUpdateEvent, true},
		{"TestRoute_UpdateEvent_singleScope_detachesOccurrence", opCreateEvent, false},
		{"TestRoute_UpdateEventShare_x", opUpdateEvent, false},
		{"TestUpdateEvent_x", opUpdateEvent, false},
		{"TestRoute_PutEvent_withoutSession_returns401", opUpdateEvent, true},
		{"TestRoute_PutEvent_newCase_returns200", opUpdateEvent, false},
		{legacySignupThenGetMeTest, opGetMe, true},
		{legacySignupThenGetMeTest, "Signup", false},
	}
	for _, c := range cases {
		if got := belongsToOperation(c.test, c.op); got != c.want {
			t.Errorf("belongsToOperation(%q, %q) = %v, want %v", c.test, c.op, got, c.want)
		}
	}
}

func TestToSnakeCase(t *testing.T) {
	cases := map[string]string{
		opGetMe:                "get_me",
		"CreateEventShare":     "create_event_share",
		"RequestPasswordReset": "request_password_reset",
		"Signup":               "signup",
	}
	for in, want := range cases {
		if got := toSnakeCase(in); got != want {
			t.Errorf("toSnakeCase(%q) = %q, want %q", in, got, want)
		}
	}
}
