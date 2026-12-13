//go:build redisintegration

package cache

import (
	"context"
	"testing"
	"time"

	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

func TestRedisOutage(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	container, err := tc.Run(ctx, "redis:7-alpine",
		tc.WithExposedPorts("6379/tcp"), tc.WithWaitStrategy(wait.ForListeningPort("6379/tcp")))
	tc.CleanupContainer(t, container)
	if err != nil {
		t.Fatal(err)
	}
	addr, err := container.PortEndpoint(ctx, "6379/tcp", "")
	if err != nil {
		t.Fatal(err)
	}
	docker, err := tc.NewDockerClientWithOpts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer docker.Close()

	r, store, app := newApp(t, addr)
	checkReport(t, app, "1.00")
	checkReport(t, app, "1.00")
	checkCount(t, r, "get", "hit", 1)

	checkBudget(t, app, "owner", "", "1.37")
	checkBudget(t, app, "owner", "", "1.37")
	id := container.GetContainerID()
	if err := docker.ContainerPause(ctx, id); err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if err := docker.ContainerUnpause(ctx, id); err != nil {
				t.Fatal(err)
			}
		}()
		checkReport(t, app, "1.00")
		store.version++
		checkReport(t, app, "2.00")
		checkCount(t, r, "get", "error", 1)
		checkBudget(t, app, "owner", "", "2.37")
		checkCount(t, r, "get", "bypass", 2)
		checkCount(t, r, "set", "ok", 2)
		checkCount(t, r, "set", "error", 0)
		checkCount(t, r, "set", "bypass", 0)
	}()
	time.Sleep(retryDelay)
	checkReport(t, app, "2.00")
	checkReport(t, app, "2.00")
	checkBudget(t, app, "owner", "", "2.37")
	checkBudget(t, app, "owner", "", "2.37")
	checkCount(t, r, "get", "hit", 4)
	checkCount(t, r, "set", "ok", 4)
	if err := container.Stop(ctx, nil); err != nil {
		t.Fatal(err)
	}
	store.version++
	checkReport(t, app, "3.00")
	checkCount(t, r, "get", "error", 2)
}
