package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// computer is one with saved phones. Each command is a new run of the program.
type computer struct {
	t   *testing.T
	env map[string]string
}

func newComputer(t *testing.T) computer {
	return computer{t, map[string]string{"config": filepath.Join(t.TempDir(), "lds", "login.json"), "secret": "good"}}
}

func (c computer) lds(args ...string) string {
	c.t.Helper()
	out, err := run(c.t, "", c.env, args...)
	if err != nil {
		c.t.Fatalf("lds %s: %v", strings.Join(args, " "), err)
	}
	return out
}

func (c computer) fails(text string, args ...string) {
	c.t.Helper()
	_, err := run(c.t, "", c.env, args...)
	wantError(c.t, err, text)
}

func (c computer) file() string {
	c.t.Helper()
	text, err := os.ReadFile(c.env["config"])
	if err != nil {
		c.t.Fatal(err)
	}
	return string(text)
}

// named is a phone whose model tells it apart from others.
func named(t *testing.T, model string) *phone {
	p := newPhone(t)
	p.answers["GET status"] = []string{strings.Replace(statusJSON, "Pixel", model, 1)}
	p.answers["DELETE keys/k1"] = []string{""}
	return p
}

func host(p *phone) string { return strings.TrimPrefix(p.URL, "http://") }

func TestSeveralPhones(t *testing.T) {
	attic, office := named(t, "Fold"), named(t, "Tab")
	c := newComputer(t)
	contains(t, c.lds("phones"), "No phones yet")
	c.fails("Start with lds login", "use", "attic")
	c.fails("Start with lds login", "--phone", "attic", "status")

	c.lds("login", "attic", attic.URL)
	contains(t, c.lds("login", "office", office.URL), "Connected to Tab", "Commands are now for office.")
	contains(t, c.lds("status"), "office: Tab, Android 16")
	contains(t, c.lds("--phone", "Attic", "status"), "attic: Fold")
	contains(t, c.lds("status", "--phone=attic"), "attic: Fold")
	contains(t, c.lds("status"), "office: Tab")
	contains(t, c.lds("phones"), "PHONE   ADDRESS\nattic   "+attic.URL+"\noffice  "+office.URL+"  in use\n")

	contains(t, c.lds("use", "attic"), "Commands are now for attic")
	contains(t, c.lds("status"), "attic: Fold")
	out := c.lds("phones", "--json")
	var list []struct {
		Name, Address string
		InUse         bool
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil || len(list) != 2 || !list[0].InUse || list[1].InUse || list[1].Address != office.URL {
		t.Errorf("%v: %s", err, out)
	}
	if strings.Contains(out, "good") {
		t.Errorf("the key is in:\n%s", out)
	}

	c.fails(`no phone called "cellar"`, "use", "cellar")
	c.fails(`no phone called "cellar"`, "--phone", "cellar", "status")
	c.fails("the name is missing", "--phone", "", "status")
	c.fails(`no phone called ""`, "use", "")
	c.fails(`no phone called ""`, "logout", "")
	c.fails("doesn't go with", "--phone", "attic", "login", office.URL)
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(c.env["config"]); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("others can read the keys: %v, %v", info, err)
		}
	}
	if files, _ := os.ReadDir(filepath.Dir(c.env["config"])); len(files) != 1 {
		t.Errorf("left something behind: %v", files)
	}
}

func TestLoginAgain(t *testing.T) {
	attic, office := named(t, "Fold"), named(t, "Tab")
	c := newComputer(t)
	// A phone without a name gets one, instead of being there twice.
	c.lds("login", attic.URL)
	c.lds("login", "attic", attic.URL)
	if out := c.lds("phones"); strings.Count(out, attic.URL) != 1 || !strings.Contains(out, "attic") {
		t.Errorf("got:\n%s", out)
	}
	// Without a name, it keeps the one it has.
	c.lds("login", "office", office.URL)
	c.lds("login", attic.URL)
	contains(t, c.lds("status"), "attic: Fold")
	// Its name is enough for a new key.
	contains(t, c.lds("login", "office"), "Connected to Tab")
	contains(t, c.lds("status"), "office: Tab")

	// Another phone under the same name.
	c.fails("use --yes", "login", "attic", office.URL)
	contains(t, c.lds("--phone", "attic", "status"), "Fold")
	c.lds("login", "attic", office.URL, "--yes")
	contains(t, c.lds("--phone", "attic", "status"), "Tab")

	// A wrong key changes nothing.
	before := c.file()
	c.env["secret"] = "bad"
	c.fails("The key is missing or wrong.", "login", "cellar", attic.URL)
	for _, name := range []string{"", "http://192.168.1.50:8088", "a b", "a:1", "\x1b[2J"} {
		c.fails("can't be the name of a phone", "login", name, attic.URL)
	}
	if c.file() != before {
		t.Error("the file has changed")
	}
}

