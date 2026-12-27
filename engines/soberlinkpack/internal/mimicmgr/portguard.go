package mimicmgr

import (
	"github.com/amirsober-cloud/sober-tunnel/engines/camouflage/config"
	"github.com/amirsober-cloud/sober-tunnel/engines/soberlinkpack/internal/portguard"
	"net"
	"strconv"
)

func guardConfig(previous, next string) error {
	bindings := func(path string) []string {
		// The installed engine already validated the file. Only compare listeners
		// understood by this version of the panel.
		c, err := config.LoadFile(path)
		if err != nil {
			return nil
		}
		var list []string
		add := func(h string, p int) {
			if p > 0 {
				list = append(list, net.JoinHostPort(h, strconv.Itoa(p)))
			}
		}
		if c.Role == "foreign" {
			for _, ep := range c.Mimics {
				add("0.0.0.0", ep.Port)
			}
			add("0.0.0.0", c.HTTPDecoyPort)
		} else {
			for _, node := range c.ForeignNodes {
				add(node.SocksBind, node.LocalSocksPort)
			}
		}
		return list
	}
	return portguard.Check(bindings(previous), bindings(next))
}
