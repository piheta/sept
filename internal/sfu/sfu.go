// Package sfu forwards live audio and video between the participants of a call.
//
// Everyone uploads each of their streams once, and the SFU copies the packets
// to whoever wants them. It never decodes media, and cannot: frames are
// encrypted by the sender with a key only members of the server have.
package sfu

import (
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/interceptor"
	"github.com/pion/interceptor/pkg/nack"
	"github.com/pion/stun/v4"
	"github.com/pion/webrtc/v4"
)

type Config struct {
	// Port carries all media, over UDP and, for networks that block UDP, TCP.
	Port int
	// PublicIPs are advertised instead of the local addresses. Needed when the
	// machine is behind NAT, as most cloud servers are.
	PublicIPs []string
	// Listener accepts the TCP media connections; nil turns TCP off.
	Listener net.Listener
}

type SFU struct {
	media        *webrtc.MediaEngine
	interceptors *interceptor.Registry
	settings     webrtc.SettingEngine

	mux    *ice.MultiUDPMuxDefault
	tcp    ice.TCPMux
	public []string
}

const socketBuffer = 4 << 20

func New(cfg Config) (*SFU, error) {
	media := &webrtc.MediaEngine{}
	if err := registerCodecs(media); err != nil {
		return nil, err
	}
	if err := media.RegisterHeaderExtension(webrtc.RTPHeaderExtensionCapability{URI: colourSpace}, webrtc.RTPCodecTypeVideo); err != nil {
		return nil, err
	}
	// NACK, RTCP reports and transport-wide congestion control feedback. The library
	// doesn't notice when a lost packet arrives after all, so without a limit it would ask
	// for it ten times a second and flood the sender's line (pion/webrtc issue 3063).
	interceptors := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptorsWithOptions(media, interceptors,
		webrtc.WithNackGeneratorOptions(nack.GeneratorMaxNacksPerPacket(3))); err != nil {
		return nil, err
	}

	mux, err := ice.NewMultiUDPMuxFromPort(cfg.Port,
		ice.UDPMuxFromPortWithLoopback(),
		ice.UDPMuxFromPortWithReadBufferSize(socketBuffer),
		ice.UDPMuxFromPortWithWriteBufferSize(socketBuffer))
	if err != nil {
		return nil, fmt.Errorf("listen for media on UDP port %d: %w", cfg.Port, err)
	}

	var settings webrtc.SettingEngine
	settings.SetICEUDPMux(mux)
	settings.SetIncludeLoopbackCandidate(true)
	// Lite: we are publicly reachable, so clients connect to us and we never
	// have to find our way to them. No candidates need to be exchanged.
	settings.SetLite(true)
	settings.SetICETimeouts(10*time.Second, 20*time.Second, 2*time.Second)
	networks := []webrtc.NetworkType{webrtc.NetworkTypeUDP4, webrtc.NetworkTypeUDP6}
	// What gets lost while someone joins is sent again that soon. A second is usual, and would be
	// one of silence.
	settings.SetDTLSRetransmissionInterval(100 * time.Millisecond)
	s := &SFU{mux: mux, public: cfg.PublicIPs}
	if cfg.Listener != nil {
		s.tcp = ice.NewTCPMuxDefault(ice.TCPMuxParams{
			Listener:        cfg.Listener,
			ReadBufferSize:  32,
			WriteBufferSize: 256 << 10, // so one slow receiver cannot hold up the others
		})
		settings.SetICETCPMux(s.tcp)
		networks = append(networks, webrtc.NetworkTypeTCP4, webrtc.NetworkTypeTCP6)
	}
	settings.SetNetworkTypes(networks)
	if others, own := s.elsewhere(); len(others) > 0 {
		// In addition to our own addresses, not instead of them: people on the
		// same network often can't reach us by the public one. They all go with one
		// of ours, as the library stops listening where an address comes up twice.
		if err := settings.SetICEAddressRewriteRules(webrtc.ICEAddressRewriteRule{
			External:        others,
			Local:           own,
			AsCandidateType: webrtc.ICECandidateTypeHost,
			Mode:            webrtc.ICEAddressRewriteAppend,
		}); err != nil {
			s.Close()
			return nil, fmt.Errorf("use public address: %w", err)
		}
	}

	s.media, s.interceptors, s.settings = media, interceptors, settings
	return s, nil
}

