package main

import (
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/platform"
	"github.com/patricioarmesto/0012-integrador-drones-ops/internal/sms"
)

func main() {
	ctx, stop := platform.Context()
	defer stop()
	sms.Run(ctx, platform.Env("POSTGRES_DSN"), platform.Env("KAFKA_BROKER"))
}
