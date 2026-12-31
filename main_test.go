package main

import (
	"bytes"
	"crypto/sha256"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
)

const statusJSON = `{"time":1,"version":"1.5.0","features":["settings","keys"],"server":{"state":"running","problem":null,"port":8080,"httpsPort":null,
"addresses":[{"from":"local","url":"http://192.168.1.50:8080"}]},"phone":{"model":"Pixel","android":"16","batteryPercent":80,"charging":true,"batteryCelsius":30.5},
"sims":[{"subscriptionId":1,"slot":0,"displayName":"Work","carrierName":"Carrier","number":null,"isDefaultSms":true}],
"tunnel":{"state":"problem","problem":"Waiting for a network.","connections":0},"today":{"received":5,"sent":1200,"failed":1,"onTheWay":2,"bySim":[]},
"usage":{"cpuPercent":null,"memoryBytes":95200000,"diskBytes":51700000},"apiKeys":1,"webhooks":2,"listeners":3,
"backup":{"folder":true,"folderName":"Backups","running":false,"lastAt":null,"lastFile":null,"problem":null},
"update":{"activity":"idle","percent":null,"available":"v1.6.0","alone":true,"checkedAt":1,"problem":null},
"problems":[{"id":"battery","message":"Android may pause the app."}]}`

const keyJSON = `{"id":"k1","name":"billing","prefix":"sgw_d904","scopes":["send","read"],"enabled":true,"needsReview":false,"createdAt":1,"lastUsedAt":null,"key":null}`

const hookJSON = `{"id":"a1b2c3d4-e5","url":"https://example.com/sms","events":["sms:received","sms:failed"],"headers":[],"insecure":false,"enabled":true,
"createdAt":1,"createdVia":"admin","createdBy":"laptop","secret":null}`

const settingsJSON = `{"startOnBoot":true,"port":8080,"listenMode":"local","allowTailscale":false,"httpsEnabled":true,"httpsPort":8443,"httpOnLan":false,
"eventStream":false,"webhooksPhoneOnly":false,"webhookRetrySeconds":60,"webhookRetryHours":72,"retentionDays":30,"tunnel":true,"hasTunnelToken":true,
"tunnelHostname":"","autoUpdate":false,"updateFrequency":"weekly","updateWifiOnly":true,"backup":false,"backupFrequency":"daily","backupKeep":5}`

// phone plays LazyDroidSMS. answers has the answers to each request in order; the last one stays.
type phone struct {
	*httptest.Server
	t        *testing.T
	answers  map[string][]string
	requests []string
	// How many requests came with a key, whatever they were for.
	keys int
}

func newPhone(t *testing.T) *phone { return newPhoneWith(t, httptest.NewServer) }

func newPhoneWith(t *testing.T, start func(http.Handler) *httptest.Server) *phone {
	p := &phone{t: t, answers: map[string][]string{"GET status": {statusJSON}, "GET keys": {"[" + keyJSON + "]"},
		"GET webhooks": {"[" + hookJSON + "]"}, "GET settings": {settingsJSON}}}
	p.Server = start(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		what := r.Method + " " + strings.TrimPrefix(r.URL.RequestURI(), "/api/v1/")
		if r.Method != "GET" {
			p.requests = append(p.requests, strings.TrimSpace(what+" "+string(body)))
		}
		if r.Header.Get("Authorization") != "" {
			p.keys++
		}
		w.Header().Set("Content-Type", "application/json; charset=UTF-8")
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(401)
			io.WriteString(w, `{"error":"The key is missing or wrong."}`)
			return
		}
		left := p.answers[what]
		if len(left) == 0 {
			w.WriteHeader(404)
			io.WriteString(w, `{"error":"There is nothing at this address."}`)
			return
		}
		if len(left) > 1 {
			p.answers[what] = left[1:]
		}
		if left[0] == "" {
			w.WriteHeader(204)
			return
		}
		io.WriteString(w, left[0])
	}))
	t.Cleanup(p.Close)
	return p
}

// lds runs the program against the phone, and returns what it printed.
func (p *phone) lds(args ...string) (string, error) {
	return run(p.t, "", map[string]string{"LDS_URL": p.URL, "LDS_KEY": "good"}, args...)
}

func (p *phone) sent(want ...string) {
	p.t.Helper()
	if !slices.Equal(p.requests, want) {
		p.t.Errorf("want %q, sent %q", want, p.requests)
	}
	p.requests = nil
}

