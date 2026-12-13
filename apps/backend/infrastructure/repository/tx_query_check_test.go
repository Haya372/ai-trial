package repository_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestRepositoriesRunTxQueriesOnlyInTransaction enforces ADR-047: a query
// that writes or takes a transaction-scoped lock must go through txQuerier,
// which refuses to fall back to the pool.
func TestRepositoriesRunTxQueriesOnlyInTransaction(t *testing.T) {
	sqlFiles, err := filepath.Glob("../../db/queries/*.sql")
	if err != nil {
		t.Fatalf("glob queries: %v", err)
	}
	if len(sqlFiles) == 0 {
		t.Fatal("no query files found")
	}
	sources := make(map[string]string, len(sqlFiles))
	for _, f := range sqlFiles {
		b, err := os.ReadFile(f) //nolint:gosec // f comes from a glob over the repository's own query files
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		sources[f] = string(b)
	}
	txQueries := txRequiredQueries(sources)
	if len(txQueries) == 0 {
		t.Fatal("no transaction-requiring queries found: the SQL parsing is broken")
	}

	goFiles, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob repository files: %v", err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, f := range goFiles {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", f, err)
		}
		files = append(files, parsed)
	}

	for _, v := range txQueryViolations(fset, files, txQueries) {
		t.Error(v)
	}
}

func TestTxRequiredQueries(t *testing.T) {
	src := `-- name: InsertThing :exec
INSERT INTO things (id) VALUES ($1);

-- name: FindThing :one
-- A comment saying FOR UPDATE or DELETE FROM must not count.
SELECT id FROM things WHERE id = $1;

-- name: UpdateThing :execrows
UPDATE things
SET name = $2
WHERE id = $1;

-- name: UpdateThingAliased :exec
UPDATE things AS t SET name = $2 WHERE t.id = $1;

-- name: UpdateQuotedThing :exec
UPDATE "things" SET name = $2 WHERE id = $1;

-- name: UpdateQualifiedQuotedThing :exec
UPDATE public."things" AS "t" SET name = $2 WHERE "t".id = $1;

-- name: UpdateOnlyThing :exec
UPDATE ONLY things t SET name = $2 WHERE t.id = $1;

-- name: DeleteThing :exec
DELETE
FROM things WHERE id = $1;

-- name: UpsertThing :exec
INSERT INTO things (id) VALUES ($1)
ON CONFLICT (id) DO UPDATE SET id = EXCLUDED.id;

-- name: DeleteViaCTE :many
WITH gone AS (DELETE FROM things WHERE id = $1 RETURNING id)
SELECT id FROM gone;

-- name: FindThingForUpdate :one
SELECT id FROM things WHERE id = $1 FOR UPDATE;

-- name: FindThingForUpdateOf :many
SELECT t.id FROM things t LEFT JOIN tags g ON g.thing_id = t.id FOR UPDATE OF t;

-- name: FindThingForNoKeyUpdate :one
SELECT id FROM things WHERE id = $1 FOR NO KEY UPDATE;

-- name: FindThingForShare :many
SELECT id FROM things WHERE id = ANY($1::uuid[]) FOR SHARE;

-- name: FindThingForKeyShare :one
SELECT id FROM things WHERE id = $1 FOR KEY SHARE;

-- name: LockName :exec
SELECT pg_advisory_xact_lock(hashtext($1::text));

-- name: LockNameShared :exec
SELECT pg_advisory_xact_lock_shared(hashtext($1::text));

-- name: TryLockName :one
SELECT pg_try_advisory_xact_lock(hashtext($1::text));

-- name: TryLockNameShared :one
SELECT pg_try_advisory_xact_lock_shared(hashtext($1::text));

-- name: LockThingsTable :exec
LOCK TABLE things IN SHARE ROW EXCLUSIVE MODE;

-- name: LockThingsTableShort :exec
LOCK things;

-- name: SessionLockName :exec
SELECT pg_advisory_lock(hashtext($1::text));

-- name: ClearThings :exec
TRUNCATE things;

-- name: FindThingWithDashesForUpdate :one
SELECT id FROM things WHERE note <> '--' AND name <> 'it''s' FOR UPDATE;

-- name: FindThingNamedDelete :many
SELECT id FROM things WHERE note = 'DELETE FROM things';

-- name: CountThings :one
SELECT COUNT(*) FROM things WHERE updated_at > $1;

-- name: SearchThings :many
WITH matched AS (SELECT id FROM things WHERE name ILIKE $1)
SELECT id FROM matched;
`
	got := txRequiredQueries(map[string]string{"things.sql": src})

	want := []string{
		"InsertThing", "UpdateThing", "UpdateThingAliased",
		"UpdateQuotedThing", "UpdateQualifiedQuotedThing", "UpdateOnlyThing", "DeleteThing", "UpsertThing", "DeleteViaCTE",
		"FindThingForUpdate", "FindThingForUpdateOf", "FindThingForNoKeyUpdate",
		"FindThingForShare", "FindThingForKeyShare", "LockName",
		"LockNameShared", "TryLockName", "TryLockNameShared", "LockThingsTable", "LockThingsTableShort",
		"ClearThings", "FindThingWithDashesForUpdate",
	}
	for _, name := range want {
		if !got[name] {
			t.Errorf("%s: expected to require a transaction", name)
		}
	}
	// A session-level advisory lock outlives the transaction, so it does not
	// need one.
	for _, name := range []string{"FindThing", "CountThings", "SearchThings", "SessionLockName", "FindThingNamedDelete"} {
		if got[name] {
			t.Errorf("%s: expected not to require a transaction", name)
		}
	}
	if len(got) != len(want) {
		t.Errorf("expected %d queries, got %d: %v", len(want), len(got), got)
	}
}

