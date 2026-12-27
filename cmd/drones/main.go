package main

import (
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/drones"
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/platform"
)

func main() {
	ctx, stop := platform.Context()
	defer stop()
	drones.Run(ctx, platform.Env("FLEET_URL"), platform.Env("KAFKA_BROKER"))
}
