package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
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
