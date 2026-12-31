// Command lds manages a phone that runs LazyDroidSMS, through the API of its admin page.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"golang.org/x/term"
)

// Set by the release workflow.
var version = "dev"

const usage = `lds manages a phone that runs LazyDroidSMS.

  lds login [name] <address>       Connect to a phone, for example http://192.168.1.50:9001
  lds phones                       The phones you are connected to
  lds use <phone>                  Which one the commands are for, from now on
  lds rename <phone> <name>        Give a phone another name
  lds logout [phone]               Forget the phone in use, or this one, and its key

  lds status                       How the phone is doing, and what needs attention
  lds stop                         Stop the server, so that no app can send or read texts. The
                                   phone still answers lds
  lds start                        Start it again
  lds stats                        Texts sent, received and failed

  lds keys                         The API keys, with which apps send and read texts
  lds add-key <name> [permission...]
                                   Create one, and show it once. The permissions are send, read,
                                   events, webhooks and send:shortcode. Otherwise it gets send and read
  lds set-key <key> name=value...  Change enabled or permissions, such as permissions=send,read, or
                                   how much it may send: countries=PH,US or all, max-parts (SMS
                                   parts per text, for long texts), per-minute and per-day (texts),
                                   such as per-day=200 or off
  lds renew-key <key>              Give it a new value. The old one stops working at once
  lds remove-key <key>             Revoke it, and delete the webhooks it has added

  lds webhooks                     The addresses that the phone reports to
  lds add-webhook <url> [event...] Add one, and show the secret that signs its messages once. The
                                   events are received, sent, delivered and failed. Otherwise it's all
  lds set-webhook <webhook> enabled=off
                                   Switch one off, or on again
  lds remove-webhook <webhook>     Delete it

  lds settings [name=value...]     Show or change the settings
  lds token                        Enter a new token for the Cloudflare Tunnel
  lds tunnel-log                   The last lines that the tunnel has written
  lds backup                       Save a backup on the phone
  lds update                       Update the app on the phone
  lds version                      The version of this program

A <phone> is its name, or its address if it has none. A <key> is its name, how it starts, or its ID.
A <webhook> is its address, or its ID, of which the start is enough.

Options:
  --phone        Only this command is for another phone: lds --phone attic status
  --range        With stats: day, week or month. Otherwise it's day
  --header       With add-webhook: a header to send along. Give only its name, and lds asks for the
                 value. For several, repeat it
  --secret       With add-webhook: ask for the secret, instead of letting the phone make one
  --insecure     With add-webhook: accept any certificate, for a server with one of its own
  --json         Show the phone's answer as JSON
  --yes          Don't ask before removing or replacing something
  --access       With login: also ask for a Cloudflare Access service token
  --certificate  With login: the fingerprint of the phone's own certificate, so that lds needn't ask

Instead of a login, for example in a script, set LDS_URL and LDS_KEY. If the phone needs them, also
LDS_CERTIFICATE with the fingerprint, and LDS_ACCESS_ID and LDS_ACCESS_SECRET for Cloudflare Access.

Guide: https://github.com/LazyDroidSMS/lds-cli
`

// app is one run of the program. Everything outside of it is a field, for the tests.
type app struct {
	in  io.Reader
	out io.Writer
	err io.Writer
	// The file with the saved phones. If it's empty, saved fills it in.
	config string
	env    func(string) string
	// secret asks for something that must not show up on the screen.
	secret func(prompt string) (string, error)
	pause  time.Duration

	json, yes, access    bool
	insecure, askForSign bool
	headers              []string
	certificate          string
	phone                string
	span                 string
	client               *client
}

func main() {
	a := &app{in: os.Stdin, out: plain{os.Stdout}, err: plain{os.Stderr}, env: os.Getenv, pause: time.Second}
	a.secret = a.askSecret
	if err := a.run(os.Args[1:]); err != nil {
		fmt.Fprintln(a.err, "lds:", err)
		os.Exit(1)
	}
}