func run(t *testing.T, input string, env map[string]string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	a := &app{in: strings.NewReader(input), out: &out, err: io.Discard, config: filepath.Join(t.TempDir(), "x", "login.json"), env: func(name string) string { return env[name] }}
	if file := env["config"]; file != "" {
		a.config = file
	}
	a.secret = func(string) (string, error) { return env["secret"], nil }
	err := a.run(args)
	return out.String(), err
}

func wantError(t *testing.T, err error, text string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), text) {
		t.Fatalf("want an error with %q, got %v", text, err)
	}
}

func contains(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("%q is missing in:\n%s", part, text)
		}
	}
}

func TestLogin(t *testing.T) {
	p := newPhone(t)
	file := filepath.Join(t.TempDir(), "lds", "login.json")
	env := map[string]string{"config": file, "secret": "bad"}
	_, err := run(t, "", env, "login", p.URL+"/some/page")
	wantError(t, err, "The key is missing or wrong.")
	env["secret"] = "sgw_1234"
	_, err = run(t, "", env, "login", p.URL)
	wantError(t, err, "this is an API key")
	if _, err := os.Stat(file); err == nil {
		t.Fatal("saved a wrong key")
	}
	_, err = run(t, "", env, "status")
	wantError(t, err, "lds login <address>")

	env["secret"] = "good"
	out, err := run(t, "", env, "login", p.URL+"/some/page")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "Connected to Pixel, with LazyDroidSMS 1.5.0")
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("others can read the key: %v", info.Mode())
	}
	if _, err := run(t, "", env, "logout"); err != nil {
		t.Fatal(err)
	}
	_, err = run(t, "", env, "status")
	wantError(t, err, "lds login <address>")
}

func TestAddresses(t *testing.T) {
	for address, want := range map[string]string{
		"192.168.1.50:8088":       "http://192.168.1.50:8088",
		"192.168.1.50:8444":       "https://192.168.1.50:8444",
		"192.168.1.50:9001":       "http://192.168.1.50:9001",
		"192.168.1.50:9443":       "https://192.168.1.50:9443",
		"192.168.1.50:9444":       "https://192.168.1.50:9444",
		"localhost:8088":          "http://localhost:8088",
		"sms-admin.example.com":   "https://sms-admin.example.com",
		"http://phone.lan:8088/x": "http://phone.lan:8088",
	} {
		c, err := newClient(login{Address: address})
		if err != nil || c.address.String() != want {
			t.Errorf("%s: want %s, got %v, %v", address, want, c, err)
		}
	}
	if _, err := newClient(login{Address: "ftp://phone"}); err == nil {
		t.Error("ftp is fine?")
	}
}

func TestOwnCertificate(t *testing.T) {
	p := newPhoneWith(t, httptest.NewTLSServer)
	fingerprint := showFingerprint(sha256.Sum256(p.Certificate().Raw))
	other := strings.Repeat("AB:", 31) + "AB"
	env := map[string]string{"config": filepath.Join(t.TempDir(), "lds", "login.json"), "secret": "good"}

	// Nobody has compared it, or says that it's another one. --yes isn't enough.
	for _, input := range []string{"", "n\n"} {
		_, err := run(t, input, env, "login", "attic", p.URL, "--yes")
		wantError(t, err, "not connected, and nothing was sent")
	}
	_, err := run(t, "y\n", env, "login", "attic", p.URL, "--certificate", other)
	wantError(t, err, "another certificate")
	_, err = run(t, "", env, "login", "attic", p.URL, "--certificate", "AB:CD")
	wantError(t, err, "isn't a SHA-256 fingerprint")
	_, err = run(t, "", map[string]string{"LDS_URL": p.URL, "LDS_KEY": "good"}, "status")
	wantError(t, err, "that you haven't compared, so nothing was sent")
	_, err = run(t, "", map[string]string{"LDS_URL": p.URL, "LDS_KEY": "good", "LDS_CERTIFICATE": other}, "status")
	wantError(t, err, "that you haven't compared, so nothing was sent")
	if p.keys != 0 {
		t.Fatalf("the key went out %d times", p.keys)
	}

	if _, err := run(t, "y\n", env, "login", "attic", p.URL); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "", env, "status")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "attic: Pixel")
	// It's known now, so there is no question.
	if _, err := run(t, "", env, "login", "attic"); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "", env, "login", "cellar", p.URL, "--certificate", strings.ToLower(strings.ReplaceAll(fingerprint, ":", ""))); err != nil {
		t.Fatal(err)
	}
	if out, err = run(t, "", map[string]string{"LDS_URL": p.URL, "LDS_KEY": "good", "LDS_CERTIFICATE": fingerprint}, "status"); err != nil {
		t.Fatal(err)
	}
	contains(t, out, "Pixel")
}