func TestRename(t *testing.T) {
	c := newComputer(t)
	c.lds("login", "attic", named(t, "Fold").URL)
	c.lds("login", "office", named(t, "Tab").URL)
	c.fails("another phone is already called", "rename", "attic", "OFFICE")
	c.fails("can't be the name", "rename", "attic", "--", "-x")
	c.lds("rename", "attic", "cellar")
	c.lds("rename", "office", "Office")
	contains(t, c.lds("status"), "Office: Tab")
	contains(t, c.lds("--phone", "cellar", "status"), "cellar: Fold")
	c.fails("no phone called", "use", "attic")
}

func TestLogoutOfOnePhone(t *testing.T) {
	c := newComputer(t)
	contains(t, c.lds("logout"), "no phone to forget")
	c.lds("login", "a", named(t, "A").URL)
	c.lds("login", "b", named(t, "B").URL)
	c.lds("login", "c", named(t, "C").URL)
	c.lds("login", "d", named(t, "D").URL)

	c.fails("only once", "logout", "a", "--phone", "b")
	contains(t, c.lds("logout", "a"), "a is forgotten")
	contains(t, c.lds("status"), "d: D")
	// Two are left, so nothing may guess which one is meant.
	contains(t, c.lds("logout"), "d is forgotten", "lds use <phone>")
	c.fails("choose a phone first", "status")
	c.fails("choose a phone first", "logout")
	contains(t, c.lds("--phone", "b", "status"), "b: B")
	c.lds("use", "b")
	contains(t, c.lds("--phone", "b", "logout"), "b is forgotten", "Commands are now for c.")
	contains(t, c.lds("status"), "c: C")
	c.lds("logout")
	if _, err := os.Stat(c.env["config"]); err == nil {
		t.Error("the file with the keys is still there")
	}
}

func TestQuestionsNameThePhone(t *testing.T) {
	attic, office := named(t, "Fold"), named(t, "Tab")
	c := newComputer(t)
	c.lds("login", "attic", attic.URL)
	c.lds("login", "office", office.URL)
	ask := func(env map[string]string, args ...string) string {
		var asked bytes.Buffer
		a := &app{in: strings.NewReader("n\n"), out: &bytes.Buffer{}, err: &asked, config: c.env["config"], env: func(name string) string { return env[name] }}
		wantError(t, a.run(args), "nothing changed")
		return asked.String()
	}
	for want, args := range map[string][]string{
		"Revoke the key billing on attic":                          {"remove-key", "billing"},
		"Give the key billing on attic a new value?":               {"renew-key", "billing"},
		"Delete the webhook to https://example.com/sms on attic?":  {"remove-webhook", "a1b2"},
		"Delete all messages on attic that are older than 7 days?": {"settings", "keep-messages-days=7"},
	} {
		contains(t, ask(nil, append(args, "--phone", "attic")...), want)
	}
	env := map[string]string{"LDS_URL": office.URL, "LDS_KEY": "good"}
	contains(t, ask(env, "remove-key", "billing"), "Revoke the key billing on "+host(office))
	contains(t, ask(nil, "login", "attic", office.URL), "Replace attic at "+attic.URL+" with the phone at "+office.URL+"?")

	c.lds("remove-key", "billing", "--yes", "--phone", "attic")
	if len(attic.requests) != 1 || len(office.requests) != 0 {
		t.Errorf("sent %q and %q", attic.requests, office.requests)
	}
}

func TestVariablesComeFirst(t *testing.T) {
	c := newComputer(t)
	c.lds("login", "attic", named(t, "Fold").URL)
	c.env["LDS_URL"], c.env["LDS_KEY"] = named(t, "Tab").URL, "good"
	contains(t, c.lds("status"), "Tab, Android")
	c.fails("LDS_URL already says which phone", "--phone", "attic", "status")
}

