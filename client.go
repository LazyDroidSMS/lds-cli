package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
)

// login is what it takes to reach a phone.
type login struct {
	// Only if the user chose one. Everything else asks name().
	Name         string `json:"name,omitempty"`
	Address      string `json:"address"`
	Key          string `json:"key"`
	AccessID     string `json:"accessId,omitempty"`
	AccessSecret string `json:"accessSecret,omitempty"`
	// The SHA-256 fingerprint of a certificate that the user has compared with the phone.
	Certificate string `json:"certificate,omitempty"`
}

// name is what the user calls the phone, or else its address without http://.
func (l login) name() string {
	if l.Name != "" {
		return l.Name
	}
	if _, host, ok := strings.Cut(l.Address, "://"); ok {
		return host
	}
	return l.Address
}

func (l login) isCalled(name string) bool {
	return l.Address != "" && strings.EqualFold(l.name(), name)
}

// phones are the saved logins, in a file that only its owner can read.
type phones struct {
	// The phone in use, or an empty login if there is none.
	login
	Others []login `json:"others,omitempty"`
}

// configFile never falls back to the current folder: the keys would end up wherever lds happens to run.
func configFile() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("there is no folder for the saved phones: %w. Without one, set LDS_URL and LDS_KEY", err)
	}
	return filepath.Join(dir, "lds", "login.json"), nil
}

func readPhones(file string) (phones, error) {
	var p phones
	text, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err == nil {
		err = json.Unmarshal(text, &p)
	}
	if err != nil {
		return p, fmt.Errorf("the saved phones in %s can't be read: %w", file, err)
	}
	return p, nil
}

func (p phones) write(file string) error {
	if len(p.all()) == 0 {
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	text, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	// First a new file, which only its owner can read. If something goes wrong, the old one with all keys is still there.
	temporary, err := os.CreateTemp(filepath.Dir(file), "login-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	_, err = temporary.Write(append(text, '\n'))
	if err := errors.Join(err, temporary.Close()); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), file)
}

// all has the phone in use first.
func (p phones) all() []login {
	if p.Address == "" {
		return p.Others
	}
	return append([]login{p.login}, p.Others...)
}

var errNoPhone = errors.New("not connected to a phone yet. Start with lds login <address>")

func (p phones) inUse() (login, error) {
	switch {
	case p.Address != "":
		return p.login, nil
	case len(p.Others) > 0:
		return login{}, errors.New("choose a phone first, with lds use <phone>. lds phones shows them")
	}
	return login{}, errNoPhone
}

// pick finds a phone by its name. An empty name never means the phone in use: it's most likely a mistake in a script.
func (p phones) pick(name string) (login, error) {
	for _, l := range p.all() {
		if l.isCalled(name) {
			return l, nil
		}
	}
	if len(p.all()) == 0 {
		return login{}, errNoPhone
	}
	return login{}, fmt.Errorf("there is no phone called %q. See lds phones", name)
}

func (p *phones) forget(which func(login) bool) {
	if which(p.login) {
		p.login = login{}
	}
	p.Others = slices.DeleteFunc(p.Others, which)
}

// use makes this the phone in use. It takes the place of a saved one with the same name.
func (p *phones) use(l login) {
	p.forget(func(old login) bool { return old.isCalled(l.name()) })
	if p.Address != "" {
		p.Others = append(p.Others, p.login)
	}
	p.login = l
}

type client struct {
	login   login
	address *url.URL
	http    *http.Client
}

