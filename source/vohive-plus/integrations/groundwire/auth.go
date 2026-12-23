package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"github.com/emiago/sipgo/sip"
	"github.com/icholy/digest"
	"strconv"
	"strings"
	"sync"
	"time"
)

const realm = "VoHive-Groundwire"

type authState struct {
	mu     sync.Mutex
	key    []byte
	counts map[string]nonceCount
}
type nonceCount struct {
	n     int
	until time.Time
}

func newAuth() *authState {
	key := make([]byte, 32)
	if _, e := rand.Read(key); e != nil {
		panic(e)
	}
	return &authState{key: key, counts: make(map[string]nonceCount)}
}
func (a *authState) nonce() string {
	s := strconv.FormatInt(time.Now().Unix(), 10) + ":" + randomHex(12)
	h := hmac.New(sha256.New, a.key)
	h.Write([]byte(s))
	return s + ":" + hex.EncodeToString(h.Sum(nil))
}
func (a *authState) valid(n string) bool {
	p := strings.Split(n, ":")
	if len(p) != 3 {
		return false
	}
	t, e := strconv.ParseInt(p[0], 10, 64)
	if e != nil || time.Now().Unix()-t > 300 || t > time.Now().Unix()+5 {
		return false
	}
	h := hmac.New(sha256.New, a.key)
	h.Write([]byte(p[0] + ":" + p[1]))
	return hmac.Equal([]byte(p[2]), []byte(hex.EncodeToString(h.Sum(nil))))
}
func (a *authState) challenge(req *sip.Request, tx sip.ServerTransaction) {
	res := sip.NewResponseFromRequest(req, 401, "Unauthorized", nil)
	c := digest.Challenge{Realm: realm, Nonce: a.nonce(), Algorithm: "MD5", QOP: []string{"auth"}}
	res.AppendHeader(sip.NewHeader("WWW-Authenticate", c.String()))
	_ = tx.Respond(res)
}
func (a *authState) verify(req *sip.Request, accounts map[string]Account) (Account, bool) {
	h := req.GetHeader("Authorization")
	if h == nil {
		return Account{}, false
	}
	c, e := digest.ParseCredentials(h.Value())
	if e != nil {
		return Account{}, false
	}
	account, ok := accounts[c.Username]
	if !ok || c.Realm != realm || c.URI != req.Recipient.String() || !a.valid(c.Nonce) || c.Nc < 1 || c.Cnonce == "" || c.QOP != "auth" {
		return Account{}, false
	}
	expected, e := digest.Digest(&digest.Challenge{Realm: realm, Nonce: c.Nonce, Algorithm: "MD5", QOP: []string{"auth"}}, digest.Options{Method: string(req.Method), URI: c.URI, Username: c.Username, Password: account.Password, Count: c.Nc, Cnonce: c.Cnonce})
	if e != nil || subtle.ConstantTimeCompare([]byte(strings.ToLower(c.Response)), []byte(expected.Response)) != 1 {
		return Account{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	for k, v := range a.counts {
		if now.After(v.until) {
			delete(a.counts, k)
		}
	}
	key := c.Username + ":" + c.Nonce + ":" + c.Cnonce
	if old := a.counts[key]; c.Nc <= old.n {
		return Account{}, false
	}
	if len(a.counts) >= 4096 {
		return Account{}, false
	}
	a.counts[key] = nonceCount{c.Nc, now.Add(5 * time.Minute)}
	return account, true
}
func randomHex(n int) string {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		panic(fmt.Sprintf("random: %v", e))
	}
	return hex.EncodeToString(b)
}
