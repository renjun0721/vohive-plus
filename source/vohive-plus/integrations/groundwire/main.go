package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Account struct {
	Username   string               `json:"username"`
	Password   string               `json:"password"`
	DeviceID   string               `json:"device_id"`
	Label      string               `json:"label"`
	AllDevices bool                 `json:"all_devices,omitempty"`
	DialRoutes map[string]DialRoute `json:"dial_routes,omitempty"`
}
type Config struct {
	Listen          string    `json:"listen"`
	Domain          string    `json:"domain"`
	TLSCert         string    `json:"tls_cert"`
	TLSKey          string    `json:"tls_key"`
	APIBase         string    `json:"api_base"`
	APISecret       string    `json:"api_secret"`
	APIMediaAddress string    `json:"api_media_address"`
	LANAddress      string    `json:"lan_address"`
	TailAddress     string    `json:"tail_address"`
	RTPMin          int       `json:"rtp_min"`
	RTPMax          int       `json:"rtp_max"`
	Accounts        []Account `json:"accounts"`
	Health          string    `json:"health"`
}
type Registration struct {
	URI               sip.Uri
	Source, Transport string
	Until             time.Time
}
type Bridge struct {
	cfg      Config
	api      *API
	auth     *authState
	accounts map[string]Account
	ua       *sipgo.UserAgent
	server   *sipgo.Server
	client   *sipgo.Client
	uas      *sipgo.DialogServerCache
	uac      *sipgo.DialogUA
	mu       sync.Mutex
	regs     map[string]Registration
	calls    map[string]*Call
	devices  map[string]*Call
	seen     map[string]time.Time
}
type Call struct {
	b        *Bridge
	account  Account
	media    *Media
	ctx      context.Context
	cancel   context.CancelFunc
	mu       sync.Mutex
	id       string
	in       *sipgo.DialogServerSession
	out      *sipgo.DialogClientSession
	answered bool
	finished bool
	events   chan CallView
}

var number = regexp.MustCompile(`^\+?[0-9]{1,32}$`)

func privateIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	if ip.To4() == nil {
		return false
	}
	_, lan, _ := net.ParseCIDR("192.168.100.0/24")
	_, tail, _ := net.ParseCIDR("100.64.0.0/10")
	return lan.Contains(ip) || tail.Contains(ip)
}
func sourceIP(source string) net.IP {
	host, _, e := net.SplitHostPort(source)
	if e != nil {
		return nil
	}
	return net.ParseIP(host)
}
func (b *Bridge) advertise(source string) string {
	ip := sourceIP(source)
	_, tail, _ := net.ParseCIDR("100.64.0.0/10")
	if tail.Contains(ip) {
		return b.cfg.TailAddress
	}
	return b.cfg.LANAddress
}
func respond(req *sip.Request, tx sip.ServerTransaction, code int, reason string) {
	_ = tx.Respond(sip.NewResponseFromRequest(req, code, reason, nil))
}