// plain leaves out what could control the terminal. Names and problems come from the phone, and from those who text it.
type plain struct{ to io.Writer }

func (p plain) Write(text []byte) (int, error) {
	_, err := io.WriteString(p.to, strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && controls(r) {
			return -1
		}
		return r
	}, string(text)))
	return len(text), err
}

// controls is whether this is a control character, or one that shows the text around it in another order.
func controls(r rune) bool {
	return r < ' ' || (r >= 0x7f && r < 0xa0) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
}

// cell keeps a text from the phone in its place in a table or a question. Otherwise it could add columns and lines of its own.
func cell(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '\t' && r <= '\r': // Also \v and \f, which mean something to tabwriter.
			return ' '
		case controls(r):
			return -1
		}
		return r
	}, text)
}

func (a *app) run(args []string) error {
	flags := flag.NewFlagSet("lds", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.BoolVar(&a.json, "json", false, "")
	flags.BoolVar(&a.yes, "yes", false, "")
	flags.BoolVar(&a.access, "access", false, "")
	flags.BoolVar(&a.insecure, "insecure", false, "")
	flags.BoolVar(&a.askForSign, "secret", false, "")
	flags.StringVar(&a.span, "range", "day", "")
	flags.Func("header", "", func(name string) error {
		if name == "" || strings.ContainsAny(name, ":= ") {
			return errors.New("give only the name of the header. lds asks for its value")
		}
		a.headers = append(a.headers, name)
		return nil
	})
	flags.Func("phone", "", func(name string) error {
		// Such as --phone "$PHONE" in a script. Without this, the command would be for the phone in use.
		if a.phone = name; name == "" {
			return errors.New("the name is missing")
		}
		return nil
	})
	flags.Func("certificate", "", func(fingerprint string) error {
		// Such as --certificate "$FINGERPRINT" in a script. Without this, nothing would be compared.
		if a.certificate = fingerprint; fingerprint == "" {
			return errors.New("the fingerprint is missing")
		}
		return nil
	})
	// The flag package stops at the first word. Options may come anywhere.
	var words []string
	for len(args) > 0 {
		if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
			words = []string{"help"}
			break
		} else if err != nil {
			return fmt.Errorf("%w. See lds help", err)
		}
		if args = flags.Args(); len(args) > 0 {
			words, args = append(words, args[0]), args[1:]
		}
	}
	if len(words) == 0 {
		words = []string{"help"}
	}

	type command struct {
		// How many words may follow. A negative max means any number.
		min, max int
		run      func([]string) error
	}
	offline := map[string]command{
		"help":    {0, -1, func([]string) error { _, err := fmt.Fprint(a.out, usage); return err }},
		"version": {0, 0, func([]string) error { _, err := fmt.Fprintln(a.out, version); return err }},
		"login":   {1, 2, a.login},
		"phones":  {0, 0, a.phones},
		"use":     {1, 1, a.use},
		"rename":  {2, 2, a.rename},
		"logout":  {0, 1, a.logout},
	}
	online := map[string]command{
		"status":         {0, 0, a.status},
		"start":          {0, 0, func([]string) error { return a.serve(true) }},
		"stop":           {0, 0, func([]string) error { return a.serve(false) }},
		"stats":          {0, 0, a.stats},
		"keys":           {0, 0, a.keys},
		"add-key":        {1, -1, a.addKey},
		"set-key":        {2, -1, a.setKey},
		"renew-key":      {1, 1, a.renewKey},
		"remove-key":     {1, 1, a.removeKey},
		"webhooks":       {0, 0, a.webhooks},
		"add-webhook":    {1, -1, a.addWebhook},
		"set-webhook":    {2, -1, a.setWebhook},
		"remove-webhook": {1, 1, a.removeWebhook},
		"settings":       {0, -1, a.settings},
		"token":          {0, 0, a.token},
		"tunnel-log":     {0, 0, a.tunnelLog},
		"backup":         {0, 0, a.backup},
		"update":         {0, 0, a.update},
	}
	name, rest := words[0], words[1:]
	found, ok := offline[name]
	if !ok {
		if found, ok = online[name]; !ok {
			return fmt.Errorf("there is no command %q. See lds help", name)
		}
	}
	if len(rest) < found.min || (found.max >= 0 && len(rest) > found.max) {
		return fmt.Errorf("%q needs other words after it. See lds help", name)
	}
	if _, ok := offline[name]; ok && a.phone != "" && name != "logout" && name != "help" {
		return fmt.Errorf("--phone doesn't go with %q. See lds help", name)
	}
	if name != "add-webhook" && (a.insecure || a.askForSign || len(a.headers) > 0) {
		return fmt.Errorf("--header, --secret and --insecure don't go with %q. See lds help", name)
	}
	if name != "login" && (a.certificate != "" || a.access) {
		return fmt.Errorf("--certificate and --access only go with \"login\". See lds help")
	}
	if _, ok := online[name]; ok {
		c, err := a.connect()
		if err != nil {
			return err
		}
		a.client = c
	}
	return found.run(rest)
}

