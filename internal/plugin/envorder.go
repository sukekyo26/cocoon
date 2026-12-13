package plugin

import (
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2/unstable"
)

// EnvKeyOrder returns the keys of plugin.toml's [install.env] in declaration
// order, whichever TOML form declares them: the [install.env] table, an inline
// table, or dotted keys. Table names match case-insensitively, as the decoder
// matches struct fields; key names are returned as written. A key declared
// twice (e.g. under [install.env] and [install.ENV]) appears twice.
func EnvKeyOrder(data []byte) ([]string, error) {
	var keys []string
	var visit func(prefix []string, kv *unstable.Node)
	visit = func(prefix []string, kv *unstable.Node) {
		keyPath := appendKey(prefix, kv.Key())
		if v := kv.Value(); v.Kind == unstable.InlineTable {
			for it := v.Children(); it.Next(); {
				visit(keyPath, it.Node())
			}
			return
		}
		if len(keyPath) == 3 && strings.EqualFold(keyPath[0], "install") && strings.EqualFold(keyPath[1], "env") {
			keys = append(keys, keyPath[2])
		}
	}

	var p unstable.Parser
	p.Reset(data)
	var table []string
	for p.NextExpression() {
		expr := p.Expression()
		switch expr.Kind {
		case unstable.Table:
			table = appendKey(nil, expr.Key())
		case unstable.ArrayTable:
			// No key under an array table belongs to [install.env].
			table = []string{"", "", ""}
		case unstable.KeyValue:
			visit(table, expr)
		default:
		}
	}
	if err := p.Error(); err != nil {
		return nil, err //nolint:wrapcheck // caller adds the plugin context.
	}
	return keys, nil
}

func appendKey(prefix []string, it unstable.Iterator) []string {
	out := slices.Clone(prefix)
	for it.Next() {
		out = append(out, string(it.Node().Data))
	}
	return out
}
