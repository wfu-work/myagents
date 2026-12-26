//go:build !ios && !android

package main

import (
	"context"
	"flag"
	"log"
	"myagents/internal/daemon"
	"os/signal"
	"syscall"
)

func main() {
	home, e := daemon.DefaultDir()
	if e != nil {
		log.Fatal(e)
	}
	dir := flag.String("state", home, "Private state directory")
	js := flag.String("bridge", "", "Absolute path to Claude SDK bridge")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if e := daemon.Run(ctx, *dir, *js); e != nil {
		log.Fatal(e)
	}
}
