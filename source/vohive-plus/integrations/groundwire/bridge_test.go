package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"fmt"
	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
	"github.com/icholy/digest"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDigestRejectsReplayWrongPasswordAndChangedURI(t *testing.T) {
	a := newAuth()
	account := Account{Username: "fixture", Password: "fixture-password-not-real", DeviceID: "fake"}
	accounts := map[string]Account{"fixture": account}
	req := sip.NewRequest(sip.REGISTER, sip.Uri{Scheme: "sip", Host: "example.invalid"})
	nonce := a.nonce()
	makeAuth := func(password, uri string, count int) string {
		c, e := digest.Digest(&digest.Challenge{Realm: realm, Nonce: nonce, Algorithm: "MD5", QOP: []string{"auth"}}, digest.Options{Method: "REGISTER", URI: uri, Username: "fixture", Password: password, Count: count, Cnonce: "fixture-client"})
		if e != nil {
			t.Fatal(e)
		}
		return c.String()
	}
	req.AppendHeader(sip.NewHeader("Authorization", makeAuth("wrong", req.Recipient.String(), 1)))
	if _, ok := a.verify(req, accounts); ok {
		t.Fatal("wrong password accepted")
	}
	req.RemoveHeader("Authorization")
	req.AppendHeader(sip.NewHeader("Authorization", makeAuth(account.Password, req.Recipient.String(), 1)))
	if _, ok := a.verify(req, accounts); !ok {
		t.Fatal("valid auth rejected")
	}
	if _, ok := a.verify(req, accounts); ok {
		t.Fatal("replay accepted")
	}
	req.RemoveHeader("Authorization")
	req.AppendHeader(sip.NewHeader("Authorization", makeAuth(account.Password, "sip:other.invalid", 2)))
	if _, ok := a.verify(req, accounts); ok {
		t.Fatal("changed URI accepted")
	}
}
func TestAudioRejectsPublicCodecAndSecureProfileMismatch(t *testing.T) {
	good := []byte("v=0\r\no=f 1 1 IN IP4 127.0.0.1\r\ns=f\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 40000 RTP/AVP 0 101\r\na=rtpmap:101 telephone-event/8000\r\n")
	if _, pt, e := parseAudio(good, privateIP); e != nil || pt != 101 {
		t.Fatalf("valid SDP: %v %d", e, pt)
	}
	for _, s := range []string{strings.ReplaceAll(string(good), "127.0.0.1", "203.0.113.1"), strings.ReplaceAll(string(good), "RTP/AVP", "RTP/SAVP"), strings.ReplaceAll(string(good), "RTP/AVP 0 101", "RTP/AVP 8 101")} {
		if _, _, e := parseAudio([]byte(s), privateIP); e == nil {
			t.Fatal("unsupported/unsafe audio accepted")
		}
	}
}

type fixture struct {
	b                                                     *Bridge
	api                                                   *httptest.Server
	phone                                                 *sipgo.UserAgent
	client                                                *sipgo.Client
	uas                                                   *sipgo.DialogServerCache
	contact                                               sip.ContactHeader
	uri                                                   sip.Uri
	password                                              string
	rtp                                                   *net.UDPConn
	mu                                                    sync.Mutex
	pcs                                                   []*webrtc.PeerConnection
	call                                                  *CallView
	deletes, answers, rejects, rejectStatus, mediaCreated atomic.Int32
	mediaUp, mediaDown                                    atomic.Uint64
	incoming                                              chan *sipgo.DialogServerSession
	done                                                  chan struct{}
}

func setupFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{password: "fixture-password-never-production", incoming: make(chan *sipgo.DialogServerSession, 2), done: make(chan struct{})}
	listener, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	cfg := Config{Listen: listener.Addr().String(), Domain: "127.0.0.1", APIBase: "http://127.0.0.1:7575", APISecret: "fixture", LANAddress: "127.0.0.1", TailAddress: "127.0.0.1", RTPMin: 63000, RTPMax: 63031, Accounts: []Account{{Username: "fixture", Password: f.password, DeviceID: "fake", Label: "fixture"}}}
	f.b, e = newBridge(cfg)
	if e != nil {
		t.Fatal(e)
	}
	f.api = httptest.NewServer(http.HandlerFunc(f.handleAPI))
	f.b.api = &API{base: f.api.URL, secret: "fixture", client: f.api.Client()}
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fixture"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true}
	der, e := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if e != nil {
		t.Fatal(e)
	}
	cert, _ := x509.ParseCertificate(der)
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	tlsListener := tls.NewListener(listener, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12})
	go f.b.server.ServeTLS(tlsListener)
	f.phone, e = sipgo.NewUA(sipgo.WithUserAgenTLSConfig(&tls.Config{RootCAs: roots, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12}))
	if e != nil {
		t.Fatal(e)
	}
	f.client, e = sipgo.NewClient(f.phone, sipgo.WithClientHostname("127.0.0.1"))
	if e != nil {
		t.Fatal(e)
	}
	f.rtp, e = net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if e != nil {
		t.Fatal(e)
	}
	f.contact = sip.ContactHeader{Address: sip.Uri{Scheme: "sip", User: "fixture", Host: "127.0.0.1", Port: 59999, UriParams: sip.NewParams()}}
	f.contact.Address.UriParams.Add("transport", "tls")
	f.uas = sipgo.NewDialogServerCache(f.client, f.contact)
	phoneServer, _ := sipgo.NewServer(f.phone)
	phoneServer.OnAck(func(r *sip.Request, tx sip.ServerTransaction) { _ = f.uas.ReadAck(r, tx) })
	phoneServer.OnBye(func(r *sip.Request, tx sip.ServerTransaction) { _ = f.uas.ReadBye(r, tx) })
	phoneServer.OnInvite(func(r *sip.Request, tx sip.ServerTransaction) {
		if code := f.rejectStatus.Load(); code != 0 {
			respond(r, tx, int(code), "Busy Here")
			return
		}
		d, e := f.uas.ReadInvite(r, tx)
		if e != nil {
			return
		}
		_ = d.Respond(180, "Ringing", nil)
		f.incoming <- d
		_ = d.RespondSDP(f.SDP())
	})
	_, p, _ := net.SplitHostPort(listener.Addr().String())
	var port int
	_, _ = fmtSscanf(p, &port)
	f.uri = sip.Uri{Scheme: "sip", Host: "127.0.0.1", Port: port, UriParams: sip.NewParams()}
	t.Cleanup(func() {
		close(f.done)
		f.b.mu.Lock()
		var calls []*Call
		for _, c := range f.b.devices {
			calls = append(calls, c)
		}
		f.b.mu.Unlock()
		for _, c := range calls {
			c.end(false)
		}
		f.phone.Close()
		f.b.ua.Close()
		tlsListener.Close()
		f.rtp.Close()
		f.mu.Lock()
		pcs := append([]*webrtc.PeerConnection{}, f.pcs...)
		f.mu.Unlock()
		for _, pc := range pcs {
			pc.Close()
		}
		f.api.Close()
	})
	return f
}
func fmtSscanf(s string, n *int) (int, error) { v, e := strconv.Atoi(s); *n = v; return 1, e }
func (f *fixture) SDP() []byte {
	return []byte(fmt.Sprintf("v=0\r\no=f 1 1 IN IP4 127.0.0.1\r\ns=f\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio %d RTP/AVP 0 101\r\na=rtpmap:0 PCMU/8000\r\na=rtpmap:101 telephone-event/8000\r\na=sendrecv\r\n", f.rtp.LocalAddr().(*net.UDPAddr).Port))
}
func (f *fixture) handleAPI(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		http.Error(w, "auth required", 401)
		return
	}
	if r.URL.Path == "/api/phone/media" {
		f.mediaCreated.Add(1)
		var body struct {
			SDP string `json:"sdp"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		pc, e := webrtc.NewPeerConnection(webrtc.Configuration{})
		if e != nil {
			http.Error(w, "pc", 500)
			return
		}
		f.mu.Lock()
		f.pcs = append(f.pcs, pc)
		f.mu.Unlock()
		track, _ := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypePCMU, ClockRate: 8000, Channels: 1}, "voice", "fixture")
		sender, _ := pc.AddTrack(track)
		go func() {
			b := make([]byte, 1500)
			for {
				if _, _, e := sender.Read(b); e != nil {
					return
				}
			}
		}()
		pc.OnTrack(func(remote *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
			for {
				if _, _, e := remote.ReadRTP(); e != nil {
					return
				}
				f.mediaUp.Add(1)
			}
		})
		if pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: body.SDP}) != nil {
			http.Error(w, "offer", 400)
			return
		}
		answer, _ := pc.CreateAnswer(nil)
		g := webrtc.GatheringCompletePromise(pc)
		_ = pc.SetLocalDescription(answer)
		<-g
		go func() {
			t := time.NewTicker(20 * time.Millisecond)
			defer t.Stop()
			var seq uint16
			for {
				select {
				case <-f.done:
					return
				case <-t.C:
					seq++
					_ = track.WriteRTP(&rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 0, SequenceNumber: seq, Timestamp: uint32(seq) * 160, SSRC: 123}, Payload: make([]byte, 160)})
				}
			}
		}()
		_ = json.NewEncoder(w).Encode(map[string]string{"media_id": "fixture-media", "lease": "fixture-lease", "sdp": pc.LocalDescription().SDP})
		return
	}
	if r.URL.Path == "/api/phone/calls" && r.Method == "POST" {
		v := CallView{CallID: "fixture-out", DeviceID: "fake", Status: "connected", Direction: "outbound"}
		f.mu.Lock()
		f.call = &v
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(v)
		go func() { time.Sleep(150 * time.Millisecond); f.b.onEvent(PhoneEvent{Call: v}) }()
		return
	}
	if r.URL.Path == "/api/phone/calls/active" {
		f.mu.Lock()
		calls := []CallView{}
		if f.call != nil {
			calls = append(calls, *f.call)
		}
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"calls": calls})
		return
	}
	if r.Method == "DELETE" {
		f.deletes.Add(1)
		f.mu.Lock()
		f.call = nil
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
		return
	}
	if strings.HasSuffix(r.URL.Path, "/answer") {
		f.answers.Add(1)
	}
	if strings.HasSuffix(r.URL.Path, "/reject") {
		f.rejects.Add(1)
	}
	_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}
func (f *fixture) register(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req := sip.NewRequest(sip.REGISTER, f.uri)
	req.SetTransport("tls")
	req.AppendHeader(&f.contact)
	req.AppendHeader(&sip.FromHeader{Address: sip.Uri{Scheme: "sip", User: "fixture", Host: "127.0.0.1"}, Params: sip.NewParams()})
	req.AppendHeader(&sip.ToHeader{Address: sip.Uri{Scheme: "sip", User: "fixture", Host: "127.0.0.1"}, Params: sip.NewParams()})
	res, e := f.client.Do(ctx, req)
	if e != nil || res.StatusCode != 401 {
		t.Fatalf("challenge %v %v", res, e)
	}
	res, e = f.client.DoDigestAuth(ctx, req, res, sipgo.DigestAuth{Username: "fixture", Password: f.password})
	if e != nil || res.StatusCode != 200 {
		t.Fatalf("registration %v %v", res, e)
	}
}
func wait(t *testing.T, fn func() bool) {
	t.Helper()
	until := time.Now().Add(8 * time.Second)
	for time.Now().Before(until) {
		if fn() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition timeout")
}
func (f *fixture) testAudio(t *testing.T) {
	f.testAudioForDevice(t, "fake")
}
func (f *fixture) testAudioForDevice(t *testing.T, device string) {
	t.Helper()
	f.b.mu.Lock()
	c := f.b.devices[device]
	f.b.mu.Unlock()
	if c == nil {
		t.Fatal("no call")
	}
	_, m, _ := c.snapshot()
	target := &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: m.udp.LocalAddr().(*net.UDPAddr).Port}
	attacker, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if e != nil {
		t.Fatal(e)
	}
	fake := rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 0, SequenceNumber: 900, SSRC: 999}, Payload: make([]byte, 160)}
	fakeRaw, _ := fake.Marshal()
	_, _ = attacker.WriteToUDP(fakeRaw, target)
	attacker.Close()
	time.Sleep(40 * time.Millisecond)
	if m.fromPhone.Load() != 0 {
		t.Fatal("RTP accepted from unnegotiated source port")
	}
	for i := 0; i < 30; i++ {
		p := rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 0, SequenceNumber: uint16(i), Timestamp: uint32(i * 160), SSRC: 456}, Payload: make([]byte, 160)}
		raw, _ := p.Marshal()
		_, _ = f.rtp.WriteToUDP(raw, target)
		time.Sleep(20 * time.Millisecond)
	}
	wait(t, func() bool { return f.mediaUp.Load() > 0 && m.toPhone.Load() > 0 })
	_ = f.rtp.SetReadDeadline(time.Now().Add(2 * time.Second))
	b := make([]byte, 1500)
	n, _, e := f.rtp.ReadFromUDP(b)
	if e != nil {
		t.Fatal(e)
	}
	var p rtp.Packet
	if p.Unmarshal(b[:n]) != nil || p.PayloadType != 0 {
		t.Fatal("bad returned audio")
	}
}
func TestPrivateTLSOutboundAndBidirectionalMedia(t *testing.T) {
	f := setupFixture(t)
	f.register(t)
	cache := sipgo.NewDialogClientCache(f.client, f.contact)
	uri := f.uri
	uri.User = "12345"
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req := sip.NewRequest(sip.INVITE, uri)
	req.SetTransport("tls")
	req.SetBody(f.SDP())
	req.AppendHeader(sip.NewHeader("Content-Type", "application/sdp"))
	d, e := cache.WriteInvite(ctx, req)
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	if e = d.WaitAnswer(ctx, sipgo.AnswerOptions{Username: "fixture", Password: f.password}); e != nil {
		t.Fatal(e)
	}
	if e = d.Ack(ctx); e != nil {
		t.Fatal(e)
	}
	f.testAudio(t)
	if e = d.Bye(ctx); e != nil {
		t.Fatal(e)
	}
	wait(t, func() bool { return f.deletes.Load() == 1 })
	f.b.mu.Lock()
	n := len(f.b.devices)
	f.b.mu.Unlock()
	if n != 0 {
		t.Fatal("device reservation leaked")
	}
}
func (f *fixture) incomingCall(id string) {
	v := CallView{CallID: id, DeviceID: "fake", Direction: "inbound", Peer: "12345", Status: "ringing"}
	f.mu.Lock()
	f.call = &v
	f.mu.Unlock()
	f.b.incoming(v)
}
func TestPrivateTLSIncomingAndRemoteHangup(t *testing.T) {
	f := setupFixture(t)
	f.register(t)
	go f.incomingCall("fixture-in")
	var d *sipgo.DialogServerSession
	select {
	case d = <-f.incoming:
	case <-time.After(8 * time.Second):
		t.Fatal("no incoming INVITE over registered TLS flow")
	}
	defer d.Close()
	wait(t, func() bool { return f.answers.Load() == 1 })
	f.testAudio(t)
	f.b.onEvent(PhoneEvent{Call: CallView{CallID: "fixture-in", Status: "completed"}})
	wait(t, func() bool { return d.LoadState() == sip.DialogStateEnded })
	wait(t, func() bool { f.b.mu.Lock(); defer f.b.mu.Unlock(); return len(f.b.devices) == 0 })
	if f.deletes.Load() != 0 {
		t.Fatal("remote end caused unnecessary modem hangup")
	}
}
func TestIncomingRejectNeverAnswersModem(t *testing.T) {
	f := setupFixture(t)
	f.register(t)
	f.rejectStatus.Store(486)
	go f.incomingCall("fixture-reject")
	wait(t, func() bool { return f.rejects.Load() == 1 })
	wait(t, func() bool { f.b.mu.Lock(); defer f.b.mu.Unlock(); return len(f.b.devices) == 0 })
	if f.answers.Load() != 0 || f.deletes.Load() != 0 {
		t.Fatal("reject answered or hung up a different call")
	}
}
func TestHistoricalIncomingEventNeverRingsHandset(t *testing.T) {
	f := setupFixture(t)
	f.register(t)
	f.b.incoming(CallView{CallID: "old-call", DeviceID: "fake", Direction: "inbound", Status: "ringing"})
	if f.mediaCreated.Load() != 0 {
		t.Fatal("historical call created media")
	}
	select {
	case <-f.incoming:
		t.Fatal("historical call rang handset")
	default:
	}
}
func TestDeviceReservationAndClosedCallCannotBeRebound(t *testing.T) {
	f := setupFixture(t)
	a := f.b.accounts["fixture"]
	c, e := f.b.reserve(a)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.b.reserve(a); e == nil {
		t.Fatal("same device reserved twice")
	}
	c.end(false)
	if c.setID("late-result") {
		t.Fatal("closed call rebound")
	}
	f.b.mu.Lock()
	n := len(f.b.calls)
	f.b.mu.Unlock()
	if n != 0 {
		t.Fatal("late call map entry leaked")
	}
}
