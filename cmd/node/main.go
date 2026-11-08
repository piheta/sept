// Command node runs a Sept supernode.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/node"
	"github.com/piheta/sept/internal/proto"
	"github.com/piheta/sept/internal/sfu"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "sept-node:", err)
		os.Exit(1)
	}
}

func run() error {
	port := flag.Int("port", proto.DefaultPort, "TCP port for apps to connect to, and UDP port for calls")
	mediaTCP := flag.Int("media-tcp-port", proto.DefaultPort+1, "TCP port for calls from networks that block UDP, 0 to disable")
	hosts := flag.String("host", "", "comma separated names or addresses people use for this node, needed behind a proxy or NAT")
	publicIP := flag.String("public-ip", "", "comma separated public addresses, if this machine is behind NAT")
	data := flag.String("data", "", "directory for the node's database (default: your config directory)")
	cert := flag.String("tls-cert", "", "TLS certificate file; apps require TLS except on local networks")
	key := flag.String("tls-key", "", "TLS key file")
	token := flag.String("token", os.Getenv("SEPT_NODE_TOKEN"), "access token apps must present, or set SEPT_NODE_TOKEN")
	flag.Parse()

	if (*cert == "") != (*key == "") {
		return errors.New("-tls-cert and -tls-key go together")
	}
	if *data == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		*data = filepath.Join(base, "sept-node")
	}
	if err := os.MkdirAll(*data, 0o700); err != nil {
		return err
	}

	cfg := sfu.Config{Port: *port}
	if *publicIP != "" {
		cfg.PublicIPs = strings.Split(*publicIP, ",")
	}
	if *mediaTCP != 0 {
		l, err := net.Listen("tcp", fmt.Sprintf(":%d", *mediaTCP))
		if err != nil {
			return err
		}
		cfg.Listener = l
	}
	media, err := sfu.New(cfg)
	if err != nil {
		return err
	}
	defer media.Close()
	config := node.Config{Dir: *data, Token: *token, SFU: media, Hosts: cfg.PublicIPs}
	if *hosts != "" {
		for _, host := range strings.Split(*hosts, ",") {
			address, err := invite.NormalizeNode(host) // as apps spell it
			if err != nil {
				return fmt.Errorf("-host %s: %w", host, err)
			}
			host, _, _ = net.SplitHostPort(address)
			config.Hosts = append(config.Hosts, host)
		}
	}
	if *cert != "" {
		pair, err := tls.LoadX509KeyPair(*cert, *key)
		if err != nil {
			return err
		}
		config.Certificate = pair.Leaf
	}
	n, err := node.New(config)
	if err != nil {
		return err
	}
	defer n.Close()

	server := &http.Server{Addr: fmt.Sprintf(":%d", *port), Handler: n, ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	failed := make(chan error, 1)
	go func() {
		if *cert != "" {
			failed <- server.ListenAndServeTLS(*cert, *key)
		} else {
			failed <- server.ListenAndServe()
		}
	}()
	slog.Info("node is up", "port", *port, "tls", *cert != "", "token", *token != "", "data", *data)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
		slog.Info("shutting down")
		return server.Close()
	}
}