// Any other command would leave them out without a word, and so compare nothing.
func TestOptionsOfLogin(t *testing.T) {
	p := newPhoneWith(t, httptest.NewTLSServer)
	fingerprint := showFingerprint(sha256.Sum256(p.Certificate().Raw))
	c := newComputer(t)
	c.lds("login", "attic", p.URL, "--certificate", fingerprint)
	saved := c.file()
	script := newComputer(t)
	script.env["LDS_URL"], script.env["LDS_KEY"], script.env["LDS_CERTIFICATE"] = p.URL, "good", fingerprint
	p.keys, p.requests = 0, nil

	for _, command := range [][]string{
		{"status"}, {"stop"}, {"keys"}, {"remove-key", "billing", "--yes"}, {"add-webhook", "https://example.com"}, {"settings"},
		{"phones"}, {"use", "attic"}, {"rename", "attic", "cellar"}, {"logout"}, {"version"},
	} {
		for _, option := range [][]string{{"--certificate", fingerprint}, {"--access"}} {
			for _, one := range []computer{c, script} {
				one.fails(`--certificate and --access only go with "login". See lds help`, append(option, command...)...)
				one.fails(`--certificate and --access only go with "login". See lds help`, append(command, option...)...)
			}
		}
	}
	for _, command := range [][]string{{"status"}, {"phones"}, {"login", "attic"}, {"login", "cellar", p.URL}} {
		c.fails("the fingerprint is missing. See lds help", append(command, "--certificate", "")...)
		c.fails("the fingerprint is missing. See lds help", append([]string{"--certificate="}, command...)...)
	}
	if p.keys != 0 || len(p.requests) != 0 || c.file() != saved {
		t.Fatalf("the key went out %d times, sent %q, saved:\n%s", p.keys, p.requests, c.file())
	}

	contains(t, script.lds("status"), "Pixel")
	c.lds("login", "attic", "--certificate", fingerprint)
	c.lds("--access", "login", "attic")
	contains(t, c.file(), `"certificate": "`+fingerprint+`"`, `"accessId": "good"`)
	contains(t, c.lds("status"), "attic: Pixel")
}

func TestNotThePhone(t *testing.T) {
	answer := func(w http.ResponseWriter, r *http.Request) {}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { answer(w, r) }))
	defer s.Close()
	env := map[string]string{"LDS_URL": s.URL, "LDS_KEY": "good"}
	for want, one := range map[string]http.HandlerFunc{
		"usually 9001, or 9444": func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "<html>") },
		"Connect > Admin page":  func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) },
		"--access": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/status" {
				t.Error("followed a redirect")
			}
			http.Redirect(w, r, "https://team.cloudflareaccess.com/login", http.StatusFound)
		},
		"the port for messages": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(401)
			io.WriteString(w, `{"error":"Missing, invalid or disabled API key"}`)
		},
	} {
		answer = one
		_, err := run(t, "", env, "status")
		wantError(t, err, want)
	}
}

// guard plays Cloudflare Access: it lets only the right service token through to the phone.
func guard(t *testing.T, p *phone, refuse http.HandlerFunc) *httptest.Server {
	inside := p.Config.Handler
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("CF-Access-Client-Id") == "id.access" && r.Header.Get("CF-Access-Client-Secret") == "hush" {
			inside.ServeHTTP(w, r)
			return
		}
		if r.Header.Get("Authorization") != "" && r.Header.Get("CF-Access-Client-Id") == "" {
			t.Error("showed Cloudflare the key without a service token")
		}
		w.Header().Set("Cf-Ray", "1234-MNL")
		refuse(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func TestCloudflareAccess(t *testing.T) {
	for name, refuse := range map[string]http.HandlerFunc{
		"people can log in": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://team.cloudflareaccess.com/cdn-cgi/access/login", http.StatusFound)
		},
		"only service tokens": func(w http.ResponseWriter, r *http.Request) { http.Error(w, "Forbidden", http.StatusForbidden) },
	} {
		t.Run(name, func(t *testing.T) {
			p := newPhone(t)
			s := guard(t, p, refuse)
			sum := sha256.Sum256(s.Certificate().Raw)
			file := filepath.Join(t.TempDir(), "login.json")
			var asked []string
			answers := map[string]string{"Client ID": "id.access", "Client secret": "hush", "Admin key": "good"}
			lds := func(args ...string) (string, error) {
				var out bytes.Buffer
				asked = nil
				a := &app{in: strings.NewReader(""), out: &out, err: io.Discard, config: file, env: func(string) string { return "" }}
				a.secret = func(question string) (string, error) {
					for start, answer := range answers {
						if strings.HasPrefix(question, start) {
							asked = append(asked, start)
							return answer, nil
						}
					}
					t.Errorf("asked %q", question)
					return "", nil
				}
				err := a.run(args)
				return out.String(), err
			}
			if _, err := lds("login", "--certificate", showFingerprint(sum), "attic", s.URL); err != nil {
				t.Fatal(err)
			}
			if want := []string{"Client ID", "Client secret", "Admin key"}; !slices.Equal(asked, want) {
				t.Errorf("asked for %q, not %q", asked, want)
			}
			if out, err := lds("status"); err != nil || !strings.Contains(out, "Pixel") {
				t.Fatal(out, err)
			}
			// After a new key, the service token is still good.
			if _, err := lds("login", "attic"); err != nil || !slices.Equal(asked, []string{"Admin key"}) {
				t.Errorf("asked for %q: %v", asked, err)
			}
			answers["Client secret"] = "expired"
			_, err := lds("login", "--access", "attic")
			wantError(t, err, "doesn't accept the service token")
		})
	}
}

func TestCloudflareWithoutPhone(t *testing.T) {
	code := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cf-Ray", "1234-MNL")
		w.WriteHeader(code)
	}))
	defer s.Close()
	for status, want := range map[int]string{530: "is the tunnel connected", 404: "doesn't lead to the admin page"} {
		code = status
		_, err := run(t, "", map[string]string{"LDS_URL": s.URL, "LDS_KEY": "good"}, "status")
		wantError(t, err, want)
	}
}