// raw shows the phone's answer for --json, and says whether it did. Programs read it, so plain must not change it.
func (a *app) raw(answer []byte) bool {
	if a.json {
		out := a.out
		if p, ok := out.(plain); ok {
			out = p.to
		}
		fmt.Fprintf(out, "%s\n", bytes.TrimSpace(answer))
	}
	return a.json
}

func (a *app) table() *tabwriter.Writer { return tabwriter.NewWriter(a.out, 0, 0, 2, ' ', 0) }

func (a *app) status([]string) error {
	var s status
	answer, err := a.client.call("GET", "status", nil, &s)
	if err != nil || a.raw(answer) {
		return err
	}
	phone := []string{s.Phone.Model, "Android " + s.Phone.Android}
	if s.Phone.BatteryPercent != nil {
		battery := fmt.Sprintf("battery %d%%", *s.Phone.BatteryPercent)
		if s.Phone.Charging != nil && *s.Phone.Charging {
			battery += " and charging"
		}
		if s.Phone.BatteryCelsius != nil {
			battery += fmt.Sprintf(", %.0f °C", *s.Phone.BatteryCelsius)
		}
		phone = append(phone, battery)
	}
	if name := a.client.login.Name; name != "" {
		fmt.Fprintf(a.out, "%s: ", name)
	}
	fmt.Fprintf(a.out, "%s\nLazyDroidSMS %s\n\n", strings.Join(phone, ", "), s.Version)

	table := a.table()
	server := s.Server.State
	if server == "stopped" {
		server += ". To start it: lds start"
	}
	fmt.Fprintf(table, "server\t%s\n", cell(because(server, s.Server.Problem)))
	for _, address := range s.Server.Addresses {
		fmt.Fprintf(table, "\t%s\n", cell(address.URL))
	}
	fmt.Fprintf(table, "tunnel\t%s\n", cell(because(s.Tunnel.State, s.Tunnel.Problem)))
	for _, sim := range s.Sims {
		name := sim.DisplayName
		if sim.CarrierName != "" && sim.CarrierName != name {
			name += ", " + sim.CarrierName
		}
		fmt.Fprintf(table, "SIM %d\t%s\n", sim.Slot+1, cell(name))
	}
	today := fmt.Sprintf("%s received, %s sent, %s failed", count(s.Today.Received), count(s.Today.Sent), count(s.Today.Failed))
	if s.Today.OnTheWay > 0 {
		today += fmt.Sprintf(", %s on the way", count(s.Today.OnTheWay))
	}
	fmt.Fprintf(table, "today\t%s\n", today)
	fmt.Fprintf(table, "API keys\t%d\nwebhooks\t%d\nevent stream\t%d apps connected\n", s.APIKeys, s.Webhooks, s.Listeners)
	needs := fmt.Sprintf("%s of memory, %s of storage", size(&s.Usage.MemoryBytes), size(s.Usage.DiskBytes))
	if s.Usage.CPUPercent != nil { // The phone only knows it from the second request on.
		needs = percent(s.Usage.CPUPercent) + " of the processor, " + needs
	}
	fmt.Fprintf(table, "the app needs\t%s\n", needs)
	last := "none yet"
	if s.Backup.LastAt != nil {
		last = when(*s.Backup.LastAt)
	}
	fmt.Fprintf(table, "last backup\t%s\n", cell(because(last, s.Backup.Problem)))
	if err := table.Flush(); err != nil {
		return err
	}
	if s.Update.Available != nil {
		fmt.Fprintf(a.out, "\n%s of the app is ready: lds update\n", *s.Update.Available)
	}
	if len(s.Problems) > 0 {
		fmt.Fprintln(a.out, "\nNeeds attention:")
	}
	for _, problem := range s.Problems {
		fmt.Fprintf(a.out, "- %s\n", problem.Message)
	}
	return nil
}

