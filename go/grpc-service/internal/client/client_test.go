package client

import (
	"testing"

	"github.com/neatplatform/mint/telemetry"
)

func TestMain(m *testing.M) {
	telemetry.SetProbe(telemetry.NewNoopProbe())

	m.Run()
}
