package postgres

import (
	contractsdriver "github.com/gradii/framework/contracts/database/driver"
	contractsquery "github.com/gradii/framework/contracts/database/query"
	querybuilder "github.com/gradii/framework/database/query"
	"github.com/gradii/framework/database/query/core"
	"github.com/stretchr/testify/require"
	"sync"
	"testing"
)

func TestQueryGrammarPostgresSQL(t *testing.T) {
	for _, test := range []struct {
		name     string
		build    func(*querybuilder.Builder) *querybuilder.Builder
		sql      string
		bindings []any
	}{
		{"JSON time", func(b *querybuilder.Builder) *querybuilder.Builder {
			return b.WhereTime("payload->time", ">=", "22:00")
		}, `select * from "pre_users" where ("payload"->>'time')::time >= ?`, []any{"22:00"}},
		{"JSON exists operator", func(b *querybuilder.Builder) *querybuilder.Builder { return b.Where("payload", "?", "name") }, `select * from "pre_users" where "payload" ?? ?`, []any{"name"}},
		{"case insensitive like", func(b *querybuilder.Builder) *querybuilder.Builder {
			return b.WhereLike("name", "a%", false, core.BooleanAnd, false)
		}, `select * from "pre_users" where "name"::text ilike ?`, []any{"a%"}},
		{"fulltext default to_tsvector", func(b *querybuilder.Builder) *querybuilder.Builder {
			return b.WhereFullText([]string{"body"}, "laravel", nil, core.BooleanAnd)
		}, `select * from "pre_users" where (to_tsvector('english', "body")) @@ plainto_tsquery('english', ?)`, []any{"laravel"}},
		{"fulltext vector flag bare", func(b *querybuilder.Builder) *querybuilder.Builder {
			return b.WhereFullText([]string{"search"}, "laravel", []string{"vector"}, core.BooleanAnd)
		}, `select * from "pre_users" where ("search") @@ plainto_tsquery('english', ?)`, []any{"laravel"}},
		{"fulltext vector:true multi-column websearch", func(b *querybuilder.Builder) *querybuilder.Builder {
			return b.WhereFullText([]string{"search_a", "search_b"}, "laravel", []string{"vector:true", "language:spanish", "mode:websearch"}, core.BooleanAnd)
		}, `select * from "pre_users" where ("search_a" || "search_b") @@ websearch_to_tsquery('spanish', ?)`, []any{"laravel"}},
		{"fulltext vector=true", func(b *querybuilder.Builder) *querybuilder.Builder {
			return b.WhereFullText([]string{"search"}, "laravel", []string{"vector=true"}, core.BooleanAnd)
		}, `select * from "pre_users" where ("search") @@ plainto_tsquery('english', ?)`, []any{"laravel"}},
		{"fulltext vector:1", func(b *querybuilder.Builder) *querybuilder.Builder {
			return b.WhereFullText([]string{"search"}, "laravel", []string{"vector:1"}, core.BooleanAnd)
		}, `select * from "pre_users" where ("search") @@ plainto_tsquery('english', ?)`, []any{"laravel"}},
		{"fulltext vector:false keeps to_tsvector", func(b *querybuilder.Builder) *querybuilder.Builder {
			return b.WhereFullText([]string{"search"}, "laravel", []string{"vector:false"}, core.BooleanAnd)
		}, `select * from "pre_users" where (to_tsvector('english', "search")) @@ plainto_tsquery('english', ?)`, []any{"laravel"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			b := test.build(querybuilder.NewBuilder(NewQueryGrammar("pre_")).From("users", ""))
			require.Equal(t, test.sql, b.ToSQL())
			require.Equal(t, test.bindings, b.GetBindings())
		})
	}
	b := querybuilder.NewBuilder(NewQueryGrammar("pre_")).From("users", "")
	sql, bindings := b.ToInsertGetIdSQL([]map[string]any{{"name": "a"}}, "user_id")
	require.Equal(t, `insert into "pre_users" ("name") values (?) returning "user_id"`, sql)
	require.Equal(t, []any{"a"}, bindings)
}
func TestPostgresQueryProcessorMetadata(t *testing.T) {
	processor := NewQueryProcessor()
	columns := processor.ProcessColumns([]contractsquery.Row{{"name": "identity", "identity": "a", "nullable": false}, {"name": "stored", "generated": "s", "default": "length(name)", "nullable": true}, {"name": "virtual", "generated": "v", "default": "length(name)"}})
	require.Equal(t, true, columns[0]["auto_increment"])
	require.Nil(t, columns[1]["default"])
	require.Equal(t, contractsquery.Row{"type": "stored", "expression": "length(name)"}, columns[1]["generation"])
	require.Equal(t, contractsquery.Row{"type": "virtual", "expression": "length(name)"}, columns[2]["generation"])
}
func TestPostgresLiteralEscaping(t *testing.T) {
	for _, test := range []struct {
		value  any
		binary bool
		want   string
	}{{true, false, "true"}, {false, false, "false"}, {[]byte{0, 255}, true, `'\x00ff'::bytea`}, {`a\b'c`, false, `'a\b''c'`}} {
		sql, err := NewDialect().Escape(test.value, test.binary)
		require.NoError(t, err)
		require.Equal(t, test.want, sql)
	}
}

