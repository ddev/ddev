package testcommon

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ddev/ddev/pkg/dockerutil"
	"github.com/ddev/ddev/pkg/nodeps"
	"github.com/ddev/ddev/pkg/util"
	"github.com/moby/moby/client"
)

// routerState is a router container and its address on ddev_default.
type routerState struct {
	id        string
	address   string
	connected time.Time // zero for the router that last answered
}

// routerHistory holds the router that last answered a request, and each time
// a router was connected to ddev_default after that.
var routerHistory struct {
	sync.Mutex
	watch  sync.Once
	states []routerState
}

// trackRouter remembers the router that answered a request. When nothing
// answered, it logs how the router changed since then, because Docker Desktop
// can keep forwarding to the address of a router that was recreated or
// reconnected. See https://github.com/ddev/ddev/issues/8991
func trackRouter(t *testing.T, rawURL string, answered bool) {
	t.Helper()
	routerHistory.watch.Do(func() { go watchRouterConnects() })
	now := inspectRouter(nodeps.RouterContainer)
	routerHistory.Lock()
	defer routerHistory.Unlock()
	if answered {
		routerHistory.states = []routerState{now}
		return
	}
	t.Logf("no response from %s: %s", rawURL, describeRouterHistory(routerHistory.states, now))
}

// watchRouterConnects records each connection of a router to ddev_default until
// the test process ends, because the router can move between two requests.
func watchRouterConnects() {
	ctx, apiClient, err := dockerutil.GetDockerClient()
	if err != nil {
		return
	}
	events := apiClient.Events(ctx, client.EventsListOptions{
		Filters: make(client.Filters).Add("type", "network").Add("event", "connect").Add("network", dockerutil.NetName),
	})
	for {
		select {
		case event := <-events.Messages:
			state := inspectRouter(event.Actor.Attributes["container"])
			if state.id == "" {
				continue
			}
			state.connected = time.Unix(0, event.TimeNano)
			routerHistory.Lock()
			routerHistory.states = append(routerHistory.states, state)
			routerHistory.Unlock()
		case err := <-events.Err:
			util.Debug("No longer watching for router changes: %v", err)
			return
		}
	}
}

// inspectRouter returns the state of the container with this name or ID, or an
// empty state if it isn't the router.
func inspectRouter(container string) routerState {
	ctx, apiClient, err := dockerutil.GetDockerClient()
	if err != nil {
		return routerState{}
	}
	c, err := apiClient.ContainerInspect(ctx, container, client.ContainerInspectOptions{})
	if err != nil || c.Container.Name != "/"+nodeps.RouterContainer {
		return routerState{}
	}
	state := routerState{id: dockerutil.TruncateID(c.Container.ID)}
	if c.Container.NetworkSettings != nil {
		if endpoint := c.Container.NetworkSettings.Networks[dockerutil.NetName]; endpoint != nil {
			state.address = endpoint.IPAddress.String()
		}
	}
	return state
}

// describeRouterHistory lists the router that last answered, each later
// connection, and the router now.
func describeRouterHistory(states []routerState, now routerState) string {
	var steps []string
	for _, s := range states {
		when := "last answered"
		if !s.connected.IsZero() {
			when = "connected " + s.connected.Format("15:04:05")
		}
		steps = append(steps, fmt.Sprintf("router %s at %s %s", s.id, s.address, when))
	}
	if now.id == "" {
		return strings.Join(append(steps, "no router now"), ", then ")
	}
	return strings.Join(append(steps, fmt.Sprintf("router %s at %s now", now.id, now.address)), ", then ")
}