// connection makes one for someone who joins. What is `next` to the network there also sees what
// is sent again.
func (s *SFU) connection(next ...interceptor.Factory) (*webrtc.PeerConnection, error) {
	settings, known := s.settings, false
	// Browsers try all ways to us, and then tell which one they take. When that gets lost, they
	// repeat it after a second. So the first way that they try will do until then.
	settings.SetICEBindingRequestHandler(func(*stun.Message, ice.Candidate, ice.Candidate, *ice.CandidatePair) bool {
		first := !known
		known = true
		return first
	})
	interceptors := &interceptor.Registry{}
	for _, i := range append(next, others{s.interceptors}) {
		interceptors.Add(i)
	}
	return webrtc.NewAPI(
		webrtc.WithMediaEngine(s.media),
		webrtc.WithInterceptorRegistry(interceptors),
		webrtc.WithSettingEngine(settings),
	).NewPeerConnection(webrtc.Configuration{})
}

// others are the interceptors that all connections have alike.
type others struct{ *interceptor.Registry }

func (o others) NewInterceptor(id string) (interceptor.Interceptor, error) { return o.Build(id) }

// elsewhere returns the public addresses that this machine doesn't have itself, and
// one that it has.
func (s *SFU) elsewhere() (public []string, own string) {
	seen := map[string]bool{}
	for _, a := range s.mux.GetListenAddresses() {
		if udp, ok := a.(*net.UDPAddr); ok {
			seen[udp.IP.String()] = true
			if own == "" {
				own = udp.IP.String()
			}
		}
	}
	for _, text := range s.public {
		if ip := net.ParseIP(text); ip != nil { // the library complains about others
			text = ip.String()
		}
		if !seen[text] {
			seen[text] = true
			public = append(public, text)
		}
	}
	return public, own
}

func (s *SFU) Close() error {
	err := s.mux.Close()
	if s.tcp != nil {
		err = errors.Join(err, s.tcp.Close())
	}
	return err
}

// red is Opus with copies of older sound in each packet (RFC 2198). Apps put them there before they
// encrypt, and send it as Opus. Only browsers that get it have to know, as they take it apart.
var red = webrtc.RTPCodecCapability{
	MimeType: "audio/red", ClockRate: 48000, Channels: 2,
	SDPFmtpLine:  "111/111",
	RTCPFeedback: []webrtc.RTCPFeedback{{Type: "nack"}},
}

// registerCodecs is limited to codecs whose packets can be built without
// looking inside the encrypted frame, which rules out H.264 and AV1.
func registerCodecs(m *webrtc.MediaEngine) error {
	feedback := []webrtc.RTCPFeedback{{Type: "ccm", Parameter: "fir"}, {Type: "nack"}, {Type: "nack", Parameter: "pli"}}
	if err := m.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2,
			SDPFmtpLine:  "minptime=10;useinbandfec=1",
			RTCPFeedback: []webrtc.RTCPFeedback{{Type: "nack"}},
		},
		PayloadType: 111,
	}, webrtc.RTPCodecTypeAudio); err != nil {
		return err
	}
	if err := m.RegisterCodec(webrtc.RTPCodecParameters{RTPCodecCapability: red, PayloadType: 63}, webrtc.RTPCodecTypeAudio); err != nil {
		return err
	}
	for _, c := range []struct {
		mime, fmtp string
		pt         webrtc.PayloadType
	}{
		{webrtc.MimeTypeVP9, "profile-id=0", 98},
		{webrtc.MimeTypeVP8, "", 96},
	} {
		if err := errors.Join(
			m.RegisterCodec(webrtc.RTPCodecParameters{
				RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: c.mime, ClockRate: 90000, SDPFmtpLine: c.fmtp, RTCPFeedback: feedback},
				PayloadType:        c.pt,
			}, webrtc.RTPCodecTypeVideo),
			m.RegisterCodec(webrtc.RTPCodecParameters{
				RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeRTX, ClockRate: 90000, SDPFmtpLine: fmt.Sprintf("apt=%d", c.pt)},
				PayloadType:        c.pt + 1,
			}, webrtc.RTPCodecTypeVideo)); err != nil {
			return err
		}
	}
	return nil
}
