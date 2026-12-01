package main

import (
	"os"

	"bita.invalid/clinic/api/internal/config"
	"bita.invalid/clinic/api/internal/runtime"
)

func main() {
	os.Exit(runtime.Main(config.Worker))
}