func TestLocalNetworkHint(t *testing.T) {
	err := noAnswer(&net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.EHOSTUNREACH)})
	if got := strings.Contains(err.Error(), "Privacy & Security > Local Network"); got != (runtime.GOOS == "darwin") {
		t.Error(err)
	}
	if err := noAnswer(io.EOF); strings.Contains(err.Error(), "macOS") {
		t.Error(err)
	}
}

func TestStatus(t *testing.T) {
	p := newPhone(t)
	out, err := p.lds("status")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "Pixel, Android 16, battery 80% and charging, 30 °C\nLazyDroidSMS 1.5.0\n", "running", "http://192.168.1.50:8080", "problem: Waiting for a network.",
		"Work, Carrier", "5 received, 1,200 sent, 1 failed, 2 on the way", "95.2 MB of memory", "none yet", "v1.6.0 of the app is ready", "- Android may pause the app.")
	if out, _ = p.lds("status", "--json"); strings.TrimSpace(out) != statusJSON {
		t.Errorf("changed the answer:\n%s", out)
	}
}

func TestStartAndStop(t *testing.T) {
	p := newPhone(t)
	stopped := strings.Replace(statusJSON, `"running","problem":null`, `"stopped","problem":null`, 1)
	failed := strings.Replace(statusJSON, `"running","problem":null`, `"failed","problem":"Port 8080 is taken."`, 1)
	p.answers["POST start"], p.answers["POST stop"] = []string{statusJSON, failed}, []string{stopped}
	out, err := p.lds("start")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "is running", "http://192.168.1.50:8080")
	if out, err = p.lds("stop"); err != nil {
		t.Fatal(err)
	}
	contains(t, out, "is stopped")
	_, err = p.lds("start")
	wantError(t, err, "the server is failed: Port 8080 is taken.")
}

func TestSendingLimits(t *testing.T) {
	p := newPhone(t)
	_, err := p.lds("set-key", "billing", "per-day=5")
	wantError(t, err, "has no sending limits yet. Update it")
	p.sent()

	p.answers["GET status"] = []string{strings.Replace(statusJSON, `"keys"]`, `"keys","send-limits"]`, 1)}
	limited := strings.Replace(keyJSON, `"key":null`, `"key":null,"countries":["PH","US"],"maxParts":6,"ratePerMinute":0,"ratePerDay":200`, 1)
	p.answers["PATCH keys/k1"] = []string{limited}
	out, err := p.lds("set-key", "billing", "countries=PH,US", "max-parts=6", "per-minute=off", "per-day=200")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "countries=PH,US max-parts=6 per-day=200")
	p.lds("set-key", "billing", "countries=all")
	p.sent(`PATCH keys/k1 {"countries":["PH","US"],"maxParts":6,"ratePerDay":200,"ratePerMinute":0}`, `PATCH keys/k1 {"countries":null}`)

	// Without "send", the limits say nothing.
	p.answers["GET keys"] = []string{"[" + strings.Replace(limited, `"send",`, "", 1) + "]"}
	if out, err = p.lds("keys"); err != nil || strings.Contains(out, "PH") {
		t.Errorf("%v: %q", err, out)
	}
}