func TestTxQueryViolations(t *testing.T) {
	const (
		line2Insert = "thing.go:2: InsertThing"
		line7Insert = "thing.go:7: InsertThing"
	)

	txQueries := map[string]bool{"InsertThing": true, "FindThingForUpdate": true}

	tests := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "write through txQuerier",
			src: `func (r *thingRepository) Create(ctx context.Context) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return err
	}
	return q.InsertThing(ctx)
}`,
		},
		{
			name: "read through querier",
			src: `func (r *thingRepository) Find(ctx context.Context) error {
	_, err := r.querier(ctx).FindThing(ctx)
	return err
}`,
		},
		{
			name: "read through txQuerier",
			src: `func (r *thingRepository) Find(ctx context.Context) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return err
	}
	_, err = q.FindThing(ctx)
	return err
}`,
		},
		{
			name: "write through querier",
			src: `func (r *thingRepository) Create(ctx context.Context) error {
	return r.querier(ctx).InsertThing(ctx)
}`,
			want: []string{line2Insert},
		},
		{
			name: "lock through a variable bound to querier",
			src: `func (r *thingRepository) Find(ctx context.Context) error {
	q := r.querier(ctx)
	_, err := q.FindThingForUpdate(ctx)
	return err
}`,
			want: []string{"thing.go:3: FindThingForUpdate"},
		},
		{
			name: "write through a variable reassigned after txQuerier",
			src: `func (r *thingRepository) Create(ctx context.Context) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return err
	}
	q = r.querier(ctx)
	return q.InsertThing(ctx)
}`,
			want: []string{line7Insert},
		},
		{
			name: "write through txQuerier bound in another function",
			src: `func (r *thingRepository) Other(ctx context.Context) {
	q, _ := r.txQuerier(ctx)
	_ = q
}

func (r *thingRepository) Create(ctx context.Context) error {
	return q.InsertThing(ctx)
}`,
			want: []string{line7Insert},
		},
		{
			// Names are not resolved by scope: a name bound from both is
			// rejected everywhere in the function, valid uses included.
			name: "name bound from txQuerier and from a var declared from querier",
			src: `func (r *thingRepository) Create(ctx context.Context, tx bool) error {
	if tx {
		q, err := r.txQuerier(ctx)
		if err != nil {
			return err
		}
		return q.InsertThing(ctx)
	}
	{
		var q = r.querier(ctx)
		return q.InsertThing(ctx)
	}
}`,
			want: []string{line7Insert, "thing.go:11: InsertThing"},
		},
		{
			name: "write through a closure parameter shadowing a txQuerier variable",
			src: `func (r *thingRepository) Create(ctx context.Context) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return err
	}
	_ = q
	return func(q *query.Queries) error { return q.InsertThing(ctx) }(r.querier(ctx))
}`,
			want: []string{line7Insert},
		},
		{
			name: "write through a range variable shadowing a txQuerier variable",
			src: `func (r *thingRepository) Create(ctx context.Context, qs []*query.Queries) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return err
	}
	_ = q
	for _, q := range qs {
		if err := q.InsertThing(ctx); err != nil {
			return err
		}
	}
	return nil
}`,
			want: []string{"thing.go:8: InsertThing"},
		},
		{
			name: "write through a function parameter shadowed by a txQuerier variable",
			src: `func (r *thingRepository) save(ctx context.Context, q *query.Queries, tx bool) error {
	if tx {
		q, err := r.txQuerier(ctx)
		if err != nil {
			return err
		}
		_ = q
	}
	return q.InsertThing(ctx)
}`,
			want: []string{"thing.go:9: InsertThing"},
		},
		{
			name: "write through a named result shadowed by a txQuerier variable",
			src: `func (r *thingRepository) pick(ctx context.Context) (q *query.Queries, err error) {
	{
		q, err := r.txQuerier(ctx)
		_, _ = q, err
	}
	return q, q.InsertThing(ctx)
}`,
			want: []string{"thing.go:6: InsertThing"},
		},
		{
			name: "queries built outside querier and txQuerier",
			src: `func (r *thingRepository) Create(ctx context.Context) error {
	return query.New(r.pool).InsertThing(ctx)
}`,
			want: []string{"thing.go:2: query.New", "thing.go:2: pool", line2Insert},
		},
		{
			name: "write through a method value taken from querier",
			src: `func (r *thingRepository) Create(ctx context.Context) error {
	insert := r.querier(ctx).InsertThing
	return insert(ctx)
}`,
			want: []string{line2Insert},
		},
		{
			name: "write through a method value taken from txQuerier",
			src: `func (r *thingRepository) Create(ctx context.Context) error {
	q, err := r.txQuerier(ctx)
	if err != nil {
		return err
	}
	insert := q.InsertThing
	return insert(ctx)
}`,
		},
		{
			name: "write through the pool directly",
			src: `func (r *thingRepository) Purge(ctx context.Context) error {
	_, err := r.pool.Exec(ctx, "DELETE FROM things")
	return err
}`,
			want: []string{"thing.go:2: pool"},
		},
		{
			name: "connection taken from the context directly",
			src: `func (r *thingRepository) Purge(ctx context.Context) error {
	tx, _ := db.GetTx(ctx)
	_, err := tx.Exec(ctx, "DELETE FROM things")
	return err
}`,
			want: []string{"thing.go:2: db.GetTx"},
		},
		{
			name: "queries built inside querier and txQuerier",
			src: `func (r *baseRepository) querier(ctx context.Context) *query.Queries {
	if tx, ok := db.GetTx(ctx); ok {
		return query.New(tx)
	}
	return query.New(r.pool)
}

func (r *baseRepository) txQuerier(ctx context.Context) (*query.Queries, error) {
	tx, ok := db.GetTx(ctx)
	if !ok {
		return nil, errNoTransaction
	}
	return query.New(tx), nil
}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, "thing.go", "package repository; "+tt.src, 0)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			got := txQueryViolations(fset, []*ast.File{f}, txQueries)
			if len(got) != len(tt.want) {
				t.Fatalf("expected %d violations %v, got %v", len(tt.want), tt.want, got)
			}
			for i, w := range tt.want {
				if !strings.HasPrefix(got[i], w) {
					t.Errorf("violation %d: expected %q, got %q", i, w, got[i])
				}
			}
		})
	}
}

// sqlIdent matches a plain or double-quoted SQL identifier.
const sqlIdent = `("[^"]+"|\w+)`

var (
	sqlNameRe = regexp.MustCompile(`(?m)^--\s*name:\s*(\w+)\s+:\w+`)
	// String literals and comments in one alternation, so that whichever
	// starts first wins: "--" inside a literal is not a comment, and an
	// apostrophe inside a comment does not start a literal.
	sqlLiteralOrCommentRe = regexp.MustCompile(`'(?:[^']|'')*'|--[^\n]*`)
	// A data-modifying statement anywhere in the query, including one inside
	// a CTE; "UPDATE ... SET" keeps "FOR UPDATE" out of the match.
	sqlWriteRe = regexp.MustCompile(
		`(?i)\b(INSERT\s+INTO|DELETE\s+FROM|MERGE\s+INTO|TRUNCATE)\b|` +
			`\bUPDATE\s+(ONLY\s+)?` + sqlIdent + `(\.` + sqlIdent + `)*(\s+(AS\s+)?` + sqlIdent + `)?\s+SET\b`)
	// Locks released only when the transaction ends: outside one, they are
	// released as soon as the statement finishes and protect nothing.
	sqlTxLockRe = regexp.MustCompile(
		`(?i)\bFOR\s+(NO\s+KEY\s+)?UPDATE\b|\bFOR\s+(KEY\s+)?SHARE\b|` +
			`\bpg_(try_)?advisory_xact_lock(_shared)?\b|(^|;)\s*LOCK\s`)
)

// txRequiredQueries returns the names of the sqlc queries in sources (file
// name to content) that write or take a transaction-scoped lock.
func txRequiredQueries(sources map[string]string) map[string]bool {
	names := make(map[string]bool)
	for _, src := range sources {
		matches := sqlNameRe.FindAllStringSubmatchIndex(src, -1)
		for i, m := range matches {
			end := len(src)
			if i+1 < len(matches) {
				end = matches[i+1][0]
			}
			body := sqlLiteralOrCommentRe.ReplaceAllStringFunc(src[m[1]:end], func(tok string) string {
				if strings.HasPrefix(tok, "'") {
					return "''"
				}
				return ""
			})
			if sqlWriteRe.MatchString(body) || sqlTxLockRe.MatchString(body) {
				names[src[m[2]:m[3]]] = true
			}
		}
	}
	return names
}

// txQueryViolations reports each use of a query in txQueries whose receiver
// is not a variable bound by txQuerier in the same function, and each use of
// query.New, db.GetTx or the pool outside querier and txQuerier, sorted by
// position.
func txQueryViolations(fset *token.FileSet, files []*ast.File, txQueries map[string]bool) []string {
	type violation struct {
		pos token.Pos
		msg string
	}
	var found []violation
	report := func(pos token.Pos, msg string) {
		p := fset.Position(pos)
		found = append(found, violation{pos, fmt.Sprintf("%s:%d: %s", p.Filename, p.Line, msg)})
	}

	for _, f := range files {
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			bound := txQuerierVariables(fn)
			// Only these two may reach the pool, the context's transaction
			// and query.New.
			base := fn.Name.Name == "querier" || fn.Name.Name == "txQuerier"
			// Selectors are checked whether or not they are called, so that a
			// method value taken from a pool-backed querier is caught too.
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				// The pool runs every statement on its own; only querier may
				// fall back to it.
				if sel.Sel.Name == "pool" && !base {
					report(sel.Sel.Pos(), "pool must be used only in querier or txQuerier")
				}
				if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "query" && sel.Sel.Name == "New" && !base {
					report(sel.Sel.Pos(), "query.New must be called only in querier or txQuerier")
				}
				if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "db" && sel.Sel.Name == "GetTx" && !base {
					report(sel.Sel.Pos(), "db.GetTx must be called only in querier or txQuerier")
				}
				if !txQueries[sel.Sel.Name] {
					return true
				}
				if recv, ok := sel.X.(*ast.Ident); !ok || !bound[recv.Name] {
					report(sel.Sel.Pos(), sel.Sel.Name+
						" writes or locks, so call it on the result of txQuerier (ADR-047)")
				}
				return true
			})
		}
	}

	slices.SortFunc(found, func(a, b violation) int { return int(a.pos - b.pos) })
	msgs := make([]string, len(found))
	for i, v := range found {
		msgs[i] = v.msg
	}
	return msgs
}