// because adds the problem, if there is one.
func because(state string, problem *string) string {
	if problem == nil || *problem == "" {
		return state
	}
	return state + ": " + *problem
}

// serve starts or stops the server. The phone answers when it's done.
func (a *app) serve(on bool) error {
	path, want := "stop", "stopped"
	if on {
		path, want = "start", "running"
	}
	var s status
	answer, err := a.client.call("POST", path, nil, &s)
	if err != nil {
		return err
	}
	a.raw(answer)
	if s.Server.State != want {
		return errors.New(because("the server is "+s.Server.State, s.Server.Problem))
	}
	if a.json {
		return nil
	}
	if on {
		fmt.Fprintf(a.out, "The server on %s is running.\n", a.client.name())
		for _, address := range s.Server.Addresses {
			fmt.Fprintln(a.out, address.URL)
		}
		return nil
	}
	fmt.Fprintf(a.out, "The server on %s is stopped. Texts still arrive on the phone, but no app can send or read them. lds start starts it again.\n", a.client.name())
	return nil
}

// What people type, and what the API calls it. In the order in which they are shown.
var settingNames = [][2]string{
	{"start-on-boot", "startOnBoot"}, {"port", "port"}, {"who-can-connect", "listenMode"}, {"tailscale", "allowTailscale"},
	{"event-stream", "eventStream"}, {"lock-webhooks", "webhooksPhoneOnly"},
	{"webhook-retry-seconds", "webhookRetrySeconds"}, {"webhook-retry-hours", "webhookRetryHours"}, {"keep-messages-days", "retentionDays"},
	{"tunnel", "tunnel"}, {"tunnel-hostname", "tunnelHostname"},
	{"auto-update", "autoUpdate"}, {"update-frequency", "updateFrequency"}, {"update-wifi-only", "updateWifiOnly"},
	{"auto-backup", "backup"}, {"backup-frequency", "backupFrequency"}, {"keep-backups", "backupKeep"},
}

func (a *app) settings(words []string) error {
	method, body := "GET", any(nil)
	if len(words) > 0 {
		fields, err := fieldsOf(words, settingNames)
		if err != nil {
			return err
		}
		if err := a.mayDelete(fields); err != nil {
			return err
		}
		method, body = "PATCH", fields
	}
	var s map[string]any
	answer, err := a.client.call(method, "settings", body, &s)
	if err != nil || a.raw(answer) {
		return err
	}
	table := a.table()
	show := func(name string, value any) {
		switch value {
		case nil: // From an app that doesn't know it yet.
			return
		case true:
			value = "on"
		case false:
			value = "off"
		case "":
			value = "-"
		}
		fmt.Fprintf(table, "%s\t%s\n", name, cell(fmt.Sprint(value)))
	}
	old := a.withoutSetting()
	for _, name := range settingNames {
		if !old[name[1]] {
			show(name[0], s[name[1]])
		}
	}
	if s["hasTunnelToken"] == true {
		show("tunnel token", "saved")
	} else {
		show("tunnel token", "none")
	}
	if s["httpsEnabled"] == true {
		show("HTTPS", fmt.Sprintf("on, port %v. Only the phone can change it", s["httpsPort"]))
	} else {
		show("HTTPS", "off. Only the phone can change it")
	}
	return table.Flush()
}