func newClient(l login) (*client, error) {
	text := l.Address
	if !strings.Contains(text, "://") {
		start, _, _ := strings.Cut(text, "/")
		host, port, err := net.SplitHostPort(start)
		// The tunnel always comes with a name and HTTPS. An address in numbers has HTTPS only at these ports,
		// or if there is a certificate to compare.
		if l.Certificate == "" && err == nil && (net.ParseIP(host) != nil || host == "localhost") && !strings.HasSuffix(port, "443") && !strings.HasSuffix(port, "444") {
			text = "http://" + text
		} else {
			text = "https://" + text
		}
	}
	address, err := url.Parse(text)
	// http://192.168.1.50:9001@evil.example is evil.example. This comes first, so that no password gets into the other error.
	if err == nil && address.User != nil {
		return nil, errors.New("the address can't have a user name or password")
	}
	if err != nil || address.Host == "" || (address.Scheme != "http" && address.Scheme != "https") {
		return nil, fmt.Errorf("%q isn't an address like http://192.168.1.50:9001", l.Address)
	}
	// Without HTTPS there is no certificate, so nothing would ever compare it.
	if l.Certificate != "" && address.Scheme != "https" {
		return nil, errors.New("a certificate fingerprint needs https://, not http://")
	}
	address = &url.URL{Scheme: address.Scheme, Host: address.Host}
	c := &client{login: l, address: address}
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	if l.Certificate != "" {
		pinned, err := readFingerprint(l.Certificate)
		if err != nil {
			return nil, err
		}
		// Go would refuse the phone's own certificate. So Go checks nothing here, and trusted does it instead.
		config.InsecureSkipVerify = true
		config.VerifyConnection = func(state tls.ConnectionState) error { return trusted(state, pinned) }
	}
	c.http = c.with(config)
	return c, nil
}

func (c *client) with(config *tls.Config) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = config
	return &http.Client{
		Transport: transport,
		Timeout:   30 * time.Second,
		// The phone never redirects. Cloudflare Access does, to its login page, which must not get the key.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

var errOtherCertificate = errors.New("other certificate")

// trusted allows only the certificate that the user has compared, even if this computer trusts another one.
func trusted(state tls.ConnectionState, pinned [sha256.Size]byte) error {
	if len(state.PeerCertificates) == 0 || sha256.Sum256(state.PeerCertificates[0].Raw) != pinned {
		return errOtherCertificate
	}
	return nil
}

// verify does what Go does if nobody interferes.
func verify(state tls.ConnectionState, host string) error {
	others := x509.NewCertPool()
	for _, certificate := range state.PeerCertificates[1:] {
		others.AddCert(certificate)
	}
	_, err := state.PeerCertificates[0].Verify(x509.VerifyOptions{DNSName: host, Intermediates: others})
	return err
}

// probe is the fingerprint of the phone's certificate, and whether this computer trusts it anyway.
// It ends the connection before anything is sent.
func (c *client) probe() (found string, known bool, err error) {
	errSeen := errors.New("seen")
	seen := false
	probe := c.with(&tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true, VerifyConnection: func(state tls.ConnectionState) error {
		seen = true
		if len(state.PeerCertificates) > 0 {
			found = showFingerprint(sha256.Sum256(state.PeerCertificates[0].Raw))
			known = verify(state, c.address.Hostname()) == nil
		}
		return errSeen
	}})
	response, err := probe.Head(c.address.String())
	if response != nil {
		response.Body.Close()
	}
	if !seen {
		return "", false, noAnswer(err)
	}
	return found, known, nil
}

// noAnswer says more than Go does where the reason is known.
func noAnswer(err error) error {
	hint := ""
	// macOS keeps programs out of the local network until the user allows it. It doesn't say so, and lets its own curl through.
	if runtime.GOOS == "darwin" && errors.Is(err, syscall.EHOSTUNREACH) {
		hint = localNetworkHint
	}
	return fmt.Errorf("the phone doesn't answer: %w%s", err, hint)
}

const localNetworkHint = `

If the phone is on and in the same network, macOS may be keeping lds out of it:
- Look under System Settings > Privacy & Security > Local Network, and allow the program that you use lds in.
- Or use lds in Apple's own Terminal, which doesn't need that.`