func newBridge(cfg Config) (*Bridge, error) {
	if cfg.RTPMin < 1024 || cfg.RTPMax < cfg.RTPMin || cfg.RTPMax > 65535 {
		return nil, errors.New("invalid RTP range")
	}
	if net.ParseIP(cfg.LANAddress) == nil || net.ParseIP(cfg.TailAddress) == nil {
		return nil, errors.New("invalid advertised address")
	}
	u, e := url.Parse(cfg.APIBase)
	if e != nil || u.Scheme != "http" || u.Host != "127.0.0.1:7575" {
		return nil, errors.New("API must be the existing loopback VoHive service")
	}
	b := &Bridge{cfg: cfg, auth: newAuth(), accounts: map[string]Account{}, regs: map[string]Registration{}, calls: map[string]*Call{}, devices: map[string]*Call{}, seen: map[string]time.Time{}}
	for _, a := range cfg.Accounts {
		if a.Username == "" || len(a.Password) < 20 || a.DeviceID == "" {
			return nil, errors.New("invalid SIP account")
		}
		if _, ok := b.accounts[a.Username]; ok {
			return nil, errors.New("duplicate SIP account")
		}
		if e := validateDialRoutes(a); e != nil {
			return nil, e
		}
		b.accounts[a.Username] = a
	}
	if cfg.APIMediaAddress != "" {
		if _, _, err := loopbackMediaTarget(cfg.APIMediaAddress); err != nil {
			return nil, err
		}
	}
	b.api = &API{base: cfg.APIBase, secret: cfg.APISecret, localMedia: cfg.APIMediaAddress, client: &http.Client{Transport: &http.Transport{Proxy: nil, MaxIdleConnsPerHost: 10}}}
	b.ua, e = sipgo.NewUA(sipgo.WithUserAgent("VoHive-Groundwire-Bridge/0.1"))
	if e != nil {
		return nil, e
	}
	b.server, e = sipgo.NewServer(b.ua)
	if e != nil {
		return nil, e
	}
	b.client, e = sipgo.NewClient(b.ua, sipgo.WithClientHostname(cfg.Domain))
	if e != nil {
		return nil, e
	}
	_, port, _ := net.SplitHostPort(cfg.Listen)
	p, _ := strconv.Atoi(port)
	contact := sip.ContactHeader{Address: sip.Uri{Scheme: "sip", User: "vohive", Host: cfg.Domain, Port: p, UriParams: sip.NewParams()}}
	contact.Address.UriParams.Add("transport", "tls")
	b.uas = sipgo.NewDialogServerCache(b.client, contact)
	b.uac = &sipgo.DialogUA{Client: b.client, ContactHDR: contact, RewriteContact: true}
	b.server.OnRegister(b.register)
	b.server.OnInvite(b.invite)
	b.server.OnAck(func(req *sip.Request, tx sip.ServerTransaction) { _ = b.uas.ReadAck(req, tx) })
	b.server.OnBye(b.bye)
	b.server.OnInfo(b.info)
	b.server.OnOptions(func(req *sip.Request, tx sip.ServerTransaction) {
		if !privateIP(sourceIP(req.Source())) {
			respond(req, tx, 403, "Forbidden")
			return
		}
		res := sip.NewResponseFromRequest(req, 200, "OK", nil)
		res.AppendHeader(sip.NewHeader("Allow", "INVITE, ACK, CANCEL, BYE, OPTIONS, INFO, REGISTER"))
		_ = tx.Respond(res)
	})
	return b, nil
}
func (b *Bridge) register(req *sip.Request, tx sip.ServerTransaction) {
	if !privateIP(sourceIP(req.Source())) {
		respond(req, tx, 403, "Forbidden")
		return
	}
	a, ok := b.auth.verify(req, b.accounts)
	if !ok {
		b.auth.challenge(req, tx)
		return
	}
	if req.To() == nil || req.To().Address.User != a.Username || req.From() == nil || req.From().Address.User != a.Username {
		respond(req, tx, 403, "Forbidden")
		return
	}
	contact := req.Contact()
	if contact == nil {
		respond(req, tx, 400, "Contact required")
		return
	}
	expiry := 600
	if h := req.GetHeader("Expires"); h != nil {
		n, e := strconv.Atoi(h.Value())
		if e != nil || n < 0 {
			respond(req, tx, 400, "Invalid expires")
			return
		}
		expiry = n
	}
	if v, ok := contact.Params.Get("expires"); ok {
		n, e := strconv.Atoi(v)
		if e != nil || n < 0 {
			respond(req, tx, 400, "Invalid expires")
			return
		}
		expiry = n
	}
	if expiry > 3600 {
		expiry = 3600
	}
	if req.Transport() != "TLS" {
		respond(req, tx, 403, "TLS required")
		return
	}
	b.mu.Lock()
	if expiry == 0 {
		delete(b.regs, a.Username)
	} else {
		b.regs[a.Username] = Registration{URI: contact.Address, Source: req.Source(), Transport: req.Transport(), Until: time.Now().Add(time.Duration(expiry) * time.Second)}
	}
	b.mu.Unlock()
	res := sip.NewResponseFromRequest(req, 200, "OK", nil)
	res.AppendHeader(sip.HeaderClone(contact))
	res.AppendHeader(sip.NewHeader("Expires", strconv.Itoa(expiry)))
	_ = tx.Respond(res)
	slog.Info("SIP registration updated", "account", a.Username, "expires", expiry)
}
func (b *Bridge) reserve(a Account) (*Call, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.devices[a.DeviceID] != nil {
		return nil, errors.New("device busy")
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &Call{b: b, account: a, ctx: ctx, cancel: cancel, events: make(chan CallView, 32)}
	b.devices[a.DeviceID] = c
	return c, nil
}
func (c *Call) setID(id string) bool {
	c.mu.Lock()
	c.id = id
	finished := c.finished
	c.mu.Unlock()
	if finished {
		return false
	}
	c.b.mu.Lock()
	defer c.b.mu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.finished {
		return false
	}
	c.b.calls[id] = c
	return true
}
func (c *Call) snapshot() (string, *Media, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.id, c.media, c.finished
}
func (c *Call) attachMedia(m *Media) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.finished {
		m.Close()
		return false
	}
	c.media = m
	return true
}
func (c *Call) control(method, action string) error {
	id, m, finished := c.snapshot()
	if id == "" || m == nil || (finished && method != "DELETE") {
		return errors.New("call not bound")
	}
	mediaID, lease := m.credentials()
	if mediaID == "" || lease == "" {
		return errors.New("media not connected")
	}
	path := "/phone/calls/" + url.PathEscape(id) + action
	var body any
	if method != "DELETE" {
		body = map[string]string{"media_id": mediaID}
	}
	return c.b.api.call(context.Background(), method, path, lease, body, nil)
}
func serverBye(ctx context.Context, d *sipgo.DialogServerSession) error {
	req := sip.NewRequest(sip.BYE, d.InviteRequest.Contact().Address)
	req.SetDestination(d.InviteRequest.Source())
	req.SetTransport(d.InviteRequest.Transport())
	return d.WriteBye(ctx, req)
}
func (c *Call) end(hangup bool) {
	c.mu.Lock()
	if c.finished {
		c.mu.Unlock()
		return
	}
	c.finished = true
	id, m := c.id, c.media
	c.mu.Unlock()
	c.cancel()
	if hangup && id != "" && m != nil {
		if e := c.control("DELETE", ""); e != nil {
			slog.Warn("VoHive call cleanup failed", "account", c.account.Username, "error", e)
		}
	}
	if m != nil {
		m.Close()
	}
	c.b.mu.Lock()
	if c.b.devices[c.account.DeviceID] == c {
		delete(c.b.devices, c.account.DeviceID)
	}
	if c.b.calls[id] == c {
		delete(c.b.calls, id)
	}
	c.b.mu.Unlock()
	slog.Info("bridge call finished", "account", c.account.Username)
}
func (c *Call) dtmf(digit string) {
	id, m, finished := c.snapshot()
	if finished || m == nil || id == "" {
		return
	}
	if e := c.b.api.call(c.ctx, "POST", "/phone/calls/"+url.PathEscape(id)+"/dtmf", m.lease, map[string]string{"digit": digit}, nil); e != nil {
		slog.Warn("DTMF failed", "account", c.account.Username)
	}
}
func (c *Call) enableDTMF() {
	c.mu.Lock()
	m := c.media
	c.mu.Unlock()
	if m != nil {
		m.mu.Lock()
		m.dtmf = c.dtmf
		m.mu.Unlock()
	}
}