func TestKeys(t *testing.T) {
	p := newPhone(t)
	out, err := p.lds("keys")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "billing  sgw_d904     send, read   never      on     -")

	made := strings.Replace(keyJSON, `"key":null`, `"key":"sgw_new"`, 1)
	p.answers["POST keys"], p.answers["POST keys/k1/regenerate"] = []string{made}, []string{made}
	p.answers["PATCH keys/k1"], p.answers["DELETE keys/k1"] = []string{keyJSON}, []string{""}
	// The new key stands alone, for scripts.
	if out, err = p.lds("add-key", "billing"); err != nil || out != "sgw_new\n" {
		t.Errorf("%v: %q", err, out)
	}
	p.lds("add-key", "billing", "send", "send:shortcode")
	p.sent(`POST keys {"name":"billing"}`, `POST keys {"name":"billing","scopes":["send","send:shortcode"]}`)
	if out, err = p.lds("renew-key", "BILLING", "--yes"); err != nil || out != "sgw_new\n" {
		t.Errorf("%v: %q", err, out)
	}
	p.lds("set-key", "sgw_d904", "enabled=off", "permissions=send,read")
	p.lds("remove-key", "k1", "--yes")
	p.sent("POST keys/k1/regenerate", `PATCH keys/k1 {"enabled":false,"scopes":["send","read"]}`, "DELETE keys/k1")

	_, err = p.lds("remove-key", "shop", "--yes")
	wantError(t, err, `no API key "shop"`)
	_, err = p.lds("set-key", "billing", "name=shop")
	wantError(t, err, "enabled, permissions")
	p.answers["GET keys"] = []string{"[" + keyJSON + "," + strings.ReplaceAll(strings.Replace(keyJSON, "k1", "k2", 1), "d904", "ffff") + "]"}
	_, err = p.lds("remove-key", "billing", "--yes")
	wantError(t, err, "2 API keys called")
	p.sent()
}

func TestWebhooks(t *testing.T) {
	p := newPhone(t)
	out, err := p.lds("webhooks")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "a1b2c3d4  https://example.com/sms  received, failed  laptop    on")

	p.answers["POST webhooks"] = []string{strings.Replace(hookJSON, `"secret":null`, `"secret":"signs"`, 1)}
	p.answers["PATCH webhooks/a1b2c3d4-e5"], p.answers["DELETE webhooks/a1b2c3d4-e5"] = []string{hookJSON}, []string{""}
	if out, err = p.lds("add-webhook", "https://example.com/sms", "received", "sms:failed", "--insecure"); err != nil || out != "signs\n" {
		t.Errorf("%v: %q", err, out)
	}
	env := map[string]string{"LDS_URL": p.URL, "LDS_KEY": "good", "secret": "hush"}
	if out, err = run(t, "", env, "add-webhook", "https://example.com/sms", "--secret", "--header", "Authorization"); err != nil || strings.Contains(out, "hush") {
		t.Errorf("%v: %q", err, out)
	}
	p.sent(`POST webhooks {"events":["sms:received","sms:failed"],"insecure":true,"url":"https://example.com/sms"}`,
		`POST webhooks {"headers":[{"isSecret":true,"key":"Authorization","value":"hush"}],"secret":"hush","url":"https://example.com/sms"}`)
	_, err = p.lds("add-webhook", "https://example.com/sms", "--header", "Authorization: Bearer hush")
	wantError(t, err, "only the name of the header")
	_, err = p.lds("status", "--insecure")
	wantError(t, err, "don't go with")

	p.lds("set-webhook", "a1b2", "enabled=off")
	p.lds("remove-webhook", "https://example.com/sms", "--yes")
	p.sent(`PATCH webhooks/a1b2c3d4-e5 {"enabled":false}`, "DELETE webhooks/a1b2c3d4-e5")
	_, err = p.lds("remove-webhook", "a1b", "--yes")
	wantError(t, err, "no webhook")
}

