package main

import (
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/channel"
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/platform"
)

func main() {
	ctx, stop := platform.Context()
	defer stop()
	channel.Run(ctx, platform.Env("POSTGRES_DSN"), platform.Env("KAFKA_BROKER"))
}
