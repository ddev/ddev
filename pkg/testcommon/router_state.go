package testcommon

import (
	"fmt"
	"sync"
	"testing"

	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/nodeps"
)

// routerState identifies a router container and its address on ddev_default.
type routerState struct {
	id      string
	address string
}

var lastAnswered struct {
	sync.Mutex
	state routerState
}

// trackRouter remembers the router that answered a request. When nothing
// answered, it logs what changed since then, because Docker Desktop can keep
// forwarding to the address of a router that was recreated or reconnected.
// See https://github.com/ddev/ddev/issues/8991
func trackRouter(t *testing.T, rawURL string, answered bool) {
	t.Helper()
	now := currentRouterState()
	lastAnswered.Lock()
	defer lastAnswered.Unlock()
	if answered {
		lastAnswered.state = now
		return
	}
	t.Logf("no response from %s: %s", rawURL, describeRouterChange(lastAnswered.state, now))
}

func currentRouterState() routerState {
	c, err := dockerutil.FindContainerByName(nodeps.RouterContainer)
	if err != nil || c == nil {
		return routerState{}
	}
	state := routerState{id: dockerutil.TruncateID(c.ID)}
	if c.NetworkSettings != nil {
		if endpoint := c.NetworkSettings.Networks[dockerutil.NetName]; endpoint != nil {
			state.address = endpoint.IPAddress.String()
		}
	}
	return state
}

// describeRouterChange says whether the router was recreated, moved, or neither
// between before, when it last answered, and now.
func describeRouterChange(before, now routerState) string {
	current := fmt.Sprintf("router %s at %s", now.id, now.address)
	switch {
	case now.id == "":
		return "no router found"
	case before.id == "":
		return current + ", no earlier answer to compare with"
	case before.id != now.id:
		return fmt.Sprintf("%s, recreated since router %s at %s answered", current, before.id, before.address)
	case before.address != now.address:
		return fmt.Sprintf("%s, moved from %s since it last answered", current, before.address)
	default:
		return current + ", unchanged since it last answered"
	}
}