func TestSettings(t *testing.T) {
	p := newPhone(t)
	p.answers["PATCH settings"] = []string{settingsJSON}
	out, err := p.lds("settings")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "start-on-boot          on\n", "port                   8080\n", "who-can-connect        local\n", "tunnel token           saved\n", "on, port 8443", "tailscale ", "tunnel-hostname ")

	// A newer app only sends those two for older programs.
	p.answers["GET status"] = []string{strings.Replace(statusJSON, `"keys"]`, `"keys","tunnel-routes"]`, 1)}
	if out, err = p.lds("settings"); err != nil || strings.Contains(out, "tailscale") || strings.Contains(out, "tunnel-hostname") {
		t.Errorf("%v: %q", err, out)
	}
	contains(t, out, "tunnel token           saved\n")

	if _, err := p.lds("settings", "port=8095", "tunnel=off", "who-can-connect=anywhere", "tunnel-hostname=sms.example.com", "keep-messages-days=0"); err != nil {
		t.Fatal(err)
	}
	// More days delete nothing, and fewer only after a question.
	p.lds("settings", "keep-messages-days=60")
	p.lds("settings", "keep-messages-days=7", "--yes")
	_, err = p.lds("settings", "keep-messages-days=7")
	wantError(t, err, "nothing changed")
	p.sent(`PATCH settings {"listenMode":"anywhere","port":8095,"retentionDays":0,"tunnel":false,"tunnelHostname":"sms.example.com"}`,
		`PATCH settings {"retentionDays":60}`, `PATCH settings {"retentionDays":7}`)
	_, err = p.lds("settings", "ports=1")
	wantError(t, err, "start-on-boot, port,")

	env := map[string]string{"LDS_URL": p.URL, "LDS_KEY": "good", "secret": "eyJ"}
	if out, err = run(t, "", env, "token"); err != nil || strings.Contains(out, "eyJ") {
		t.Errorf("%v: %q", err, out)
	}
	p.sent(`PATCH settings {"tunnelToken":"eyJ"}`)
}

func TestBackup(t *testing.T) {
	p := newPhone(t)
	running := strings.Replace(statusJSON, `"running":false`, `"running":true`, 1)
	done := strings.Replace(statusJSON, `"lastAt":null,"lastFile":null`, `"lastAt":5,"lastFile":"a.zip"`, 1)
	p.answers["GET status"], p.answers["POST backup"] = []string{statusJSON, running, done}, []string{running}
	out, err := p.lds("backup")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "has saved a.zip in its folder Backups")
	p.answers["GET status"] = []string{done, running, strings.Replace(done, `"a.zip","problem":null`, `"a.zip","problem":"The folder is gone."`, 1)}
	_, err = p.lds("backup")
	wantError(t, err, "The folder is gone.")
}

func TestUpdate(t *testing.T) {
	p := newPhone(t)
	p.answers["POST update/check"], p.answers["POST update/install"] = []string{statusJSON}, []string{statusJSON}
	checking := strings.Replace(statusJSON, `"activity":"idle"`, `"activity":"checking"`, 1)
	found := strings.Replace(statusJSON, `"checkedAt":1`, `"checkedAt":2`, 1)
	p.answers["GET status"] = []string{statusJSON, checking, found, found, strings.Replace(found, "1.5.0", "1.6.0", 1)}
	out, err := p.lds("update")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "LazyDroidSMS 1.6.0 is running.")
	p.sent("POST update/check", "POST update/install")

	p.answers["GET status"] = []string{statusJSON, strings.Replace(found, `"v1.6.0"`, "null", 1)}
	if out, err = p.lds("update"); err != nil {
		t.Fatal(err)
	}
	contains(t, out, "1.5.0 is the newest version")
	p.sent("POST update/check")
}

func TestStats(t *testing.T) {
	p := newPhone(t)
	p.answers["GET stats?range=week"] = []string{`{"range":"week","columns":[{"name":"Mon","received":1,"sent":3,"failed":0},{"name":"Tue","received":0,"sent":0,"failed":0}],
"received":1,"sent":3,"delivered":2,"failed":0,"onTheWay":1,"parts":5,"byKey":[{"name":"billing","count":2},{"name":null,"count":1}],
"bySim":[{"slot":0,"received":1,"sent":2},{"slot":null,"received":0,"sent":1}],"failures":[],"retentionDays":3}`}
	out, err := p.lds("stats", "--range", "week")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "The last 7 days", "carriers count  5", "Mon   1         3     0", "billing  2", "unknown  0         1", "kept for 3 days")
	if strings.Contains(out, "Tue") || strings.Contains(out, "WHY") {
		t.Errorf("shows what didn't happen:\n%s", out)
	}
	_, err = p.lds("stats", "--range", "24h")
	wantError(t, err, "day, week or month")
}

func TestMistakes(t *testing.T) {
	p := newPhone(t)
	for want, args := range map[string][]string{
		`no command "sites"`: {"sites"},
		"needs other words":  {"add-key"},
		"See lds help":       {"status", "--nonsense"},
	} {
		_, err := p.lds(args...)
		wantError(t, err, want)
	}
	for _, args := range [][]string{{}, {"help"}, {"--help"}, {"help", "status"}} {
		if out, err := p.lds(args...); err != nil || !strings.HasPrefix(out, "lds manages") {
			t.Errorf("%v: %v", args, err)
		}
	}
	p.sent()
}

