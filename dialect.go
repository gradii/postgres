package postgres

import (
	"database/sql/driver"
	"github.com/gradii/framework/contracts/database"
	contractsdriver "github.com/gradii/framework/contracts/database/driver"
	contractsquery "github.com/gradii/framework/contracts/database/query"
	"github.com/gradii/postgres/contracts"
)

var _ contractsdriver.Dialect = (*Dialect)(nil)
var _ contractsdriver.DialectWithEscaper = (*Dialect)(nil)
var _ contractsdriver.DialectWithServerVersion = (*Dialect)(nil)

type Dialect struct {
	config contracts.ConfigBuilder
}

func NewDialect() *Dialect                { return &Dialect{} }
func (*Dialect) Name() string             { return Name }
func (*Dialect) ServerVersionSQL() string { return "show server_version" }
func (*Dialect) NewConnector(endpoint database.Config) (driver.Connector, error) {
	return NewConnector(endpoint)
}
func (d *Dialect) NewQueryGrammar(options contractsdriver.GrammarOptions) contractsquery.Grammar {
	g := NewQueryGrammar(options.Prefix)
	if d != nil && d.config != nil && d.config.Config() != nil && d.config.Connection() != "" {
		if !d.config.Config().GetBool("database.connections."+d.config.Connection()+".truncate_cascade", true) {
			return g.WithCascadeOnTruncate(false)
		}
	}
	return g
}
func (*Dialect) NewProcessor() contractsquery.Processor { return NewQueryProcessor() }