func TestPostgresRawSQLRestoresJSONOperators(t *testing.T) {
	require.Equal(t, `select * from "users" where "roles" ? 'admin'`,
		NewQueryGrammar("").SubstituteBindingsIntoRawSQL(`select * from "users" where "roles" ?? ?`, []any{"admin"}))
}

func TestPostgresCompileTruncateAndWithCascadeOnTruncate(t *testing.T) {
	base := NewQueryGrammar("pre_")
	base.SetEscaper(func(value any, _ bool) string { return "'escaped'" })

	defaultBuilder := querybuilder.NewBuilder(base).From("users", "")
	require.Equal(t, []core.Statement{{SQL: `truncate "pre_users" restart identity cascade`}}, base.CompileTruncate(defaultBuilder))

	noCascade := base.WithCascadeOnTruncate(false)
	require.Equal(t, []core.Statement{{SQL: `truncate "pre_users" restart identity`}}, noCascade.CompileTruncate(defaultBuilder))
	// Original grammar must remain unmutated.
	require.Equal(t, []core.Statement{{SQL: `truncate "pre_users" restart identity cascade`}}, base.CompileTruncate(defaultBuilder))

	reEnabled := noCascade.WithCascadeOnTruncate(true)
	require.Equal(t, []core.Statement{{SQL: `truncate "pre_users" restart identity cascade`}}, reEnabled.CompileTruncate(defaultBuilder))
	require.Equal(t, []core.Statement{{SQL: `truncate "pre_users" restart identity`}}, noCascade.CompileTruncate(defaultBuilder))

	// Cloned grammar preserves prefix, escaper, and Postgres dialect dispatch.
	require.Equal(t, `"payload"->>'key'`, noCascade.Wrap("payload->key"))
	require.Equal(t, `select 'escaped'`, noCascade.SubstituteBindingsIntoRawSQL("select ?", []any{"x"}))

	// Connection config truncate_cascade=false vs default true through Postgres.Dialect().NewQueryGrammar.
	drvDefault := NewPostgres(configValues{values: map[string]any{}}, nil, nil, "pg")
	gDefault := drvDefault.Dialect().NewQueryGrammar(contractsdriver.GrammarOptions{Prefix: "p_"})
	qDefault := querybuilder.NewBuilder(gDefault).From("items", "")
	require.Equal(t, []core.Statement{{SQL: `truncate "p_items" restart identity cascade`}}, gDefault.CompileTruncate(qDefault))

	drvNoCascade := NewPostgres(configValues{values: map[string]any{
		"database.connections.pg.truncate_cascade": false,
	}}, nil, nil, "pg")
	gNoCascade := drvNoCascade.Dialect().NewQueryGrammar(contractsdriver.GrammarOptions{Prefix: "p_"})
	qNoCascade := querybuilder.NewBuilder(gNoCascade).From("items", "")
	require.Equal(t, []core.Statement{{SQL: `truncate "p_items" restart identity`}}, gNoCascade.CompileTruncate(qNoCascade))

	// Concurrent derivation and compilation under -race.
	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				cascade := (id+i)%2 == 0
				derived := base.WithCascadeOnTruncate(cascade)
				q := querybuilder.NewBuilder(derived).From("users", "")
				got := derived.CompileTruncate(q)
				if cascade {
					require.Equal(t, []core.Statement{{SQL: `truncate "pre_users" restart identity cascade`}}, got)
				} else {
					require.Equal(t, []core.Statement{{SQL: `truncate "pre_users" restart identity`}}, got)
				}
			}
		}(worker)
	}
	wg.Wait()
}
