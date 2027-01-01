package main

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"

	"github.com/piheta/sept/internal/sfu"
)

// Apps, with and without TLS, and a call from a network without UDP use one port.
func TestSharedPort(t *testing.T) {
	certified := httptest.NewTLSServer(nil)
	defer certified.Close()
	for _, scheme := range []string{"http", "https"} {
		t.Run(scheme, func(t *testing.T) {
			l, err := net.Listen("tcp", ":0")
			if err != nil {
				t.Fatal(err)
			}
			both := share(l)
			port := l.Addr().(*net.TCPAddr).Port
			media, err := sfu.New(sfu.Config{Port: port, Listener: both.calls})
			if err != nil {
				t.Fatal(err)
			}
			defer media.Close()
			server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "hello") })}
			done := make(chan error, 1)
			go func() {
				if scheme == "http" {
					done <- server.Serve(both.apps)
				} else {
					server.TLSConfig = &tls.Config{Certificates: certified.TLS.Certificates}
					done <- server.ServeTLS(both.apps, "", "")
				}
			}()

			// Someone who connects and says nothing is in nobody's way.
			silent, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
			if err != nil {
				t.Fatal(err)
			}
			defer silent.Close()
			client := http.Client{Transport: certified.Client().Transport.(*http.Transport).Clone(), Timeout: 5 * time.Second}
			defer client.CloseIdleConnections()
			ask := func() {
				t.Helper()
				r, err := client.Get(fmt.Sprintf("%s://127.0.0.1:%d", scheme, port))
				if err != nil {
					t.Error(err)
					return
				}
				defer r.Body.Close()
				if text, err := io.ReadAll(r.Body); string(text) != "hello" {
					t.Errorf("got %q (%v)", text, err)
				}
			}
			ask()
			callOverTCP(t, media)
			client.CloseIdleConnections()
			ask()

			server.Close() // closes the port, for calls too
			if err := <-done; !errors.Is(err, http.ErrServerClosed) {
				t.Error(err)
			}
			if _, err := both.calls.Accept(); !errors.Is(err, net.ErrClosed) {
				t.Errorf("the port is still open for calls: %v", err)
			}
			if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
				c.Close()
				t.Error("the port is still open")
			}
		})
	}
}

// What waits for a slow line makes voices late, so only a little may.
func TestSlowCall(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	both := share(limit(l, 10, 10))
	defer both.close()
	slow, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Close()
	slow.(*net.TCPConn).SetReadBuffer(16 << 10)
	slow.Write([]byte{0}) // as calls begin, and then it doesn't read
	conn, err := both.calls.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	waiting := 0
	for err == nil {
		conn.SetWriteDeadline(time.Now().Add(300 * time.Millisecond))
		var n int
		n, err = conn.Write(make([]byte, 1<<10))
		waiting += n
	}
	if waiting > 1<<20 {
		t.Errorf("%d KB wait for a line that is stuck", waiting>>10)
	}
}

// callOverTCP connects to the node the way a browser does where UDP is blocked.
func callOverTCP(t *testing.T, media *sfu.SFU) {
	t.Helper()
	var settings webrtc.SettingEngine
	settings.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeTCP4})
	settings.SetIncludeLoopbackCandidate(true)
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(settings)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	connected := make(chan struct{}, 1)
	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		if state == webrtc.PeerConnectionStateConnected {
			connected <- struct{}{}
		}
	})
	peer, err := media.NewCall().Join(func(string) {}, func(string, bool) {})
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	if _, err := pc.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio); err != nil {
		t.Fatal(err)
	}
	offer, err := pc.CreateOffer(nil)
	if err == nil {
		err = pc.SetLocalDescription(offer)
	}
	if err != nil {
		t.Fatal(err)
	}
	answer, err := peer.Offer(offer.SDP)
	if err != nil {
		t.Fatal(err)
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-connected:
	case <-time.After(10 * time.Second):
		t.Error("the call doesn't get through")
	}
}
