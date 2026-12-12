// Command fakeserver runs one fake model-serving pod.
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/Shridhar2104/mini-router/internal/fakeserver"
)

func main() {
	port := flag.Int("port", 8001, "port to listen on")
	name := flag.String("name", "pod-a", "pod name reported in responses")
	blockSize := flag.Int("block-size", 16, "prompt characters per cache block")
	perBlock := flag.Duration("per-block-cost", 20*time.Millisecond, "compute time per uncached block")
	flag.Parse()

	srv := fakeserver.New(fakeserver.Config{
		Name:         *name,
		BlockSize:    *blockSize,
		PerBlockCost: *perBlock,
	})

	addr := fmt.Sprintf(":%d", *port)
	log.Printf("%s listening on %s", *name, addr)
	log.Fatal(http.ListenAndServe(addr, srv))
}