func TestDamagedFile(t *testing.T) {
	c := newComputer(t)
	p := named(t, "Fold")
	c.lds("login", "attic", p.URL)
	if err := os.WriteFile(c.env["config"], []byte(`{"key":"secret-key",`), 0o600); err != nil {
		t.Fatal(err)
	}
	// It may still have the keys of other phones, so a login doesn't replace it.
	for _, args := range [][]string{{"status"}, {"login", p.URL}, {"logout"}} {
		_, err := run(t, "", c.env, args...)
		wantError(t, err, "can't be read")
		if strings.Contains(err.Error(), "secret-key") {
			t.Errorf("the key is in %q", err)
		}
	}
}

const wrongFingerprint = "AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB:AB"

func TestAddressesWithCertificate(t *testing.T) {
	for _, one := range []struct{ address, certificate, want string }{
		{"192.168.1.50:9444/admin", "", "https://192.168.1.50:9444"},
		{"192.168.1.50:9001/admin", "", "http://192.168.1.50:9001"},
		{"192.168.1.50:9444/admin", wrongFingerprint, "https://192.168.1.50:9444"},
		{"192.168.1.50:9001", wrongFingerprint, "https://192.168.1.50:9001"},
		{"localhost:9001/admin", wrongFingerprint, "https://localhost:9001"},
		{"[fe80::1]:9001", wrongFingerprint, "https://[fe80::1]:9001"},
		{"https://192.168.1.50:9001", wrongFingerprint, "https://192.168.1.50:9001"},
	} {
		c, err := newClient(login{Address: one.address, Certificate: one.certificate})
		if err != nil || c.address.String() != one.want {
			t.Errorf("%s: want %s, got %v, %v", one.address, one.want, c, err)
		}
	}
	for _, address := range []string{"http://192.168.1.50:9001", "HTTP://phone.lan", "http://localhost:9444"} {
		_, err := newClient(login{Address: address, Certificate: wrongFingerprint})
		wantError(t, err, "needs https://")
	}
}

// Without HTTPS nothing compares the certificate, so nothing may go out: neither the key nor a request without it.
func TestCertificateNeedsHTTPS(t *testing.T) {
	var requests atomic.Int64
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer s.Close()
	c := newComputer(t)
	c.fails("needs https://", "login", "--certificate", wrongFingerprint, s.URL)
	c.fails("needs https://", "login", "attic", s.URL, "--certificate", wrongFingerprint, "--yes")
	// Without http:// it means HTTPS, which this server doesn't have.
	c.fails("the phone doesn't answer", "login", "--certificate", wrongFingerprint, strings.TrimPrefix(s.URL, "http://"))
	if _, err := os.Stat(c.env["config"]); err == nil {
		t.Error("saved a login")
	}

	c.env["LDS_URL"], c.env["LDS_KEY"], c.env["LDS_CERTIFICATE"] = s.URL, "good", wrongFingerprint
	c.fails("needs https://", "status")
	c.env["LDS_URL"] = strings.TrimPrefix(s.URL, "http://")
	c.fails("the phone doesn't answer", "status")
	if n := requests.Load(); n != 0 {
		t.Errorf("%d requests went out", n)
	}
}

// everybodyTrusts is a certificate for 127.0.0.1 that this computer trusts, as if a known authority had made it.
// The authority is new in each run of the tests, and only they trust it.
var everybodyTrusts = sync.OnceValues(func() (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	authority := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "authority"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	phone := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "phone"},
		NotBefore: authority.NotBefore, NotAfter: authority.NotAfter, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	raw, err := x509.CreateCertificate(rand.Reader, authority, authority, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	if authority, err = x509.ParseCertificate(raw); err != nil {
		return tls.Certificate{}, err
	}
	if raw, err = x509.CreateCertificate(rand.Reader, phone, authority, &key.PublicKey, key); err != nil {
		return tls.Certificate{}, err
	}
	// Go takes these instead of the computer's own only if it's told to. It works once, and for the rest of the run.
	before := os.Getenv("GODEBUG")
	defer os.Setenv("GODEBUG", before)
	os.Setenv("GODEBUG", strings.TrimPrefix(before+",x509usefallbackroots=1", ","))
	roots := x509.NewCertPool()
	roots.AddCert(authority)
	x509.SetFallbackRoots(roots)
	return tls.Certificate{Certificate: [][]byte{raw}, PrivateKey: key}, nil
})