func (b *Bridge) invite(req *sip.Request, tx sip.ServerTransaction) {
	if !privateIP(sourceIP(req.Source())) {
		respond(req, tx, 403, "Forbidden")
		return
	}
	// Existing dialog updates cannot start another modem call.
	if req.To() != nil {
		if tag, _ := req.To().Params.Get("tag"); tag != "" {
			respond(req, tx, 488, "Session update unavailable")
			return
		}
	}
	a, ok := b.auth.verify(req, b.accounts)
	if !ok {
		b.auth.challenge(req, tx)
		return
	}
	a, callee, routeErr := a.selectOutbound(req.Recipient.User)
	if routeErr != nil {
		respond(req, tx, 484, "Invalid number")
		return
	}
	if _, _, e := parseAudio(req.Body(), func(ip net.IP) bool { return privateIP(ip) && ip.Equal(sourceIP(req.Source())) }); e != nil {
		respond(req, tx, 488, "Enable PCMU and private RTP audio")
		return
	}
	c, e := b.reserve(a)
	if e != nil {
		respond(req, tx, 486, "Busy Here")
		return
	}
	dialog, e := b.uas.ReadInvite(req, tx)
	if e != nil {
		c.end(false)
		respond(req, tx, 400, "Invalid INVITE")
		return
	}
	c.mu.Lock()
	c.in = dialog
	c.mu.Unlock()
	defer dialog.Close()
	_ = dialog.Respond(100, "Trying", nil)
	go func() { <-dialog.Context().Done(); c.end(true) }()
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	m, e := newMedia(ctx, b.api, b.advertise(req.Source()), b.cfg.RTPMin, b.cfg.RTPMax)
	cancel()
	if e != nil {
		_ = dialog.Respond(503, "Media unavailable", nil)
		c.end(false)
		return
	}
	if !c.attachMedia(m) {
		return
	}
	if e = m.SetRemote(req.Body(), func(ip net.IP) bool { return privateIP(ip) && ip.Equal(sourceIP(req.Source())) }); e != nil {
		_ = dialog.Respond(488, "Invalid media", nil)
		c.end(false)
		return
	}
	var result CallView
	e = b.api.call(c.ctx, "POST", "/phone/calls", m.lease, map[string]string{"device_id": a.DeviceID, "callee": callee, "media_id": m.id}, &result)
	if e != nil {
		_ = dialog.Respond(503, "VoHive call unavailable", nil)
		c.end(false)
		return
	}
	if !c.setID(result.CallID) {
		_ = c.control("DELETE", "")
		return
	}
	c.enableDTMF()
	_, _, finished := c.snapshot()
	if finished {
		_ = c.control("DELETE", "")
		return
	}
	_ = dialog.Respond(180, "Ringing", nil)
	// The modem may connect before the create-call response is delivered.
	var active struct {
		Calls []CallView `json:"calls"`
	}
	if b.api.call(c.ctx, "GET", "/phone/calls/active", "", nil, &active) == nil {
		for _, v := range active.Calls {
			if v.CallID == result.CallID {
				c.events <- v
			}
		}
	}
	timer := time.NewTimer(100 * time.Second)
	defer timer.Stop()
	for {
		select {
		case v := <-c.events:
			if terminal(v.Status) {
				c.mu.Lock()
				answered := c.answered
				c.mu.Unlock()
				if answered {
					byeCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
					_ = serverBye(byeCtx, dialog)
					cancel()
				} else {
					_ = dialog.Respond(480, "Call ended", nil)
				}
				c.end(false)
				return
			}
			if v.Status == "connected" {
				c.mu.Lock()
				answered := c.answered
				c.answered = true
				c.mu.Unlock()
				if !answered {
					if e := dialog.RespondSDP(m.SDP()); e != nil {
						c.end(true)
						return
					}
					if !timer.Stop() {
						select {
						case <-timer.C:
						default:
						}
					}
				}
			}
		case <-timer.C:
			_ = dialog.Respond(408, "Call timeout", nil)
			c.end(true)
			return
		case <-c.ctx.Done():
			return
		}
	}
}
func terminal(s string) bool {
	switch s {
	case "completed", "missed", "rejected", "busy", "failed":
		return true
	}
	return false
}