func TestLines(t *testing.T) {
	// One answer must not swallow the next.
	a := &app{in: strings.NewReader("y\r\nsecret\nlast"), err: io.Discard}
	if !a.agree("?") || a.line() != "secret" || a.line() != "last" || a.line() != "" {
		t.Error("lost a line")
	}
}

func TestPlain(t *testing.T) {
	var out bytes.Buffer
	n, err := plain{&out}.Write([]byte("a\x1b[2Jü\n\tb\u009b\x7f"))
	if err != nil || n != 13 || out.String() != "a[2Jü\n\tb" {
		t.Errorf("%d, %v: %q", n, err, out.String())
	}
}

// Without a folder for it, the file with the keys must not end up in the current one.
func TestNoConfigFolder(t *testing.T) {
	p := newPhone(t)
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(name, "")
	}
	t.Chdir(t.TempDir())
	if file, err := configFile(); err == nil || file != "" {
		t.Fatalf("want an error, got %q", file)
	}
	lds := func(env map[string]string, args ...string) (string, error) {
		var out bytes.Buffer
		a := &app{in: strings.NewReader(""), out: &out, err: io.Discard, env: func(name string) string { return env[name] }}
		a.secret = func(string) (string, error) { return "good", nil }
		err := a.run(args)
		return out.String(), err
	}
	for _, args := range [][]string{{"login", p.URL}, {"status"}, {"phones"}, {"use", "attic"}, {"rename", "attic", "cellar"}, {"logout"}} {
		_, err := lds(nil, args...)
		wantError(t, err, "there is no folder for the saved phones")
	}
	if files, err := os.ReadDir("."); err != nil || len(files) != 0 {
		t.Errorf("left %v in the current folder: %v", files, err)
	}
	if p.keys != 0 {
		t.Errorf("the key went out %d times", p.keys)
	}

	// These need no saved phones.
	for want, args := range map[string][]string{"lds manages": {"help"}, version: {"version"}, "Pixel": {"status"}} {
		out, err := lds(map[string]string{"LDS_URL": p.URL, "LDS_KEY": "good"}, args...)
		if err != nil {
			t.Errorf("%v: %v", args, err)
		}
		contains(t, out, want)
	}
}

func TestAddressWithUser(t *testing.T) {
	for _, address := range []string{"http://192.168.1.50:9001@evil.example", "192.168.1.50:9001@evil.example", "https://me:hush@phone.lan",
		"me@phone.lan:9001", "http://@phone.lan", "ftp://me:hush@phone.lan"} {
		_, err := newClient(login{Address: address})
		wantError(t, err, "the address can't have a user name or password")
		if strings.Contains(err.Error(), "hush") {
			t.Errorf("the password is in %q", err)
		}
	}
	if _, err := newClient(login{Address: "http://phone.lan:9001/@home"}); err != nil {
		t.Error(err)
	}
}

func TestBehindAccess(t *testing.T) {
	for _, one := range []struct {
		code     int
		location string
		want     bool
	}{
		{302, "https://team.cloudflareaccess.com/cdn-cgi/access/login", true},
		{307, "https://TEAM.CloudflareAccess.com:443/login", true},
		{303, "https://cloudflareaccess.com", true},
		{200, "https://team.cloudflareaccess.com/login", false},
		{404, "https://team.cloudflareaccess.com/login", false},
		{302, "https://evil.example/cloudflareaccess.com", false},
		{302, "https://evil.example/?to=https://team.cloudflareaccess.com", false},
		{302, "https://team.cloudflareaccess.com@evil.example", false},
		{302, "https://cloudflareaccess.com.evil.example", false},
		{302, "https://evilcloudflareaccess.com", false},
		{302, "/cloudflareaccess.com", false},
		{302, "https://%zz.cloudflareaccess.com", false},
		{302, "", false},
	} {
		response := &http.Response{StatusCode: one.code, Header: http.Header{"Location": {one.location}}}
		if got := behindAccess(response); got != one.want {
			t.Errorf("%d to %q: want %v, got %v", one.code, one.location, one.want, got)
		}
	}
}

func TestPlainKeepsLetters(t *testing.T) {
	// The bytes of these have 0x80 to 0x9f in them, which are control characters only on their own.
	const letters = "À “quoted” – Привет 你好 שלום مرحبا 😀 e\u0301"
	var out bytes.Buffer
	plain{&out}.Write([]byte(letters))
	if out.String() != letters {
		t.Errorf("changed it to %q", out.String())
	}
	if got := cell(letters); got != letters {
		t.Errorf("changed it to %q", got)
	}
}

