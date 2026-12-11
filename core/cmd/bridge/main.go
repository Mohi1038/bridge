package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/bridge-connect/bridge/core/pkg/bridge"
)

func main() {
	dataDir := flag.String("data-dir", "", "directory for identity keys, SQLite database, and staging")
	downloadDir := flag.String("download-dir", "", "destination folder for received files")
	name := flag.String("name", "", "device display name")
	listen := flag.String("listen", fmt.Sprintf(":%d", bridge.DefaultPort), "TLS 1.3 listen address")
	autoAccept := flag.Bool("auto-accept", false, "auto-accept incoming transfers from trusted devices")
	flag.Parse()

	eng, err := bridge.NewEngine(bridge.Config{
		DataDir:     *dataDir,
		DownloadDir: *downloadDir,
		DeviceName:  *name,
		ListenAddr:  *listen,
	})
	if err != nil {
		log.Fatalf("bridge init failed: %v", err)
	}

	if *autoAccept {
		cfg := eng.GetSettings()
		cfg.AutoAcceptTrusted = true
		_ = eng.UpdateSettings(cfg)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := eng.Start(ctx); err != nil {
		log.Fatalf("bridge start failed: %v", err)
	}

	id := eng.Identity()
	fmt.Printf("Bridge headless node running\n")
	fmt.Printf("  Device      : %s (%s)\n", id.Name, id.OS)
	fmt.Printf("  Listen      : %s\n", eng.Addr())
	fmt.Printf("  Fingerprint : %s\n", id.ShortFingerprint)
	fmt.Printf("  Cert Pin    : %s\n", id.CertSHA256)
	if qr, err := eng.GenerateQR(); err == nil {
		fmt.Printf("  Pair URI    : %s\n", qr.URI)
	}

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = eng.Stop(shutdownCtx)
}