func (b *Bridge) onEvent(e PhoneEvent) {
	b.mu.Lock()
	c := b.calls[e.Call.CallID]
	b.mu.Unlock()
	if c != nil {
		select {
		case c.events <- e.Call:
		case <-c.ctx.Done():
		}
		return
	}
	if e.Call.Direction == "inbound" && (e.Call.Status == "ringing" || e.Call.Status == "waiting") {
		go b.incoming(e.Call)
	}
}
func (b *Bridge) incoming(v CallView) {
	// SSE reconnects include a history buffer. An old ringing event must never
	// create a fresh handset call; confirm the exact current backend identity.
	var current struct {
		Calls []CallView `json:"calls"`
	}
	checkCtx, checkCancel := context.WithTimeout(context.Background(), 4*time.Second)
	err := b.api.call(checkCtx, "GET", "/phone/calls/active", "", nil, &current)
	checkCancel()
	if err != nil {
		return
	}
	live := false
	for _, active := range current.Calls {
		if active.CallID == v.CallID && active.DeviceID == v.DeviceID && active.Direction == "inbound" && (active.Status == "ringing" || active.Status == "waiting") {
			live = true
			break
		}
	}
	if !live {
		return
	}
	b.mu.Lock()
	now := time.Now()
	for id, t := range b.seen {
		if now.Sub(t) > 10*time.Minute {
			delete(b.seen, id)
		}
	}
	if _, ok := b.seen[v.CallID]; ok {
		b.mu.Unlock()
		return
	}
	var a Account
	var reg Registration
	found := false
	// Prefer an explicitly bound account over the catch-all, deterministically.
	for _, username := range b.incomingAccountOrder(v.DeviceID) {
		account := b.accounts[username]
		r, ok := b.regs[username]
		if account.acceptsIncoming(v.DeviceID) && ok && now.Before(r.Until) {
			a, reg, found = account.forDevice(v.DeviceID), r, true
			break
		}
	}
	if !found {
		b.mu.Unlock()
		return
	}
	b.seen[v.CallID] = now
	b.mu.Unlock()
	c, e := b.reserve(a)
	if e != nil {
		return
	}
	if !c.setID(v.CallID) {
		return
	}
	defer c.end(false)
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	m, e := prepareMedia(ctx, b.api, b.advertise(reg.Source), b.cfg.RTPMin, b.cfg.RTPMax)
	cancel()
	if e != nil {
		slog.Warn("incoming media unavailable", "account", a.Username)
		return
	}
	if !c.attachMedia(m) {
		return
	}
	req := sip.NewRequest(sip.INVITE, reg.URI)
	req.SetTransport(reg.Transport)
	req.SetDestination(reg.Source)
	req.SetBody(m.SDP())
	req.AppendHeader(sip.NewHeader("Content-Type", "application/sdp"))
	caller := v.Peer
	if !number.MatchString(caller) {
		caller = "anonymous"
	}
	fromParams := sip.NewParams()
	fromParams.Add("tag", randomHex(12))
	display := caller
	if a.AllDevices {
		display = a.Label + " · " + caller
	}
	req.AppendHeader(&sip.FromHeader{DisplayName: display, Address: sip.Uri{Scheme: "sip", User: caller, Host: b.cfg.Domain}, Params: fromParams})
	dialog, e := b.uac.WriteInvite(c.ctx, req)
	if e != nil {
		slog.Warn("handset INVITE failed", "account", a.Username, "error", e)
		return
	}
	c.mu.Lock()
	c.out = dialog
	c.mu.Unlock()
	defer dialog.Close()
	// A modem end must cancel the ringing handset promptly, not answer a later call.
	go func() {
		for {
			select {
			case event := <-c.events:
				if terminal(event.Status) {
					c.cancel()
					return
				}
			case <-c.ctx.Done():
				return
			}
		}
	}()
	answerCtx, answerCancel := context.WithTimeout(c.ctx, 50*time.Second)
	e = dialog.WaitAnswer(answerCtx, sipgo.AnswerOptions{})
	answerCancel()
	if e != nil {
		slog.Info("handset answer unavailable", "account", a.Username, "error", e)
		var response *sipgo.ErrDialogResponse
		if errors.As(e, &response) && (response.Res.StatusCode == 486 || response.Res.StatusCode == 603) {
			rejectCtx, rejectCancel := context.WithTimeout(c.ctx, 10*time.Second)
			if m.connect(rejectCtx) == nil {
				_ = c.control("POST", "/reject")
			}
			rejectCancel()
		}
		return
	}
	if e = dialog.Ack(c.ctx); e != nil {
		slog.Warn("handset ACK failed", "account", a.Username, "error", e)
		return
	}
	if e = m.SetRemote(dialog.InviteResponse.Body(), func(ip net.IP) bool { return privateIP(ip) && ip.Equal(sourceIP(reg.Source)) }); e != nil {
		slog.Warn("handset audio rejected", "account", a.Username, "error", e)
		byeCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		_ = dialog.Bye(byeCtx)
		cancel()
		return
	}
	connectCtx, connectCancel := context.WithTimeout(c.ctx, 10*time.Second)
	e = m.connect(connectCtx)
	connectCancel()
	if e != nil {
		slog.Warn("incoming WebRTC connect failed", "account", a.Username, "error", e)
		byeCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		_ = dialog.Bye(byeCtx)
		cancel()
		return
	}
	c.enableDTMF()
	if e = c.control("POST", "/answer"); e != nil {
		slog.Warn("VoHive answer failed", "account", a.Username, "error", e)
		byeCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		_ = dialog.Bye(byeCtx)
		cancel()
		return
	}
	c.mu.Lock()
	c.answered = true
	c.mu.Unlock()
	select {
	case <-c.ctx.Done():
	case <-dialog.Context().Done():
	}
	_, _, finished := c.snapshot()
	if !finished {
		byeCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		_ = dialog.Bye(byeCtx)
		cancel()
	}
}

