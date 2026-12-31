package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"text/tabwriter"
)

// No colon or slash, so that a name never looks like an address with a port.
var phoneName = regexp.MustCompile(`^[\pL\pN][\pL\pM\pN._-]*$`)

func checkName(name string) error {
	if !phoneName.MatchString(name) {
		return fmt.Errorf("%q can't be the name of a phone. Use only letters, digits, dots, hyphens and underscores", name)
	}
	return nil
}

// saved reads the saved phones. Only here is their file looked up, because everything else works without one.
func (a *app) saved() (phones, error) {
	if a.config == "" {
		file, err := configFile()
		if err != nil {
			return phones{}, err
		}
		a.config = file
	}
	return readPhones(a.config)
}

// connect finds the phone that a command is for.
func (a *app) connect() (*client, error) {
	if address := a.env("LDS_URL"); address != "" {
		if a.phone != "" {
			return nil, errors.New("LDS_URL already says which phone. Leave out --phone, or LDS_URL")
		}
		return newClient(login{Address: address, Key: a.env("LDS_KEY"),
			AccessID: a.env("LDS_ACCESS_ID"), AccessSecret: a.env("LDS_ACCESS_SECRET"),
			Certificate: a.env("LDS_CERTIFICATE")})
	}
	saved, err := a.saved()
	if err != nil {
		return nil, err
	}
	l, err := saved.inUse()
	if a.phone != "" {
		l, err = saved.pick(a.phone)
	}
	if err != nil {
		return nil, err
	}
	return newClient(l)
}

// warnURL is for commands about the saved phones, which don't matter while LDS_URL is set.
func (a *app) warnURL() {
	if a.env("LDS_URL") != "" {
		fmt.Fprintln(a.err, "LDS_URL is set, so commands are for that phone instead of a saved one.")
	}
}

func (a *app) login(words []string) error {
	saved, err := a.saved()
	if err != nil {
		return err
	}
	l := login{Address: words[len(words)-1]}
	if len(words) == 2 {
		l.Name = words[0]
		if err := checkName(l.Name); err != nil {
			return err
		}
	} else if known, err := saved.pick(l.Address); err == nil {
		// Only the name of a saved phone, for example after its key has changed.
		l = known
		l.Key = ""
	}
	if a.certificate != "" {
		l.Certificate = a.certificate
	}
	c, err := newClient(l)
	if err != nil {
		return err
	}
	l.Address = c.address.String()
	if len(words) == 1 && l.Name == "" {
		for _, known := range saved.all() {
			if known.Address == l.Address {
				l.Name = known.Name
				// Unless there is a new one.
				l.AccessID, l.AccessSecret = known.AccessID, known.AccessSecret
				break
			}
		}
	}
	if known, err := saved.pick(l.name()); err == nil && known.Address != l.Address {
		if err := a.confirm(fmt.Sprintf("Replace %s at %s with the phone at %s?", known.name(), known.Address, l.Address)); err != nil {
			return err
		}
	}
	if l.Certificate, err = a.trust(l); err != nil {
		return err
	}
	if c.address.Scheme == "http" && !isLoopback(c.address.Hostname()) {
		fmt.Fprintln(a.err, "This connection isn't encrypted. Use it only on a network you trust.")
	}
	if !a.access && l.AccessID == "" {
		// Asked for only now, because the certificate has to be right first.
		if c, err = newClient(l); err != nil {
			return err
		}
		if a.access, err = c.needsAccess(); err != nil {
			return err
		}
		if a.access {
			fmt.Fprintln(a.err, "Cloudflare Access is in front of this phone, so lds needs a service token to get through. How to make one:\nhttps://github.com/LazyDroidSMS/lazy-droid-sms/blob/main/docs/admin.md#protect-it-with-cloudflare-access")
		}
	}
	if a.access {
		if l.AccessID, err = a.secret("Client ID of the service token: "); err != nil {
			return err
		}
		if l.AccessSecret, err = a.secret("Client secret of the service token: "); err != nil {
			return err
		}
	}
	if l.Key, err = a.secret("Admin key from the app, under Connect > Admin page: "); err != nil {
		return err
	}
	if strings.HasPrefix(l.Key, "sgw_") {
		return errors.New("this is an API key, for sending and reading messages. lds needs an admin key, which starts with sga-")
	}
	if c, err = newClient(l); err != nil {
		return err
	}
	var s status
	if _, err := c.call("GET", "status", nil, &s); err != nil {
		return err
	}
	if s.Server.State == "" {
		return fmt.Errorf("there is no LazyDroidSMS at %s", c.address)
	}
	// Until now, this phone may have been saved without a name.
	saved.forget(func(old login) bool { return old.Name == "" && old.Address == l.Address })
	saved.use(l)
	if err := saved.write(a.config); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "Connected to %s, with LazyDroidSMS %s. The key is saved in %s\n", s.Phone.Model, s.Version, a.config)
	if len(saved.Others) > 0 {
		fmt.Fprintf(a.out, "Commands are now for %s. For another phone: lds use <phone>\n", l.name())
	}
	a.warnURL()
	return nil
}