// behindAccess is whether Cloudflare Access has answered instead of the phone.
func behindAccess(response *http.Response) bool {
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		if to, err := url.Parse(response.Header.Get("Location")); err == nil {
			host := strings.ToLower(to.Hostname())
			if host == "cloudflareaccess.com" || strings.HasSuffix(host, ".cloudflareaccess.com") {
				return true
			}
		}
	}
	// Without a page to log in on, for example if only service tokens are allowed.
	return response.Header.Get("Cf-Ray") != "" && !fromPhone(response) &&
		(response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden)
}

// fromPhone is whether this is an answer of the API, and not a web page of something in between.
func fromPhone(response *http.Response) bool {
	return strings.HasPrefix(response.Header.Get("Content-Type"), "application/json")
}

// needsAccess asks for the status without any key, to see whether Cloudflare Access lets that through.
func (c *client) needsAccess() (bool, error) {
	if c.address.Scheme != "https" {
		return false, nil
	}
	response, err := c.http.Get(c.address.String() + "/api/v1/status")
	if err != nil {
		return false, noAnswer(err)
	}
	response.Body.Close()
	return behindAccess(response), nil
}

// trust returns the fingerprint to save with a login, or nothing if the certificate is one that everybody trusts.
// With --certificate it has to be that one, no matter who trusts it.
func (a *app) trust(l login) (string, error) {
	c, err := newClient(login{Address: l.Address, Certificate: a.certificate})
	if err != nil || c.address.Scheme != "https" {
		return "", err
	}
	found, known, err := c.probe()
	if err != nil {
		return "", err
	}
	if a.certificate != "" {
		wanted, err := readFingerprint(a.certificate)
		if err != nil {
			return "", err
		}
		if showFingerprint(wanted) != found {
			return "", fmt.Errorf("the phone shows another certificate, with the fingerprint\n%s", found)
		}
		return found, nil
	}
	if known {
		return "", nil
	}
	if l.Certificate != "" {
		wanted, err := readFingerprint(l.Certificate)
		if err != nil {
			return "", err
		}
		if showFingerprint(wanted) == found {
			return found, nil
		}
		fmt.Fprintln(a.err, "This isn't the certificate from last time. That's fine if somebody made a new one on the phone.")
	}
	fmt.Fprintf(a.err, "The phone has a certificate of its own. Compare its fingerprint with the one in the app, under\nConnect > Admin page > Certificate (up to version 1.5.0: Connect > Server > Certificate):\n\n%s\n\n", found)
	// Even --yes isn't an answer to this: somebody has to look.
	if !a.agree("Are they the same?") {
		return "", errors.New("not connected, and nothing was sent. In a script, give the fingerprint with --certificate")
	}
	return found, nil
}

func showFingerprint(sum [sha256.Size]byte) string {
	parts := make([]string, len(sum))
	for i, part := range sum {
		parts[i] = fmt.Sprintf("%02X", part)
	}
	return strings.Join(parts, ":")
}

func readFingerprint(text string) (sum [sha256.Size]byte, err error) {
	raw, err := hex.DecodeString(strings.NewReplacer(":", "", " ", "").Replace(text))
	if err != nil || len(raw) != len(sum) {
		return sum, fmt.Errorf("%q isn't a SHA-256 fingerprint, like the one in the app under Connect > Admin page > Certificate", text)
	}
	return [sha256.Size]byte(raw), nil
}

// name is what questions and messages call the phone.
func (c *client) name() string {
	if c.login.Name != "" {
		return c.login.Name
	}
	return c.address.Host
}

// apiError is an answer from the phone that says no.
type apiError struct{ message string }

func (e *apiError) Error() string { return e.message }