// txQuerierVariables returns the variables in fn that are bound only from
// txQuerier: a name also bound by anything else (an assignment, a var
// declaration, a parameter or named result of fn or of a function literal,
// or a range variable, possibly shadowing in another scope) may hold a
// pool-backed querier.
func txQuerierVariables(fn *ast.FuncDecl) map[string]bool {
	fromTx := make(map[string]bool)
	fromOther := make(map[string]bool)
	bindFields := func(ft *ast.FuncType) {
		for _, list := range []*ast.FieldList{ft.Params, ft.Results} {
			if list == nil {
				continue
			}
			for _, field := range list.List {
				for _, id := range field.Names {
					fromOther[id.Name] = true
				}
			}
		}
	}
	bindFields(fn.Type)
	bind := func(names []ast.Expr, values []ast.Expr) {
		isTx := len(values) == 1 && isTxQuerierCall(values[0])
		for i, name := range names {
			id, ok := name.(*ast.Ident)
			if !ok {
				continue
			}
			if isTx && i == 0 {
				fromTx[id.Name] = true
			} else {
				fromOther[id.Name] = true
			}
		}
	}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			bind(n.Lhs, n.Rhs)
		case *ast.ValueSpec:
			names := make([]ast.Expr, len(n.Names))
			for i, id := range n.Names {
				names[i] = id
			}
			bind(names, n.Values)
		case *ast.RangeStmt:
			bind([]ast.Expr{n.Key, n.Value}, nil)
		case *ast.FuncLit:
			bindFields(n.Type)
		}
		return true
	})
	for name := range fromOther {
		delete(fromTx, name)
	}
	return fromTx
}

func isTxQuerierCall(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "txQuerier"
}
