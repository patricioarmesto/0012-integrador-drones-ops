package main

import (
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/fleet"
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/platform"
)

func main() {
	ctx, stop := platform.Context()
	defer stop()
	fleet.Run(ctx, platform.Env("POSTGRES_DSN"), platform.Env("KAFKA_BROKER"))
}