// call sends a request, and reads the answer into result unless that is nil.
func (c *client) call(method, path string, body, result any) ([]byte, error) {
	var content io.Reader
	if body != nil {
		text, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		content = bytes.NewReader(text)
	}
	request, err := http.NewRequest(method, c.address.String()+"/api/v1/"+path, content)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+c.login.Key)
	request.Header.Set("User-Agent", "lds/"+version)
	if c.login.AccessID != "" {
		request.Header.Set("CF-Access-Client-Id", c.login.AccessID)
		request.Header.Set("CF-Access-Client-Secret", c.login.AccessSecret)
	}
	response, err := c.http.Do(request)
	var strange *tls.CertificateVerificationError
	switch {
	case errors.Is(err, errOtherCertificate), errors.As(err, &strange):
		return nil, &apiError{fmt.Sprintf("%s has a certificate that you haven't compared, so nothing was sent to it. If the phone has a new one, log in again: lds login %s", c.name(), c.login.name())}
	case err != nil:
		return nil, noAnswer(err)
	}
	defer response.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(response.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("the phone stopped answering: %w", err)
	}
	fromPhone := fromPhone(response)
	switch {
	case response.StatusCode == http.StatusNoContent:
		return nil, nil
	case response.StatusCode < 300 && fromPhone:
		if result != nil {
			err = json.Unmarshal(answer, result)
		}
		return answer, err
	case fromPhone:
		var said struct{ Error string }
		if json.Unmarshal(answer, &said) == nil && said.Error != "" {
			// The other port of the app, with its own words for a wrong key.
			if strings.Contains(said.Error, "disabled API key") {
				return nil, &apiError{"this is the port for messages. The admin page has another one, usually 9001, or 8088 if the app is from before version 1.8.0"}
			}
			return nil, &apiError{said.Error}
		}
	case behindAccess(response) && c.login.AccessID != "":
		return nil, &apiError{"Cloudflare Access doesn't accept the service token. It may have expired, or the application has no policy with the action Service Auth that includes it. For a new one: lds login --access " + c.login.name()}
	case behindAccess(response):
		return nil, &apiError{"Cloudflare Access is in front of the phone. Log in with a service token: lds login --access " + c.login.name()}
	case response.Header.Get("Cf-Ray") != "" && response.StatusCode >= 500:
		return nil, fmt.Errorf("Cloudflare answers, but doesn't reach the phone (HTTP %d). Is it on, and is the tunnel connected?", response.StatusCode)
	case response.Header.Get("Cf-Ray") != "":
		return nil, fmt.Errorf("Cloudflare answers, but this address doesn't lead to the admin page (HTTP %d). In the tunnel, its service has to be http://localhost with the port of the admin page, usually 9001 or 8088", response.StatusCode)
	case response.StatusCode == http.StatusForbidden:
		return nil, &apiError{"the phone doesn't let you in from here. In the app, look at Connect > Admin page > Local network"}
	}
	return nil, fmt.Errorf("the admin page of LazyDroidSMS isn't at %s (HTTP %d). Its port is usually 9001, or 9444 with HTTPS. In an app from before version 1.8.0, it's 8088 or 8444", c.address, response.StatusCode)
}

func isLoopback(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

// The answers of the API, as far as they are used here. docs/admin-api.md in the app's repository has all of it.

type status struct {
	Version string
	Server  struct {
		State     string
		Problem   *string
		Addresses []struct{ URL string }
	}
	Phone struct {
		Model, Android string
		BatteryPercent *int
		Charging       *bool
		BatteryCelsius *float64
	}
	Sims []struct {
		Slot                     int
		DisplayName, CarrierName string
	}
	Tunnel struct {
		State   string
		Problem *string
	}
	Today struct{ Received, Sent, Failed, OnTheWay int64 }
	Usage struct {
		CPUPercent  *float64
		MemoryBytes int64
		DiskBytes   *int64
	}
	APIKeys, Webhooks, Listeners int64
	Backup                       struct {
		Running              bool
		FolderName, LastFile *string
		LastAt               *int64
		Problem              *string
	}
	Update struct {
		Activity           string
		Available, Problem *string
		CheckedAt          *int64
	}
	Problems []struct{ ID, Message string }
}