func (a *app) phones([]string) error {
	saved, err := a.saved()
	if err != nil {
		return err
	}
	type phone struct {
		Name    string `json:"name"`
		Address string `json:"address"`
		InUse   bool   `json:"inUse"`
	}
	list := []phone{}
	for i, l := range saved.all() {
		list = append(list, phone{l.name(), l.Address, i == 0 && saved.Address != ""})
	}
	slices.SortFunc(list, func(a, b phone) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	a.warnURL()
	if a.json {
		text, err := json.Marshal(list)
		a.raw(text)
		return err
	}
	if len(list) == 0 {
		fmt.Fprintln(a.out, "No phones yet: lds login <address>")
		return nil
	}
	table := tabwriter.NewWriter(a.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "PHONE\tADDRESS")
	for _, p := range list {
		fmt.Fprintf(table, "%s\t%s", p.Name, p.Address)
		if p.InUse {
			fmt.Fprint(table, "\tin use")
		}
		fmt.Fprintln(table)
	}
	return table.Flush()
}

func (a *app) use(words []string) error {
	saved, err := a.saved()
	if err != nil {
		return err
	}
	l, err := saved.pick(words[0])
	if err != nil {
		return err
	}
	saved.use(l)
	if err := saved.write(a.config); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "Commands are now for %s, at %s\n", l.name(), l.Address)
	a.warnURL()
	return nil
}

func (a *app) rename(words []string) error {
	saved, err := a.saved()
	if err != nil {
		return err
	}
	l, err := saved.pick(words[0])
	if err != nil {
		return err
	}
	name := words[1]
	if err := checkName(name); err != nil {
		return err
	}
	if _, err := saved.pick(name); err == nil && !l.isCalled(name) {
		return fmt.Errorf("another phone is already called %q. See lds phones", name)
	}
	before := l.name()
	if saved.isCalled(before) {
		saved.Name = name
	}
	for i := range saved.Others {
		if saved.Others[i].isCalled(before) {
			saved.Others[i].Name = name
		}
	}
	if err := saved.write(a.config); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "%s is now called %s.\n", before, name)
	return nil
}

func (a *app) logout(words []string) error {
	name := a.phone
	if len(words) == 1 {
		if name != "" {
			return errors.New("name the phone only once: lds logout <phone>")
		}
		name = words[0]
	}
	saved, err := a.saved()
	if err != nil {
		return err
	}
	named := name != "" || len(words) == 1
	if !named && len(saved.all()) == 0 {
		fmt.Fprintln(a.out, "There is no phone to forget.")
		return nil
	}
	l, err := saved.inUse()
	if named {
		l, err = saved.pick(name)
	}
	if err != nil {
		return err
	}
	inUse := saved.isCalled(l.name())
	saved.forget(func(old login) bool { return old.isCalled(l.name()) })
	// With more phones left, the user chooses. Otherwise the next command could be for the wrong one.
	if inUse && len(saved.Others) == 1 {
		saved.login, saved.Others = saved.Others[0], nil
	}
	if err := saved.write(a.config); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "%s is forgotten. The key still works elsewhere. To end that, revoke it in the app.\n", l.name())
	switch {
	case inUse && saved.Address != "":
		fmt.Fprintf(a.out, "Commands are now for %s.\n", saved.name())
	case inUse && len(saved.Others) > 0:
		fmt.Fprintln(a.out, "Choose the next phone with lds use <phone>. lds phones shows them.")
	}
	return nil
}
