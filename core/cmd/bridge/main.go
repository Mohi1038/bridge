package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/bridge-connect/bridge/core/internal/relay"
	"github.com/bridge-connect/bridge/core/internal/storage"
	"github.com/bridge-connect/bridge/core/internal/webshare"
	"github.com/bridge-connect/bridge/core/pkg/bridge"
)

func main() {
	if len(os.Args) >= 2 && !strings.HasPrefix(os.Args[1], "-") {
		if err := runSubcommand(os.Args[1], os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "bridge: %v\n", err)
			os.Exit(1)
		}
		return
	}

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

func runSubcommand(cmd string, args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch cmd {
	case "devices":
		fs := flag.NewFlagSet("devices", flag.ContinueOnError)
		dataDir := fs.String("data-dir", "", "data directory (defaults to ~/.bridge)")
		if err := fs.Parse(args); err != nil {
			return err
		}
		eng, err := openEphemeralEngine(*dataDir)
		if err != nil {
			return err
		}
		defer eng.Stop(ctx)
		devs, err := eng.ListTrustedDevices(false)
		if err != nil {
			return err
		}
		if len(devs) == 0 {
			fmt.Println("No paired devices found. Pair a device in the Bridge app first.")
			return nil
		}
		for _, d := range devs {
			fav := ""
			if d.Favorite {
				fav = " *"
			}
			fmt.Printf("%-24s %-8s %s  %s:%d  auto-accept=%v%s\n",
				d.Name, d.OS, d.DeviceID[:12], d.LastIP, d.Port, d.AutoAccept, fav)
		}
		return nil

	case "send":
		fs := flag.NewFlagSet("send", flag.ContinueOnError)
		to := fs.String("to", "", "target device name or ID prefix")
		dataDir := fs.String("data-dir", "", "data directory (defaults to ~/.bridge)")
		if err := fs.Parse(args); err != nil {
			return err
		}
		paths := fs.Args()
		if len(paths) == 0 {
			return errors.New("usage: bridge send [--to <name-or-id>] <path>...")
		}
		for i, p := range paths {
			abs, err := filepath.Abs(p)
			if err != nil {
				return err
			}
			if _, err := os.Stat(abs); err != nil {
				return err
			}
			paths[i] = abs
		}
		eng, err := openEphemeralEngine(*dataDir)
		if err != nil {
			return err
		}
		if err := eng.Start(ctx); err != nil {
			return err
		}
		defer eng.Stop(context.Background())

		devs, err := eng.ListTrustedDevices(false)
		if err != nil {
			return err
		}
		target, err := resolvePeerTarget(devs, *to)
		if err != nil {
			return err
		}
		fmt.Printf("Sending %d item(s) to %s...\n", len(paths), target.Name)
		tr, err := eng.SendFiles(ctx, target.DeviceID, paths)
		if err != nil {
			return err
		}
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return errors.New("cancelled")
			case <-ticker.C:
				list, _ := eng.ListTransfers("", 20)
				for _, cur := range list {
					if cur.ID != tr.ID {
						continue
					}
					switch cur.Status {
					case storage.StatusCompleted:
						fmt.Printf("Completed: %d file(s), %d bytes\n", cur.TotalFiles, cur.TotalBytes)
						return nil
					case storage.StatusFailed, storage.StatusCancelled, storage.StatusRejected:
						return fmt.Errorf("transfer %s: %s", cur.Status, cur.ErrorMsg)
					default:
						pct := 0
						if cur.TotalBytes > 0 {
							pct = int((cur.TransferredBytes * 100) / cur.TotalBytes)
						}
						fmt.Printf("\rProgress: %d%% (%d / %d bytes)", pct, cur.TransferredBytes, cur.TotalBytes)
					}
				}
			}
		}

	case "ping":
		fs := flag.NewFlagSet("ping", flag.ContinueOnError)
		to := fs.String("to", "", "target device name or ID prefix")
		dataDir := fs.String("data-dir", "", "data directory (defaults to ~/.bridge)")
		if err := fs.Parse(args); err != nil {
			return err
		}
		eng, err := openEphemeralEngine(*dataDir)
		if err != nil {
			return err
		}
		if err := eng.Start(ctx); err != nil {
			return err
		}
		defer eng.Stop(context.Background())
		devs, err := eng.ListTrustedDevices(false)
		if err != nil {
			return err
		}
		target, err := resolvePeerTarget(devs, *to)
		if err != nil {
			return err
		}
		pingCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		if err := eng.PingDevice(pingCtx, target.DeviceID, "ring"); err != nil {
			return err
		}
		fmt.Printf("Ping sent to %s\n", target.Name)
		return nil

	case "share":
		fs := flag.NewFlagSet("share", flag.ContinueOnError)
		pin := fs.String("pin", "", "optional PIN code")
		ttl := fs.Int("ttl", 30, "link expiration in minutes")
		dataDir := fs.String("data-dir", "", "data directory (defaults to ~/.bridge)")
		if err := fs.Parse(args); err != nil {
			return err
		}
		paths := fs.Args()
		if len(paths) == 0 {
			return errors.New("usage: bridge share [--pin <pin>] [--ttl <min>] <path>...")
		}
		eng, err := openEphemeralEngine(*dataDir)
		if err != nil {
			return err
		}
		if err := eng.Start(ctx); err != nil {
			return err
		}
		defer eng.Stop(context.Background())
		link, err := eng.CreateShareLink(webshare.CreateShareInput{
			Mode:       "download",
			Paths:      paths,
			PIN:        *pin,
			TTLMinutes: *ttl,
		})
		if err != nil {
			return err
		}
		fmt.Printf("Temporary LAN share active (expires in %dm):\n  %s\n", *ttl, link.URL)
		fmt.Println("Press Ctrl+C to stop sharing.")
		<-ctx.Done()
		return nil

	default:
		return fmt.Errorf("unknown subcommand %q (expected: devices, send, ping, share)", cmd)
	}
}

func openEphemeralEngine(dataDir string) (*bridge.Engine, error) {
	return bridge.NewEngine(bridge.Config{
		DataDir:     dataDir,
		ListenAddr:  "0.0.0.0:0",
		DisableMDNS: true,
	})
}

func resolvePeerTarget(devices []storage.TrustedDevice, selector string) (storage.TrustedDevice, error) {
	if len(devices) == 0 {
		return storage.TrustedDevice{}, errors.New("no paired devices available")
	}
	sel := strings.TrimSpace(selector)
	if sel == "" {
		for _, d := range devices {
			if d.Favorite {
				return d, nil
			}
		}
		return devices[0], nil
	}
	lower := strings.ToLower(sel)
	var matches []storage.TrustedDevice
	for _, d := range devices {
		if strings.EqualFold(d.DeviceID, sel) {
			return d, nil
		}
		if strings.HasPrefix(strings.ToLower(d.DeviceID), lower) || strings.Contains(strings.ToLower(d.Name), lower) {
			matches = append(matches, d)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) == 0 {
		return storage.TrustedDevice{}, fmt.Errorf("no paired device matched %q", selector)
	}
	names := make([]string, 0, len(matches))
	for _, m := range matches {
		names = append(names, fmt.Sprintf("%s (%s)", m.Name, m.DeviceID[:8]))
	}
	return storage.TrustedDevice{}, fmt.Errorf("ambiguous device %q: %s", selector, strings.Join(names, ", "))
}