// trustedPhone is one with that certificate. It also returns the fingerprint, and counts all requests, with or without a key.
func trustedPhone(t *testing.T) (p *phone, fingerprint string, requests *atomic.Int64) {
	certificate, err := everybodyTrusts()
	if err != nil {
		t.Fatal(err)
	}
	requests = &atomic.Int64{}
	p = newPhoneWith(t, func(h http.Handler) *httptest.Server {
		s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			h.ServeHTTP(w, r)
		}))
		s.TLS = &tls.Config{Certificates: []tls.Certificate{certificate}}
		s.StartTLS()
		return s
	})
	return p, showFingerprint(sha256.Sum256(certificate.Certificate[0])), requests
}

func TestCertificateThatEverybodyTrusts(t *testing.T) {
	p, fingerprint, requests := trustedPhone(t)
	phone, err := newClient(login{Address: p.URL})
	if err != nil {
		t.Fatal(err)
	}
	if found, known, err := phone.probe(); err != nil || !known || found != fingerprint {
		t.Fatalf("got %s, %v, %v", found, known, err)
	}

	c := newComputer(t)
	c.fails("another certificate, with the fingerprint\n"+fingerprint, "login", "attic", p.URL, "--certificate", wrongFingerprint)
	c.fails("isn't a SHA-256 fingerprint", "login", "attic", p.URL, "--certificate", "AB:CD")
	if _, err := os.Stat(c.env["config"]); err == nil || requests.Load() != 0 {
		t.Errorf("saved a login, or sent %d requests", requests.Load())
	}
	// Without --certificate there is no question, and nothing to save.
	c.lds("login", "attic", p.URL)
	if strings.Contains(c.file(), `"certificate"`) {
		t.Errorf("saved a certificate:\n%s", c.file())
	}
	c.lds("login", "attic", p.URL, "--certificate", strings.ToLower(strings.ReplaceAll(fingerprint, ":", "")))
	contains(t, c.file(), `"certificate": "`+fingerprint+`"`)
	contains(t, c.lds("status"), "attic: Pixel")
}

// A known authority may give somebody else a certificate too. So only the compared one counts, also after the login.
func TestOnlyTheComparedCertificate(t *testing.T) {
	p, fingerprint, requests := trustedPhone(t)
	c := newComputer(t)
	c.lds("login", "attic", p.URL, "--certificate", fingerprint)
	contains(t, c.lds("status"), "attic: Pixel")
	if err := os.WriteFile(c.env["config"], []byte(strings.Replace(c.file(), fingerprint, wrongFingerprint, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	contains(t, c.file(), wrongFingerprint)

	script := newComputer(t)
	script.env["LDS_URL"], script.env["LDS_KEY"], script.env["LDS_CERTIFICATE"] = p.URL, "good", wrongFingerprint
	requests.Store(0)
	script.fails("that you haven't compared, so nothing was sent", "status")
	c.fails("that you haven't compared, so nothing was sent", "status")
	if n := requests.Load(); n != 0 {
		t.Errorf("%d requests went out", n)
	}

	script.env["LDS_CERTIFICATE"] = fingerprint
	contains(t, script.lds("status"), "Pixel")
	// Logging in again is the way out, as the message says.
	c.lds("login", "attic")
	contains(t, c.lds("status"), "attic: Pixel")
}

func TestCertificateOfItsOwn(t *testing.T) {
	p := newPhoneWith(t, httptest.NewTLSServer)
	fingerprint := showFingerprint(sha256.Sum256(p.Certificate().Raw))
	c := newComputer(t)
	c.fails("another certificate, with the fingerprint\n"+fingerprint, "login", "attic", p.URL, "--certificate", wrongFingerprint)
	if _, err := os.Stat(c.env["config"]); err == nil || p.keys != 0 {
		t.Errorf("saved a login, or sent the key %d times", p.keys)
	}
	// An address without https:// is enough, whatever its port.
	c.lds("login", "attic", strings.TrimPrefix(p.URL, "https://"), "--certificate", fingerprint)
	contains(t, c.file(), `"address": "`+p.URL+`"`, `"certificate": "`+fingerprint+`"`)
	// The saved one doesn't count if --certificate says something else.
	c.fails("another certificate", "login", "attic", "--certificate", wrongFingerprint)
	contains(t, c.lds("status"), "attic: Pixel")
}
