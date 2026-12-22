package main

import (
	"fmt"
	"os"

	"github.com/HouByte/flanker/internal/desktop"
	"github.com/HouByte/flanker/internal/webui"
)

func main() {
	if err := desktop.Run(webui.Assets); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "flanker: %v\n", err)
		os.Exit(1)
	}
}
