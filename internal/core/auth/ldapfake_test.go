package auth

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	ber "github.com/go-asn1-ber/asn1-ber"
)

// fakeLDAP is a tiny in-process LDAP server on a loopback socket: simple bind, search with and/or/not/equality/
// present filters, StartTLS and LDAPS. Enough to exercise search-then-bind against AD-like entries.
type fakeLDAP struct {
	t        *testing.T
	ln       net.Listener
	tls      *tls.Config
	ldaps    bool
	bindDN   string
	bindPW   string
	entries  []fakeEntry
	mu       sync.Mutex
	binds    []string
	searches []string
}

type fakeEntry struct {
	dn    string
	pw    string
	attrs map[string][]string
}

type testPKI struct {
	caFile string
	server tls.Certificate
}

// newPKI creates a CA and a server certificate for 127.0.0.1 / localhost.
func newPKI(t *testing.T) testPKI {
	t.Helper()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test CA"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, KeyUsage: x509.KeyUsageCertSign, BasicConstraintsValid: true}
	caDER, err := x509.CreateCertificate(rand.Reader, caTpl, caTpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ := x509.ParseCertificate(caDER)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "dc1"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tpl, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), 0o644)
	return testPKI{caFile: caFile, server: tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}}
}

func startFake(t *testing.T, pki testPKI, ldaps bool) *fakeLDAP {
	t.Helper()
	f := &fakeLDAP{t: t, ldaps: ldaps, bindDN: "CN=svc-airlock,CN=Users,DC=corp,DC=test", bindPW: "svc-secret",
		tls: &tls.Config{Certificates: []tls.Certificate{pki.server}}}
	user := func(sam, name, mail, uac, pw string) fakeEntry {
		return fakeEntry{dn: "CN=" + name + ",OU=Staff,DC=corp,DC=test", pw: pw, attrs: map[string][]string{
			"objectClass": {"top", "person", "user"}, "sAMAccountName": {sam}, "displayName": {name}, "mail": {mail},
			"userPrincipalName": {sam + "@corp.test"}, "userAccountControl": {uac}}}
	}
	f.entries = []fakeEntry{
		{dn: "DC=corp,DC=test", attrs: map[string][]string{"objectClass": {"domain"}}},
		user("carol.jensen", "Carol Jensen", "carol@corp.test", "512", "Carol-pw-1"),
		user("Dave.Olsen", "Dave Olsen", "dave@corp.test", "512", "Dave-pw-1"),
		user("mallory", "Mallory Eve", "mallory@corp.test", "514", "Mallory-pw-1"),
		user("twin", "Twin One", "t1@corp.test", "512", "Twin-pw-1"),
		user("twin", "Twin Two", "t2@corp.test", "512", "Twin-pw-2"),
	}
	var err error
	if ldaps {
		f.ln, err = tls.Listen("tcp", "127.0.0.1:0", f.tls)
	} else {
		f.ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.ln.Close() })
	go func() {
		for {
			c, err := f.ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	return f
}

func (f *fakeLDAP) url() string {
	if f.ldaps {
		return "ldaps://" + f.ln.Addr().String()
	}
	return "ldap://" + f.ln.Addr().String()
}

func ldapResult(app ber.Tag, code int64, msg string) *ber.Packet {
	p := ber.Encode(ber.ClassApplication, ber.TypeConstructed, app, nil, "")
	p.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagEnumerated, code, ""))
	p.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, "", ""))
	p.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, msg, ""))
	return p
}

func envelope(id int64, op *ber.Packet) []byte {
	p := ber.NewSequence("")
	p.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagInteger, id, ""))
	p.AppendChild(op)
	return p.Bytes()
}

func str(p *ber.Packet) string { return p.Data.String() }