func TestDirection(t *testing.T) {
	for _, r := range "\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069\u0080\u009b\u009f\x7f\x1b" {
		var out bytes.Buffer
		plain{&out}.Write([]byte("a" + string(r) + "b"))
		if out.String() != "ab" || cell("a"+string(r)+"b") != "ab" {
			t.Errorf("%U: %q, %q", r, out.String(), cell("a"+string(r)+"b"))
		}
	}
	if got := cell("a\tb\r\nc\vd\fe"); got != "a b  c d e" {
		t.Errorf("%q", got)
	}
}

// nasty is what a name can look like in the JSON of a phone, and tame is how it's shown.
const nasty = "x\\r\\ny\\tz\\u000bv\\fw\\u202e\u2066\u009b\\u001b[2Jü"
const tame = "x  y z v w[2Jü"

func TestJSONStaysTheSame(t *testing.T) {
	p := newPhone(t)
	keys := "[" + strings.Replace(keyJSON, "billing", nasty, 1) + "]"
	p.answers["GET keys"] = []string{keys}
	var out bytes.Buffer
	a := &app{in: strings.NewReader(""), out: plain{&out}, err: io.Discard, env: func(name string) string {
		return map[string]string{"LDS_URL": p.URL, "LDS_KEY": "good"}[name]
	}}
	if err := a.run([]string{"keys", "--json"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != keys+"\n" {
		t.Errorf("want %q, got %q", keys, out.String())
	}
}

func TestCells(t *testing.T) {
	p := newPhone(t)
	p.answers["GET keys"] = []string{"[" + strings.NewReplacer("billing", nasty, "sgw_d904", nasty, `"send"`, `"`+nasty+`"`).Replace(keyJSON) + "]"}
	p.answers["GET webhooks"] = []string{"[" + strings.NewReplacer("a1b2c3d4-e5", `a\tb\nc`, "https://example.com/sms", nasty, "sms:failed", nasty, "laptop", nasty).Replace(hookJSON) + "]"}
	p.answers["GET settings"] = []string{strings.NewReplacer(`"local"`, `"`+nasty+`"`, `8443`, `"`+nasty+`"`).Replace(settingsJSON)}
	p.answers["GET stats?range=day"] = []string{`{"columns":[{"name":"` + nasty + `","received":1}],"byKey":[{"name":"` + nasty + `","count":2}],"failures":[{"name":"` + nasty + `","count":3}]}`}
	p.answers["GET status"] = []string{strings.NewReplacer(`"state":"running","problem":null`, `"state":"running","problem":"`+nasty+`"`, "http://192.168.1.50:8080", nasty,
		"Waiting for a network.", nasty, "Work", nasty, "Carrier", nasty+"2", `"lastFile":null,"problem":null`, `"lastFile":null,"problem":"`+nasty+`"`).Replace(statusJSON)}

	for _, one := range []struct {
		command string
		lines   int
		want    []string
	}{
		{"keys", 2, []string{tame + "  " + tame + "  " + tame + ", read  never"}},
		{"webhooks", 2, []string{"a b c  " + tame + "  received, " + tame + "  " + tame + "  on"}},
		{"settings", 19, []string{"who-can-connect        " + tame + "\n", "on, port " + tame + ". Only"}},
		{"stats", 16, []string{tame + "  1 ", tame + "  2\n", tame + "    3\n"}},
		{"status", 18, []string{"running: " + tame + "\n", "  " + tame + "\n", "problem: " + tame + "\n", tame + ", " + tame + "2\n", "none yet: " + tame + "\n"}},
	} {
		out, err := p.lds(one.command)
		if err != nil {
			t.Fatal(err)
		}
		if lines := strings.Count(out, "\n"); lines != one.lines {
			t.Errorf("%s: want %d lines, got %d:\n%s", one.command, one.lines, lines, out)
		}
		contains(t, out, one.want...)
	}

	for want, args := range map[string][]string{
		"Give the key " + tame + " on ":          {"renew-key", "k1"},
		"Revoke the key " + tame + " on ":        {"remove-key", "k1"},
		"Delete the webhook to " + tame + " on ": {"remove-webhook", "a\tb\nc"},
	} {
		var asked bytes.Buffer
		a := &app{in: strings.NewReader("n\n"), out: io.Discard, err: &asked, env: func(name string) string {
			return map[string]string{"LDS_URL": p.URL, "LDS_KEY": "good"}[name]
		}}
		wantError(t, a.run(args), "nothing changed")
		contains(t, asked.String(), want)
		if strings.Contains(asked.String(), "\n") {
			t.Errorf("more than one line: %q", asked.String())
		}
	}
}
