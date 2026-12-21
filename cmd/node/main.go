// Command node runs a Sept supernode.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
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

var version = "dev" // releases set it

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "sept-node:", err)
		os.Exit(1)
	}
}

// fromEnvironment sets every flag that has a variable, as SEPT_NODE_PUBLIC_IP does
// for -public-ip.
func fromEnvironment(flags *flag.FlagSet) (err error) {
	flags.VisitAll(func(f *flag.Flag) {
		name := "SEPT_NODE_" + strings.ToUpper(strings.ReplaceAll(f.Name, "-", "_"))
		if value := os.Getenv(name); value != "" {
			if bad := flags.Set(f.Name, value); bad != nil {
				err = errors.Join(err, fmt.Errorf("%s=%s: %w", name, value, bad))
			}
		}
	})
	return err
}

// split reads a comma separated list.
func split(list string) (items []string) {
	for item := range strings.SplitSeq(list, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}

func run(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("sept-node", flag.ContinueOnError)
	port := flags.Int("port", proto.DefaultPort, "port for apps to connect to (TCP) and for calls (UDP, and TCP from networks that block UDP)")
	mediaTCP := flags.Int("media-tcp-port", 0, "another TCP port for calls from networks that block UDP, such as behind a proxy (default: the same as -port)")
	hostList := flags.String("host", "", "comma separated names or addresses people use for this node, needed behind a proxy or NAT")
	publicIPs := flags.String("public-ip", "", "comma separated public addresses, if this machine is behind NAT (with -own-cert: default are the addresses in -host)")
	data := flags.String("data", "", "directory for the node's database (default: your config directory)")
	ownCert := flags.Bool("own-cert", false, "use a certificate made by the node itself, and print the address to enter in the app")
	cert := flags.String("tls-cert", "", "TLS certificate file; apps require TLS except on local networks")
	key := flags.String("tls-key", "", "TLS key file")
	token := flags.String("token", "", "access token apps must present (with -own-cert: default is one made by the node)")
	open := flags.Bool("open", false, "let everyone use this node, without an access token")
	if err := fromEnvironment(flags); err != nil {
		return err
	}
	showAddress := flags.Bool("address", false, "print the address to enter in the app, for a node that runs with -own-cert, and exit")
	showVersion := flags.Bool("version", false, "print the version and exit")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage of sept-node (SEPT_NODE_PUBLIC_IP sets -public-ip, and so on):")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("don't know what to do with %q", flags.Arg(0))
	}
	if *showVersion {
		_, err := fmt.Fprintln(out, version)
		return err
	}

	if (*cert == "") != (*key == "") {
		return errors.New("-tls-cert and -tls-key go together")
	}
	if *ownCert && *cert != "" {
		return errors.New("-own-cert and -tls-cert exclude each other: add -own-cert=false to use yours")
	}
	if *open && *token != "" {
		return errors.New("-open and -token exclude each other")
	}
	if *data == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		*data = filepath.Join(base, "sept-node")
	}
	if *showAddress {
		address, err := os.ReadFile(filepath.Join(*data, addressFile))
		if errors.Is(err, fs.ErrNotExist) {
			return errors.New("no address yet: start the node with -own-cert first")
		}
		if err == nil {
			_, err = out.Write(address)
		}
		return err
	}
	hosts := split(*hostList)
	if *ownCert && len(hosts) == 0 {
		return errors.New("-own-cert needs -host: the public address or name of this node, for example -host 203.0.113.7")
	}
	if err := os.MkdirAll(*data, 0o700); err != nil {
		return err
	}

	cfg := sfu.Config{Port: *port, PublicIPs: split(*publicIPs)}
	config := node.Config{Dir: *data, Token: *token}
	for _, host := range hosts {
		address, err := invite.NormalizeNode(host) // as apps spell it
		if err != nil {
			return fmt.Errorf("-host %s: %w", host, err)
		}
		name, _, _ := net.SplitHostPort(address)
		config.Hosts = append(config.Hosts, name)
		if _, err := netip.ParseAddr(name); err == nil && *ownCert && *publicIPs == "" {
			cfg.PublicIPs = append(cfg.PublicIPs, name)
		}
	}
	config.Hosts = append(config.Hosts, cfg.PublicIPs...)
	var listener net.Listener
	listener, err := net.Listen("tcp", fmt.Sprintf(":%d", *port))
	if err != nil {
		return err
	}
	listener = limit(listener, maxConns, maxConnsPerIP)
	defer func() { listener.Close() }()
	if *mediaTCP == 0 || *mediaTCP == *port {
		both := share(listener)
		listener, cfg.Listener = both.apps, both.calls
	} else if calls, err := net.Listen("tcp", fmt.Sprintf(":%d", *mediaTCP)); err != nil {
		return err
	} else {
		cfg.Listener = limit(calls, maxConns, maxConnsPerIP)
	}
	media, err := sfu.New(cfg)
	if err != nil {
		return err
	}
	defer media.Close()
	config.SFU = media

	// Pieces of files and the WebSocket have time limits of their own.
	// No HTTP/2: there, pieces of files share a connection. Those that wait for
	// their turn would hold up the ones that have it, and fill the node's memory.
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	server := &http.Server{ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute, Protocols: protocols}
	var address string
	fresh := false // whether the node made the key in its address just now
	switch {
	case *ownCert:
		_, err := os.Stat(filepath.Join(*data, keyFile))
		fresh = errors.Is(err, fs.ErrNotExist)
		pair, err := ownCertificate(*data)
		if err != nil {
			return err
		}
		server.TLSConfig = &tls.Config{Certificates: []tls.Certificate{pair}}
		if config.Token == "" && !*open {
			if config.Token, err = ownToken(*data); err != nil {
				return err
			}
		}
		if address, err = appAddress(hosts[0], *port, config.Token, pair.Leaf); err != nil {
			return err
		}
		if err := keep(*data, addressFile, address); err != nil {
			return err
		}
	case *cert != "":
		pair, err := tls.LoadX509KeyPair(*cert, *key)
		if err != nil {
			return err
		}
		server.TLSConfig = &tls.Config{Certificates: []tls.Certificate{pair}}
		config.Certificate = pair.Leaf
	}
	if !*ownCert {
		os.Remove(filepath.Join(*data, addressFile)) // from before, it doesn't work any more
	}
	n, err := node.New(config)
	if err != nil {
		return err
	}
	defer n.Close()
	server.Handler = n

	secure := server.TLSConfig != nil // the server changes that field when it starts
	failed := make(chan error, 1)
	go func() {
		if secure {
			failed <- server.ServeTLS(listener, "", "")
		} else {
			failed <- server.Serve(listener)
		}
	}()
	slog.Info("node is up", "version", version, "port", *port, "tls", secure, "token", config.Token != "", "data", *data)
	// The address contains the token, so it isn't in the log, and only shows the
	// first time: under Docker and systemd, what is printed ends up in the log too.
	switch {
	case fresh:
		fmt.Fprintf(out, "\nEnter this address in Sept, under Settings > Connection:\n\n%s\n\n", address)
	case address != "":
		fmt.Fprintf(out, "\nTo see the address to enter in Sept, run: sept-node -address -data %s\n\n", *data)
	}

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
		slog.Info("shutting down")
		return server.Close()
	}
}
