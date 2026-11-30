package handler_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"regexp"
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

func testFuncNames(t *testing.T, path string) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	var names []string
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && strings.HasPrefix(fn.Name.Name, "Test") {
			names = append(names, fn.Name.Name)
		}
	}
	return names
}

func belongsToOperation(testName, op string) bool {
	if legacyOp, ok := legacyRouteTests[testName]; ok {
		return legacyOp == op
	}
	return strings.HasPrefix(testName, routeITTestBegin+op+"_")
}

func TestRouteIntegrationTests_areSplitOneFilePerEndpoint(t *testing.T) {
	files, err := filepath.Glob("*_integration_test.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("no integration test files found")
	}
	ops := operationIDsByFileName()

	for _, file := range files {
		names := testFuncNames(t, file)

		if file == routeITHelper {
			for _, name := range names {
				if name != "TestMain" {
					t.Errorf("%s: move %s to the integration test file of its endpoint", file, name)
				}
			}
			continue
		}

		op, ok := ops[file]
		if !ok {
			t.Errorf("%s: name the file <snake_case operationId>%s (put shared helpers in %s)",
				file, routeITSuffix, routeITHelper)
			continue
		}
		for _, name := range names {
			if !belongsToOperation(name, op) {
				t.Errorf("%s: %s must start with %s%s_ and live in the file of the endpoint it tests",
					file, name, routeITTestBegin, op)
			}
		}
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