func (f *fakeLDAP) serve(c net.Conn) {
	defer c.Close()
	var rw io.ReadWriter = c
	for {
		p, err := ber.ReadPacket(rw)
		if err != nil || len(p.Children) < 2 {
			return
		}
		id, _ := ber.ParseInt64(p.Children[0].Data.Bytes())
		op := p.Children[1]
		switch op.Tag {
		case 0: // bind
			dn, pw := str(op.Children[1]), str(op.Children[2])
			f.mu.Lock()
			f.binds = append(f.binds, dn)
			f.mu.Unlock()
			code := int64(49)
			if dn == f.bindDN && pw == f.bindPW || pw == "" {
				code = 0 // an empty password is an unauthenticated bind, which real servers accept
			}
			for _, e := range f.entries {
				if strings.EqualFold(e.dn, dn) && e.pw != "" && e.pw == pw {
					code = 0
				}
			}
			rw.Write(envelope(id, ldapResult(1, code, "")))
		case 2: // unbind
			return
		case 3: // search
			base, scope := str(op.Children[0]), op.Children[1].Value.(int64)
			size := op.Children[3].Value.(int64)
			f.mu.Lock()
			f.searches = append(f.searches, base)
			f.mu.Unlock()
			n, code := int64(0), int64(0)
			for _, e := range f.entries {
				in := strings.HasSuffix(strings.ToLower(e.dn), strings.ToLower(base))
				if scope == 0 {
					in = strings.EqualFold(e.dn, base)
				}
				if !in || !match(op.Children[6], e) {
					continue
				}
				if size > 0 && n >= size {
					code = 4 // sizeLimitExceeded
					break
				}
				n++
				r := ber.Encode(ber.ClassApplication, ber.TypeConstructed, 4, nil, "")
				r.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, e.dn, ""))
				as := ber.NewSequence("")
				for k, vs := range e.attrs {
					a := ber.NewSequence("")
					a.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, k, ""))
					set := ber.Encode(ber.ClassUniversal, ber.TypeConstructed, ber.TagSet, nil, "")
					for _, v := range vs {
						set.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, v, ""))
					}
					a.AppendChild(set)
					as.AppendChild(a)
				}
				r.AppendChild(as)
				rw.Write(envelope(id, r))
			}
			rw.Write(envelope(id, ldapResult(5, code, "")))
		case 23: // extended: StartTLS
			if len(op.Children) == 0 || str(op.Children[0]) != "1.3.6.1.4.1.1466.20037" {
				rw.Write(envelope(id, ldapResult(24, 2, "unsupported")))
				continue
			}
			rw.Write(envelope(id, ldapResult(24, 0, "")))
			tc := tls.Server(c, f.tls)
			if tc.Handshake() != nil {
				return
			}
			rw = tc
		default:
			return
		}
	}
}

// match evaluates an LDAP filter (RFC 4511 §4.5.1) the way AD does: attribute names and values case-insensitive.
func match(p *ber.Packet, e fakeEntry) bool {
	get := func(name string) []string {
		for k, v := range e.attrs {
			if strings.EqualFold(k, name) {
				return v
			}
		}
		return nil
	}
	switch p.Tag {
	case 0:
		for _, c := range p.Children {
			if !match(c, e) {
				return false
			}
		}
		return true
	case 1:
		for _, c := range p.Children {
			if match(c, e) {
				return true
			}
		}
		return false
	case 2:
		return !match(p.Children[0], e)
	case 3:
		for _, v := range get(str(p.Children[0])) {
			if strings.EqualFold(v, str(p.Children[1])) {
				return true
			}
		}
	case 7:
		return get(str(p)) != nil
	case 9: // extensible match: [1] matchingRule, [2] type, [3] value; the AD in-chain rule follows memberOf
		var rule, typ, val string
		for _, c := range p.Children {
			switch c.Tag {
			case 1:
				rule = c.Data.String()
			case 2:
				typ = c.Data.String()
			case 3:
				val = c.Data.String()
			}
		}
		if !strings.EqualFold(typ, "memberOf") {
			return false
		}
		if rule != "1.2.840.113556.1.4.1941" {
			for _, v := range get("memberOf") {
				if strings.EqualFold(v, val) {
					return true
				}
			}
			return false
		}
		return fakeMemberOf(e, val, 0)
	}
	return false
}

// fakeMemberOf follows memberOf through group entries (nested groups); the fake's entries are in fakeGroups.
func fakeMemberOf(e fakeEntry, group string, depth int) bool {
	if depth > 10 {
		return false
	}
	for k, vs := range e.attrs {
		if !strings.EqualFold(k, "memberOf") {
			continue
		}
		for _, v := range vs {
			if strings.EqualFold(v, group) {
				return true
			}
			if g, ok := fakeGroups[strings.ToLower(v)]; ok && fakeMemberOf(g, group, depth+1) {
				return true
			}
		}
	}
	return false
}

// fakeGroups are group entries for nested membership (DN lower-cased → entry).
var fakeGroups = map[string]fakeEntry{}