// withoutSetting has the settings that the phone only still sends for older programs: since LazyDroidSMS 1.8 it
// lets Tailscale in by itself, and learns its hostnames from the tunnel.
func (a *app) withoutSetting() map[string]bool {
	var status struct{ Features []string }
	if _, err := a.client.call("GET", "status", nil, &status); err != nil || !slices.Contains(status.Features, "tunnel-routes") {
		return nil
	}
	return map[string]bool{"allowTailscale": true, "tunnelHostname": true}
}

// mayDelete asks before messages are kept for a shorter time, because the phone then deletes older ones.
func (a *app) mayDelete(fields map[string]any) error {
	days, ok := fields["retentionDays"].(int)
	if !ok || days <= 0 {
		return nil
	}
	var now struct{ RetentionDays int }
	if _, err := a.client.call("GET", "settings", nil, &now); err != nil {
		return err
	}
	if now.RetentionDays > 0 && now.RetentionDays <= days {
		return nil
	}
	return a.confirm(fmt.Sprintf("Delete all messages on %s that are older than %d days?", a.client.name(), days))
}

func (a *app) token([]string) error {
	token, err := a.secret("Token or command from Cloudflare: ")
	if err != nil {
		return err
	}
	if _, err := a.client.call("PATCH", "settings", map[string]any{"tunnelToken": token}, nil); err != nil {
		return err
	}
	fmt.Fprintln(a.err, "Saved. To switch the tunnel on: lds settings tunnel=on")
	return nil
}

func (a *app) tunnelLog([]string) error {
	var log struct{ Lines []string }
	answer, err := a.client.call("GET", "tunnel/log", nil, &log)
	if err != nil || a.raw(answer) {
		return err
	}
	if len(log.Lines) == 0 {
		fmt.Fprintln(a.err, "The tunnel hasn't written anything yet.")
	}
	for _, line := range log.Lines {
		fmt.Fprintln(a.out, line)
	}
	return nil
}

func (a *app) backup([]string) error {
	var before, now status
	if _, err := a.client.call("GET", "status", nil, &before); err != nil {
		return err
	}
	if _, err := a.client.call("POST", "backup", nil, nil); err != nil {
		return err
	}
	for range 300 {
		time.Sleep(a.pause)
		now = status{}
		answer, err := a.client.call("GET", "status", nil, &now)
		if err != nil {
			return err
		}
		b := now.Backup
		if b.Running {
			continue
		}
		if b.LastAt != nil && (before.Backup.LastAt == nil || *b.LastAt != *before.Backup.LastAt) {
			if !a.raw(answer) {
				fmt.Fprintf(a.out, "%s has saved %s in its folder %s.\n", a.client.name(), or(b.LastFile, "the backup"), or(b.FolderName, "for backups"))
			}
			return nil
		}
		return errors.New(or(b.Problem, "the phone didn't make a backup. Look at Settings > Backup & restore in the app"))
	}
	return errors.New("the phone is still at it. See lds status")
}

