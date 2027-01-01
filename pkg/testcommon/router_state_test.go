package testcommon

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDescribeRouterChange(t *testing.T) {
	before := routerState{id: "aaa", address: "172.18.0.5"}
	for name, tc := range map[string]struct {
		before, now routerState
		want        string
	}{
		"no router":       {before, routerState{}, "no router found"},
		"no answer yet":   {routerState{}, before, "no earlier answer"},
		"recreated":       {before, routerState{id: "bbb", address: "172.18.0.5"}, "recreated since router aaa"},
		"moved":           {before, routerState{id: "aaa", address: "172.18.0.4"}, "moved from 172.18.0.5"},
		"nothing changed": {before, before, "unchanged"},
	} {
		t.Run(name, func(t *testing.T) {
			require.Contains(t, describeRouterChange(tc.before, tc.now), tc.want)
		})
	}
}