func (b *Bridge) findSIP(req *sip.Request) (*Call, bool) {
	if req.CallID() == nil {
		return nil, false
	}
	id := req.CallID().Value()
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.devices {
		c.mu.Lock()
		in, out := c.in, c.out
		c.mu.Unlock()
		if in != nil && in.InviteRequest.CallID().Value() == id {
			return c, true
		}
		if out != nil && out.InviteRequest.CallID().Value() == id {
			return c, false
		}
	}
	return nil, false
}
func (b *Bridge) bye(req *sip.Request, tx sip.ServerTransaction) {
	c, in := b.findSIP(req)
	if c == nil {
		respond(req, tx, 481, "Call does not exist")
		return
	}
	// Dialog caches verify both dialog tags. The source must also remain private.
	if !privateIP(sourceIP(req.Source())) {
		respond(req, tx, 403, "Forbidden")
		return
	}
	var e error
	if in {
		e = b.uas.ReadBye(req, tx)
	} else {
		id, err := sip.DialogIDFromRequestUAC(req)
		if err != nil || id != c.out.ID {
			respond(req, tx, 481, "Call does not exist")
			return
		}
		e = c.out.ReadBye(req, tx)
	}
	if e != nil {
		respond(req, tx, 481, "Call does not exist")
		return
	}
	c.end(true)
}
func (b *Bridge) info(req *sip.Request, tx sip.ServerTransaction) {
	if !privateIP(sourceIP(req.Source())) {
		respond(req, tx, 403, "Forbidden")
		return
	}
	c, in := b.findSIP(req)
	if c == nil {
		respond(req, tx, 481, "Call does not exist")
		return
	}
	if in {
		if _, e := b.uas.MatchDialogRequest(req); e != nil {
			respond(req, tx, 481, "Call does not exist")
			return
		}
	} else {
		id, e := sip.DialogIDFromRequestUAC(req)
		if e != nil || id != c.out.ID {
			respond(req, tx, 481, "Call does not exist")
			return
		}
	}
	digit := ""
	for _, l := range strings.Split(string(req.Body()), "\n") {
		p := strings.SplitN(strings.TrimSpace(l), "=", 2)
		if len(p) == 2 && strings.EqualFold(strings.TrimSpace(p[0]), "Signal") {
			digit = strings.TrimSpace(p[1])
		}
	}
	if len(digit) != 1 || !strings.Contains("0123456789*#", digit) {
		respond(req, tx, 400, "Invalid DTMF")
		return
	}
	c.dtmf(digit)
	respond(req, tx, 200, "OK")
}
func (b *Bridge) reconcile(ctx context.Context) {
	var active struct {
		Calls []CallView `json:"calls"`
	}
	if e := b.api.call(ctx, "GET", "/phone/calls/active", "", nil, &active); e != nil {
		return
	}
	ids := map[string]bool{}
	for _, v := range active.Calls {
		ids[v.CallID] = true
		b.onEvent(PhoneEvent{Call: v})
	}
	b.mu.Lock()
	var gone []*Call
	for id, c := range b.calls {
		if !ids[id] {
			gone = append(gone, c)
		}
	}
	b.mu.Unlock()
	for _, c := range gone {
		select {
		case c.events <- CallView{Status: "completed"}:
		case <-c.ctx.Done():
		}
	}
}
func (b *Bridge) health(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	accounts := []map[string]any{}
	for user, a := range b.accounts {
		reg, ok := b.regs[user]
		busy := false
		for _, c := range b.devices {
			if c.account.Username == user {
				busy = true
				break
			}
		}
		accounts = append(accounts, map[string]any{"username": user, "label": a.Label, "device_id": a.DeviceID, "all_devices": a.AllDevices, "dial_routes": a.DialRoutes, "registered": ok && time.Now().Before(reg.Until), "busy": busy})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"service": "vohive-groundwire", "accounts": accounts, "active_calls": len(b.devices), "mode": "private-tls-rtp"})
}
func main() {
	path := "/etc/vohive-groundwire/config.json"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		panic(e)
	}
	var cfg Config
	if e = json.Unmarshal(raw, &cfg); e != nil {
		panic(e)
	}
	b, e := newBridge(cfg)
	if e != nil {
		panic(e)
	}
	defer b.ua.Close()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		for ctx.Err() == nil {
			b.reconcile(ctx)
			e := b.api.events(ctx, b.onEvent)
			if ctx.Err() != nil {
				return
			}
			slog.Warn("VoHive event stream reconnect", "error", e)
			select {
			case <-time.After(3 * time.Second):
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				b.reconcile(ctx)
			case <-ctx.Done():
				return
			}
		}
	}()
	health := &http.Server{Addr: cfg.Health, Handler: http.HandlerFunc(b.health), ReadHeaderTimeout: 3 * time.Second}
	go health.ListenAndServe()
	defer health.Close()
	_, e = tls.LoadX509KeyPair(cfg.TLSCert, cfg.TLSKey)
	if e != nil {
		panic(e)
	}
	go func() {
		slog.Info("Groundwire TLS listener starting", "listen", cfg.Listen, "domain", cfg.Domain)
		if e := b.server.ListenAndServeTLS(ctx, "tls", cfg.Listen, &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			cert, err := tls.LoadX509KeyPair(cfg.TLSCert, cfg.TLSKey)
			return &cert, err
		}}); e != nil && ctx.Err() == nil {
			slog.Error("SIP listener failed", "error", e)
			stop()
		}
	}()
	<-ctx.Done()
	b.mu.Lock()
	calls := make([]*Call, 0, len(b.devices))
	for _, c := range b.devices {
		calls = append(calls, c)
	}
	b.mu.Unlock()
	for _, c := range calls {
		c.end(true)
	}
	fmt.Println("VoHive Groundwire bridge stopped")
}
