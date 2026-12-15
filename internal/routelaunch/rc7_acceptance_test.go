package routelaunch

import "testing"

func TestRC7RouteTailCannotOverridePrivateTable(t *testing.T) {
	for _, op := range []string{OpRouteRepl, OpRouteDel} {
		for _, tail := range [][]string{{"default", "table", "main", "dev", "lo"}, {"default", "table", "254", "dev", "lo"}, {"default", "nexthop", "dev", "lo"}} {
			if cmds, err := ValidateRequest(Request{Op: op, Table: 10100, Args: tail}); err == nil {
				t.Errorf("REPRODUCED: unscoped route tail admitted: %v", cmds)
			}
		}
	}
}