func (a *app) update([]string) error {
	var before, now status
	if _, err := a.client.call("GET", "status", nil, &before); err != nil {
		return err
	}
	if _, err := a.client.call("POST", "update/check", nil, nil); err != nil {
		return err
	}
	for range 120 {
		time.Sleep(a.pause)
		now = status{}
		if _, err := a.client.call("GET", "status", nil, &now); err != nil {
			return err
		}
		u := now.Update
		checked := u.CheckedAt != nil && (before.Update.CheckedAt == nil || *u.CheckedAt != *before.Update.CheckedAt)
		if u.Activity == "idle" && (checked || u.Problem != nil) {
			break
		}
	}
	u := now.Update
	if u.Problem != nil {
		return errors.New(*u.Problem)
	}
	if u.Available == nil {
		fmt.Fprintf(a.out, "LazyDroidSMS %s is the newest version.\n", now.Version)
		return nil
	}
	if _, err := a.client.call("POST", "update/install", nil, nil); err != nil {
		return err
	}
	fmt.Fprintf(a.err, "Updating %s from %s to %s. The server is away for a few seconds.\n", a.client.name(), now.Version, *u.Available)
	for end := time.Now().Add(10 * time.Minute); time.Now().Before(end); time.Sleep(a.pause) {
		var after status
		if _, err := a.client.call("GET", "status", nil, &after); err != nil {
			var refused *apiError
			if errors.As(err, &refused) {
				return err
			}
			continue // While the app restarts, nobody answers.
		}
		if after.Version != now.Version {
			fmt.Fprintf(a.out, "LazyDroidSMS %s is running.\n", after.Version)
			return nil
		}
		if after.Update.Problem != nil {
			return errors.New(*after.Update.Problem)
		}
	}
	return errors.New("the phone didn't come back with the new version. Look at its screen")
}

func (a *app) confirm(question string) error {
	if a.yes || a.agree(cell(question)) {
		return nil
	}
	return errors.New("nothing changed. To say yes in a script, use --yes")
}

func (a *app) agree(question string) bool {
	fmt.Fprint(a.err, question+" [y/N] ")
	answer := strings.ToLower(a.line())
	return answer == "y" || answer == "yes"
}

// line reads no further than the end of the line. What follows may be the answer to the next question.
func (a *app) line() string {
	var line []byte
	for one := make([]byte, 1); ; {
		n, err := a.in.Read(one)
		if n > 0 && one[0] != '\n' {
			line = append(line, one[0])
		}
		if err != nil || (n > 0 && one[0] == '\n') {
			return strings.TrimSpace(string(line))
		}
	}
}

func (a *app) askSecret(prompt string) (string, error) {
	fmt.Fprint(a.err, prompt)
	defer fmt.Fprintln(a.err)
	if fd := int(os.Stdin.Fd()); term.IsTerminal(fd) {
		text, err := term.ReadPassword(fd)
		return strings.TrimSpace(string(text)), err
	}
	// From a pipe, for example out of a password manager. One line for each question.
	return a.line(), nil
}

func or(text *string, otherwise string) string {
	if text == nil || *text == "" {
		return otherwise
	}
	return *text
}

func when(milliseconds int64) string { return time.UnixMilli(milliseconds).Format("2006-01-02 15:04") }

// fieldsOf turns words like port=8095 into the fields of a request. The phone checks the values.
func fieldsOf(words []string, names [][2]string) (map[string]any, error) {
	fields := map[string]any{}
	for _, word := range words {
		name, value, ok := strings.Cut(word, "=")
		field := ""
		for _, known := range names {
			if known[0] == name {
				field = known[1]
			}
		}
		if !ok || field == "" {
			var all []string
			for _, known := range names {
				all = append(all, known[0])
			}
			return nil, fmt.Errorf("%q isn't one of these with a value, like %s=...: %s", word, all[0], strings.Join(all, ", "))
		}
		number, err := strconv.Atoi(value)
		switch {
		case field == "scopes":
			fields[field] = strings.Split(value, ",")
		case field == "countries" && value == "all":
			fields[field] = nil
		case field == "countries":
			fields[field] = strings.Split(value, ",")
		case (field == "maxParts" || field == "ratePerMinute" || field == "ratePerDay") && value == "off":
			fields[field] = 0
		case field == "tunnelHostname":
			fields[field] = value
		case err == nil:
			fields[field] = number
		case value == "on" || value == "true" || value == "yes":
			fields[field] = true
		case value == "off" || value == "false" || value == "no":
			fields[field] = false
		default:
			fields[field] = value
		}
	}
	return fields, nil
}
