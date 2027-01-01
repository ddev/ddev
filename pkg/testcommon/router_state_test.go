package testcommon

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDescribeRouterHistory(t *testing.T) {
	at := time.Date(2027, 1, 1, 11, 52, 6, 0, time.Local)
	answered := routerState{id: "aaa", address: "172.18.0.5"}
	recreated := routerState{id: "bbb", address: "172.18.0.5", connected: at}
	moved := routerState{id: "bbb", address: "172.18.0.4", connected: at.Add(7 * time.Minute)}
	for name, tc := range map[string]struct {
		states []routerState
		now    routerState
		want   string
	}{
		"no router": {[]routerState{answered}, routerState{}, "router aaa at 172.18.0.5 last answered, then no router now"},
		"unchanged": {[]routerState{answered}, answered, "router aaa at 172.18.0.5 last answered, then router aaa at 172.18.0.5 now"},
		"recreated, then moved": {
			[]routerState{answered, recreated, moved}, moved,
			"router aaa at 172.18.0.5 last answered, then router bbb at 172.18.0.5 connected 11:52:06, then router bbb at 172.18.0.4 connected 11:59:06, then router bbb at 172.18.0.4 now",
		},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.want, describeRouterHistory(tc.states, tc.now))
		})
	}
}
