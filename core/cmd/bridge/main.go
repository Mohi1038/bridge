package main

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/bridge-connect/bridge/core/internal/relay"
	"github.com/bridge-connect/bridge/core/pkg/bridge"
)

func main() {
	dataDir := flag.String("data-dir", "", "directory for identity keys, SQLite database, and staging")
	downloadDir := flag.String("download-dir", "", "destination folder for received files")
	name := flag.String("name", "", "device display name")
	listen := flag.String("listen", fmt.Sprintf(":%d", bridge.DefaultPort), "TLS 1.3 listen address")
	autoAccept := flag.Bool("auto-accept", false, "auto-accept incoming transfers from trusted devices")
	relayServerAddr := flag.String("relay-server", "", "run standalone zero-knowledge Relay Server on address (e.g. :8443)")
	relayTLSCert := flag.String("relay-tls-cert", "", "optional TLS certificate PEM path for standalone relay server")
	relayTLSKey := flag.String("relay-tls-key", "", "optional TLS private key PEM path for standalone relay server")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *relayServerAddr != "" {
		srv := &http.Server{
			Addr:              *relayServerAddr,
			Handler:           relay.NewServer().Handler(),
			ReadHeaderTimeout: 10 * time.Second,
			TLSConfig: &tls.Config{
				MinVersion: tls.VersionTLS13,
			},
		}
		go func() {
			<-ctx.Done()
			shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = srv.Shutdown(shutCtx)
		}()
		fmt.Printf("Bridge Zero-Knowledge Relay Server listening on %s\n", *relayServerAddr)
		var err error
		if *relayTLSCert != "" && *relayTLSKey != "" {
			err = srv.ListenAndServeTLS(*relayTLSCert, *relayTLSKey)
		} else {
			err = srv.ListenAndServe()
		}
		if err != nil && err != http.ErrServerClosed {
			log.Fatalf("relay server error: %v", err)
		}
		return
	}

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
